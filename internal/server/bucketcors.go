package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/cors"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/servera-build/servera/internal/model"
)

// ---- browser access to a bucket (ADR 0080) ----------------------------------------------------
//
// A bucket a Compose file asked for carries config.bucket.cors: browsers on any site may use it
// with presigned URLs and signed requests, as apps that upload from the browser do. The rule is set
// with the bucket's own key on every deploy, so each environment's bucket gets it. A bucket without
// config.bucket keeps whatever rule it has: Servera does not touch it.

var bucketCORSRoutes = []route{
	{Method: http.MethodPut, Path: "/services/{serviceID}/bucket/cors", Access: accessMember,
		Description: "Lets browsers on any site use the bucket with presigned URLs (CORS), or stops them. Takes effect at once in the environment.",
		Request:     putBucketCORSRequest{}, Response: model.BucketConfig{}, Handler: (*Server).putBucketCORS},
}

type putBucketCORSRequest struct {
	serviceEnvParams
	model.BucketConfig
}

// bucketCORS is the rule a bucket gets: any origin, the methods presigned uploads and downloads
// use, any header, and the ETag a multipart upload reads back.
func bucketCORS() *cors.Config {
	return cors.NewConfig([]cors.Rule{{
		AllowedOrigin: []string{"*"},
		AllowedMethod: []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodDelete},
		AllowedHeader: []string{"*"},
		ExposeHeader:  []string{"ETag"},
		MaxAgeSeconds: 3600,
	}})
}

// ownBucketClient is an S3 client with the bucket's own key.
func (s *Server) ownBucketClient(b BucketInstance) (*minio.Client, error) {
	return minio.New(s.cfg.StorageS3Addr, &minio.Options{
		Creds: credentials.NewStaticV4(b.AccessKeyID, b.Secret, ""), Region: storageRegion,
		BucketLookup: minio.BucketLookupPath,
	})
}

// browsersMayUse is whether browsers on any site may use the bucket: what its config says, or no
// while it has no rule at all. nil when it has a rule Servera did not set, or it cannot be asked.
func (s *Server) browsersMayUse(ctx context.Context, b BucketInstance, cfg model.ServiceConfig) *bool {
	if cfg.Bucket != nil {
		on := cfg.Bucket.CORS
		return &on
	}
	mc, err := s.ownBucketClient(b)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if rule, err := mc.GetBucketCors(ctx, b.BucketName); err != nil || rule != nil {
		return nil
	}
	return new(bool)
}

// applyBucketCORS sets or removes a bucket's CORS rule as its config says, with the bucket's own key.
func (s *Server) applyBucketCORS(ctx context.Context, b BucketInstance, cfg model.ServiceConfig) error {
	if cfg.Bucket == nil {
		return nil
	}
	mc, err := s.ownBucketClient(b)
	if err != nil {
		return err
	}
	var rule *cors.Config
	if cfg.Bucket.CORS {
		rule = bucketCORS()
	}
	if err := mc.SetBucketCors(ctx, b.BucketName, rule); err != nil {
		if !cfg.Bucket.CORS && minio.ToErrorResponse(err).Code == "NoSuchCORSConfiguration" {
			return nil
		}
		return err
	}
	return nil
}

// PUT /services/{id}/bucket/cors?environment=
func (s *Server) putBucketCORS(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, routeAccess(r), true)
	if err != nil {
		s.fail(w, err)
		return
	}
	var in putBucketCORSRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if sv.Kind != "bucket" {
		s.fail(w, validationError{errors.New("this service is not a bucket")})
		return
	}
	inst, err := s.store.GetInstance(r.Context(), sv.ID, env.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	cfg := inst.Config
	b := in.BucketConfig
	cfg.Bucket = &b
	if err := s.store.UpdateInstanceConfig(r.Context(), sv.ID, env.ID, cfg); err != nil {
		s.fail(w, err)
		return
	}
	// The environment's bucket, once deployed, follows at once; a later deploy sets it either way.
	if bi, err := s.store.GetBucketInstance(r.Context(), sv.ID, env.ID); err == nil {
		if err := s.applyBucketCORS(r.Context(), bi, cfg); err != nil {
			s.fail(w, err)
			return
		}
	} else if !errors.Is(err, ErrNotFound) {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "bucket.cors", "service", &sv.ID, map[string]any{"environment": env.ID, "cors": b.CORS})
	s.hub.PushAll(r.Context())
	writeJSON(w, http.StatusOK, b)
}
