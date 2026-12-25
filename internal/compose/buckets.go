package compose

import (
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Bucket is the Database of an S3 server that becomes a Servera bucket (ADR 0080).
const Bucket = "bucket"

// s3Server describes an S3 server image: the variables that hold its root credentials, and the
// image's own credentials when the file sets none.
type s3Server struct {
	user, password       []string
	defUser, defPassword string
}

var (
	minioServer = s3Server{
		user:     []string{"MINIO_ROOT_USER", "MINIO_ACCESS_KEY"},
		password: []string{"MINIO_ROOT_PASSWORD", "MINIO_SECRET_KEY"},
		defUser:  "minioadmin", defPassword: "minioadmin",
	}
	// s3Images are the S3 servers an importer recognises, by repository.
	s3Images = map[string]s3Server{
		"minio/minio":         minioServer,
		"quay.io/minio/minio": minioServer,
		"pgsty/silo":          minioServer,
		"bitnami/minio": {user: minioServer.user, password: minioServer.password,
			defUser: "minio", defPassword: "miniosecret"},
		"rustfs/rustfs": {user: []string{"RUSTFS_ACCESS_KEY", "RUSTFS_ROOT_USER"},
			password: []string{"RUSTFS_SECRET_KEY", "RUSTFS_ROOT_PASSWORD"},
			defUser:  "rustfsadmin", defPassword: "rustfsadmin"},
	}
	// s3Clients are the images that create buckets on an S3 server and exit.
	s3Clients = map[string]bool{"minio/mc": true, "quay.io/minio/mc": true, "bitnami/minio-client": true}
)

// repository is an image's repository, without its registry (Docker Hub), tag or digest.
func repository(image string) string {
	ref := image
	if i := strings.Index(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "index.docker.io/")
}

var (
	// bucketKey names a variable that holds a bucket's name (AWS_S3_BUCKET_NAME, S3_BUCKET).
	bucketKey = regexp.MustCompile(`(?i)bucket`)
	// bucketName is the shape of an S3 bucket name.
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionKey  = regexp.MustCompile(`(?i)region`)
	// secretWord and accessWord tell a secret key's variable from an access key's: MinIO's default
	// user and password are the same word.
	secretWord = regexp.MustCompile(`(?i)(secret|password|passwd)`)
	accessWord = regexp.MustCompile(`(?i)(access|key_?id|user)`)
)

// adaptToBuckets turns an S3 server into a Servera bucket where the services that use it name one
// bucket, and makes them use the bucket's endpoint, key, name and region. A client that only
// creates the bucket is left out: Servera creates it.
func adaptToBuckets(plan *Plan, opts Options) {
	var skipped []string
	for i := range plan.Services {
		s3 := &plan.Services[i]
		server, ok := s3Images[repository(s3.Image)]
		if !ok || s3.Build != nil {
			continue
		}
		note := func(why string) {
			s3.NotCarried = append(s3.NotCarried, Note{What: "bucket", Why: why})
		}
		if !opts.Buckets {
			note("object storage is not enabled on this installation, so it stays a container")
			continue
		}
		var users, clients []int
		for j := range plan.Services {
			if j != i && slices.Contains(plan.Services[j].Uses, s3.Name) {
				if s3Clients[repository(plan.Services[j].Image)] {
					clients = append(clients, j)
				} else {
					users = append(users, j)
				}
			}
		}
		names := map[string]bool{}
		for _, j := range users {
			for k, v := range plan.Services[j].Variables {
				if bucketKey.MatchString(k) && bucketName.MatchString(v) {
					names[v] = true
				}
			}
		}
		switch {
		case len(names) == 0:
			note("no service names a bucket on it, so the app most likely creates its own, which a Servera bucket's key cannot do: it stays a container")
			continue
		case len(names) > 1:
			list := make([]string, 0, len(names))
			for n := range names {
				list = append(list, n)
			}
			sort.Strings(list)
			note("the services use " + strings.Join(list, ", ") + ", and a Servera bucket is one bucket: it stays a container")
			continue
		}
		s3.Database = Bucket
		if opts.Unmanaged[s3.Name] {
			continue // kept as the file's container, by choice
		}
		var name string
		for n := range names {
			name = n
		}
		user, password := credential(s3.Variables, server.user, server.defUser), credential(s3.Variables, server.password, server.defPassword)
		// Nothing of the container is used: Servera runs the bucket, and the services get its key.
		// The preview says so for the bucket as a whole, as it does for a managed database's. What only another
		// Servera knows is not the container's.
		s3.NotCarried = slices.DeleteFunc(s3.NotCarried, func(n Note) bool { return n.Why != notKnown })
		s3.Managed, s3.Public, s3.Port, s3.Published = true, "", 0, nil
		s3.Variables, s3.Volumes, s3.HealthcheckPath = map[string]string{}, nil, ""
		s3.Entrypoint, s3.Command, s3.StartCommand, s3.StartArgs, s3.NeedsEntrypoint = nil, nil, "", nil, false
		for _, j := range users {
			useBucket(&plan.Services[j], s3, name, user, password)
		}
		for _, j := range clients {
			skipped = append(skipped, plan.Services[j].Name)
			plan.Skipped = append(plan.Skipped, Skipped{Name: plan.Services[j].Name,
				Reason: "it creates the bucket on " + s3.Name + ", which Servera does instead"})
		}
	}
	if len(skipped) == 0 {
		return
	}
	plan.Services = slices.DeleteFunc(plan.Services, func(sv Service) bool { return slices.Contains(skipped, sv.Name) })
	for i := range plan.Services {
		plan.Services[i].Uses = slices.DeleteFunc(plan.Services[i].Uses, func(n string) bool { return slices.Contains(skipped, n) })
	}
	sort.Slice(plan.Skipped, func(i, j int) bool { return plan.Skipped[i].Name < plan.Skipped[j].Name })
}

// credential is the first of names the file sets, else the image's default.
func credential(vars map[string]string, names []string, def string) string {
	for _, n := range names {
		if v := vars[n]; v != "" {
			return v
		}
	}
	return def
}

// useBucket points app at the bucket s3 became: its endpoint, key, name and region.
func useBucket(app *Service, s3 *Service, name, user, password string) {
	ref := func(k string) string { return "${{" + s3.Slug + "." + k + "}}" }
	keys := make([]string, 0, len(app.Variables))
	for k := range app.Variables {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := app.Variables[k]
		nv, why := v, ""
		switch {
		case strings.Contains(v, "${{"):
			continue
		case v == password && secretWord.MatchString(k):
			nv, why = ref("SECRET_ACCESS_KEY"), "the bucket's own key"
		case v == user && accessWord.MatchString(k):
			nv, why = ref("ACCESS_KEY_ID"), "the bucket's own key"
		case v == name && bucketKey.MatchString(k):
			nv, why = ref("BUCKET"), "the bucket's name on Servera"
		case regionKey.MatchString(k) && v != "":
			nv, why = ref("REGION"), "the region the bucket's endpoint signs with"
		default:
			if to, ok := endpointURL(v, s3); ok {
				nv, why = to, "the bucket's endpoint"
			} else if namesHost(k, v, s3.Slug) || namesHost(k, v, s3.Name) {
				app.NotCarried = append(app.NotCarried, Note{What: k + "=" + v,
					Why: "it names " + s3.Name + " without a URL: set it to the host of " + ref("ENDPOINT")})
			}
		}
		if nv != v {
			app.Variables[k] = nv
			app.Rewrites = append(app.Rewrites, Rewrite{Variable: k, From: v, To: nv, Why: why})
		}
	}
}

// endpointURL is a URL to s3 with the bucket's endpoint in place of its scheme, host and port.
func endpointURL(v string, s3 *Service) (string, bool) {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", false
	}
	if h := u.Hostname(); h != s3.Slug && h != s3.Name {
		return "", false
	}
	rest := strings.TrimPrefix(v, u.Scheme+"://"+u.Host)
	if rest == "/" {
		rest = ""
	}
	return "${{" + s3.Slug + ".ENDPOINT}}" + rest, true
}
