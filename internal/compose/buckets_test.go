package compose

import (
	"context"
	"strings"
	"testing"
)

const withMinIO = `
services:
  web:
    image: makeplane/plane-aio-community:v1.2
    ports: ["80:80"]
    environment:
      AWS_S3_ENDPOINT_URL: http://minio:9000
      AWS_S3_BUCKET_NAME: uploads
      AWS_ACCESS_KEY_ID: ${MINIO_USER:-plane}
      AWS_SECRET_ACCESS_KEY: ${MINIO_PASSWORD}
      AWS_REGION: us-east-1
      AWS_S3_FORCE_PATH_STYLE: "true"
      MINIO_ENDPOINT_HOST: minio:9000
    depends_on: [minio]
  minio:
    image: quay.io/minio/minio:RELEASE.2025-09-07T16-13-09Z
    command: server /data --console-address ":9001"
    ports: ["9000:9000", "9001:9001"]
    environment:
      MINIO_ROOT_USER: ${MINIO_USER:-plane}
      MINIO_ROOT_PASSWORD: ${MINIO_PASSWORD}
    volumes: [minio:/data]
  createbuckets:
    image: minio/mc
    depends_on: [minio]
    entrypoint: ["/bin/sh", "-c", "mc alias set local http://minio:9000 plane $$MINIO_PASSWORD && mc mb -p local/uploads"]
volumes:
  minio:
`

func bucketOpts() Options {
	o := opts()
	o.Buckets = true
	return o
}

func TestAnS3ServerBecomesABucket(t *testing.T) {
	plan, err := Parse(context.Background(), []byte(withMinIO), map[string]string{"MINIO_PASSWORD": "s3cret-password"}, bucketOpts())
	if err != nil {
		t.Fatal(err)
	}
	minio := find(plan, "minio")
	if minio.Database != Bucket || !minio.Managed || minio.Public != "" || minio.Port != 0 {
		t.Fatalf("minio: %+v", minio)
	}
	if len(minio.Variables) != 0 || len(minio.Volumes) != 0 || minio.StartCommand != "" || len(minio.Command) != 0 {
		t.Errorf("minio keeps the container's settings: %+v", minio)
	}
	if find(plan, "createbuckets").Name != "" {
		t.Errorf("the mc client is still planned")
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].Name != "createbuckets" {
		t.Errorf("skipped: %+v", plan.Skipped)
	}

	web := find(plan, "web")
	want := map[string]string{
		"AWS_S3_ENDPOINT_URL":     "${{minio.ENDPOINT}}",
		"AWS_S3_BUCKET_NAME":      "${{minio.BUCKET}}",
		"AWS_ACCESS_KEY_ID":       "${{minio.ACCESS_KEY_ID}}",
		"AWS_SECRET_ACCESS_KEY":   "${{minio.SECRET_ACCESS_KEY}}",
		"AWS_REGION":              "${{minio.REGION}}",
		"AWS_S3_FORCE_PATH_STYLE": "true",
		"MINIO_ENDPOINT_HOST":     "minio:9000",
	}
	for k, v := range want {
		if web.Variables[k] != v {
			t.Errorf("web %s = %q, want %q", k, web.Variables[k], v)
		}
	}
	if len(web.Rewrites) != 5 {
		t.Errorf("rewrites: %+v", web.Rewrites)
	}
	host := false
	for _, n := range web.NotCarried {
		host = host || strings.HasPrefix(n.What, "MINIO_ENDPOINT_HOST=")
	}
	if !host {
		t.Errorf("a bare host is not pointed out: %+v", web.NotCarried)
	}
	if !contains(web.Uses, "minio") || contains(web.Uses, "createbuckets") {
		t.Errorf("uses: %v", web.Uses)
	}
}

// Nothing of the container is missed on a bucket, but what only a newer Servera knows is said there too.
func TestABucketKeepsWhatServeraDoesNotKnow(t *testing.T) {
	file := strings.Replace(withMinIO, "    volumes: [minio:/data]\n", "    volumes: [minio:/data]\n    privileged: true\n    x-servera: {name: Files, protected: true}\n", 1)
	plan, err := Parse(context.Background(), []byte(file), map[string]string{"MINIO_PASSWORD": "s3cret-password"}, bucketOpts())
	if err != nil {
		t.Fatal(err)
	}
	minio := find(plan, "minio")
	if want := (Note{What: "x-servera.protected", Why: notKnown}); !minio.Managed || len(minio.NotCarried) != 1 || minio.NotCarried[0] != want {
		t.Errorf("minio: %v, %+v", minio.Managed, minio.NotCarried)
	}
}

func TestDefaultMinIOCredentials(t *testing.T) {
	file := `
services:
  app:
    image: example/app
    ports: ["3000:3000"]
    environment:
      S3_ENDPOINT: http://s3:9000/
      S3_BUCKET: files
      S3_ACCESS_KEY: minioadmin
      S3_SECRET_KEY: minioadmin
  s3:
    image: minio/minio
    command: server /data
`
	plan, err := Parse(context.Background(), []byte(file), nil, bucketOpts())
	if err != nil {
		t.Fatal(err)
	}
	app := find(plan, "app")
	for k, v := range map[string]string{"S3_ENDPOINT": "${{s3.ENDPOINT}}", "S3_ACCESS_KEY": "${{s3.ACCESS_KEY_ID}}",
		"S3_SECRET_KEY": "${{s3.SECRET_ACCESS_KEY}}", "S3_BUCKET": "${{s3.BUCKET}}"} {
		if app.Variables[k] != v {
			t.Errorf("%s = %q, want %q", k, app.Variables[k], v)
		}
	}
}

func TestAnS3ServerStaysAContainer(t *testing.T) {
	two := strings.Replace(withMinIO, "      AWS_REGION: us-east-1", "      AWS_REGION: us-east-1\n      EXPORT_BUCKET: exports", 1)
	none := strings.Replace(withMinIO, "      AWS_S3_BUCKET_NAME: uploads\n", "", 1)
	for name, c := range map[string]struct {
		file string
		opts Options
		why  string
	}{
		"two buckets":        {two, bucketOpts(), "exports, uploads"},
		"no bucket":          {none, bucketOpts(), "creates its own"},
		"storage not set up": {withMinIO, opts(), "not enabled"},
	} {
		plan, err := Parse(context.Background(), []byte(c.file), map[string]string{"MINIO_PASSWORD": "pw"}, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		minio := find(plan, "minio")
		if minio.Managed || minio.Database != "" || len(minio.Command) == 0 {
			t.Errorf("%s: minio became a bucket: %+v", name, minio)
		}
		why := ""
		for _, n := range minio.NotCarried {
			if n.What == "bucket" {
				why = n.Why
			}
		}
		if !strings.Contains(why, c.why) {
			t.Errorf("%s: says %q, want it to mention %q", name, why, c.why)
		}
		if find(plan, "createbuckets").Name == "" || find(plan, "web").Variables["AWS_S3_ENDPOINT_URL"] != "http://minio:9000" {
			t.Errorf("%s: the other services changed", name)
		}
	}
}

func TestAnUnmanagedS3ServerKeepsTheFile(t *testing.T) {
	o := bucketOpts()
	o.Unmanaged = map[string]bool{"minio": true}
	plan, err := Parse(context.Background(), []byte(withMinIO), map[string]string{"MINIO_PASSWORD": "pw"}, o)
	if err != nil {
		t.Fatal(err)
	}
	minio := find(plan, "minio")
	if minio.Managed || minio.Database != Bucket || minio.Public != "domain" {
		t.Errorf("minio: %+v", minio)
	}
	if find(plan, "createbuckets").Name == "" || find(plan, "web").Variables["AWS_S3_ENDPOINT_URL"] != "http://minio:9000" {
		t.Errorf("an unmanaged bucket changed the other services")
	}
}

func find(p *Plan, name string) Service {
	for _, sv := range p.Services {
		if sv.Name == name {
			return sv
		}
	}
	return Service{}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
