package extfile

import (
	"fmt"
	"regexp"
	"strings"
)

// The names an extension may add to other services with own-variables. A variable is only its own when
// nothing reads it by itself: another address for a database, a proxy or a provider's key would send a
// service's data elsewhere, and some names make a runtime load code.

// platforms set these for every service.
var platforms = regexp.MustCompile(`^(SERVERA|RAILWAY)(_.*)?$`)

// runtimes are the names a shell, a program loader or a language's runtime reads. The first line is
// runsFromVariables of the server, which guards databases.
var runtimes = regexp.MustCompile(`^(` + strings.Join([]string{
	`BASH.*|ENV|SHELLOPTS|PROMPT_COMMAND|PS[0-4]|IFS|HOME|PATH|LD_.*|GCONV_PATH|PERL.*|PYTHON.*|NODE_.*|.*_ARGS|.*_EXTRA_FLAGS`,
	`DYLD_.*|GLIBC_.*|MALLOC_.*|LOCPATH|NLSPATH|LANG|LANGUAGE|LC_.*|TZ|TZDIR|TMP|TEMP|TMPDIR|USER|LOGNAME|SHELL|TERM|PWD|OLDPWD|HOSTNAME|EDITOR|PAGER|XDG_.*`,
	`NPM_.*|YARN_.*|PNPM_.*|COREPACK_.*|BUN_.*|DENO_.*|V8_.*|UV_.*|PIP_.*|VIRTUAL_ENV|CONDA_.*|RUBY.*|BUNDLE_.*|GEM_.*|RACK_.*|RAILS_.*|SECRET_KEY_BASE`,
	`JAVA_.*|JDK_.*|JVM_.*|CLASSPATH|MAVEN_.*|GRADLE_.*|SPRING_.*|PHP.*|COMPOSER_.*|APP_KEY|APP_ENV|APP_DEBUG|DOTNET_.*|CORECLR_.*|COR_.*|ASPNETCORE_.*`,
	`GO(ARCH|OS|BIN|CACHE|DEBUG|ENV|EXPERIMENT|FIPS.*|FLAGS|GC|MAXPROCS|MEMLIMIT|MODCACHE|PATH|PRIVATE|ROOT|SUMDB|TMPDIR|TOOLCHAIN|TRACEBACK|TRACE|WORK)|CGO_.*|RUST_.*|CARGO_.*|ERL_.*|ELIXIR_.*|MIX_.*|RELEASE_.*|DJANGO_.*|FLASK_.*|UVICORN_.*|GUNICORN_.*|WEB_CONCURRENCY|CELERY_.*`,
	`NEXT_.*|NUXT_.*|VITE_.*|REACT_APP_.*|ASTRO_.*|WP_.*|WORDPRESS_.*|DEBUG|CI|GIT_.*|SSH_.*|.*_OPTS|.*_OPTIONS`,
	`SSL.*|OPENSSL_.*|CURL_.*|REQUESTS_CA_BUNDLE|KRB5.*|GNUTLS_.*`,
}, `|`) + `)$`)

// clients are the names databases, providers and their libraries read by themselves.
var clients = regexp.MustCompile(`^(` + strings.Join([]string{
	`PORT|HOST|BIND|LISTEN|.*_?PROXY|(.*_)?DATABASE_(URL|HOST|USER|PASSWORD)|DB_.*|(.*_)?REDIS(_.*|CLI_.*)?|VALKEY.*|PG.*|POSTGRES.*|MYSQL.*|MARIADB.*|MONGO.*|SQL.*`,
	`PRISMA_.*|MEMCACHE.*|AMQP_.*|RABBITMQ_.*|KAFKA_.*|NATS_.*|ELASTIC.*|SMTP_.*|MAIL_.*|EMAIL_.*|S3_.*|MINIO_.*`,
	`AWS_.*|AMAZON_.*|GOOGLE_.*|GCP_.*|GCLOUD_.*|CLOUDSDK_.*|GEMINI_.*|VERTEX_.*|AZURE_.*|ARM_.*|CLOUDFLARE_.*|CF_.*|DIGITALOCEAN_.*|HCLOUD_.*|HETZNER_.*|VERCEL_.*|NETLIFY_.*|HEROKU_.*|FLY_.*`,
	`OPENAI_.*|ANTHROPIC_.*|CLAUDE_.*|MISTRAL_.*|COHERE_.*|GROQ_.*|HF_.*|HUGGINGFACE_.*|HUGGING_FACE_.*|REPLICATE_.*|LANGCHAIN_.*|LANGSMITH_.*`,
	`STRIPE_.*|PAYPAL_.*|TWILIO_.*|SENDGRID_.*|RESEND_.*|MAILGUN_.*|POSTMARK_.*|SLACK_.*|DISCORD_.*|TELEGRAM_.*|SUPABASE_.*|FIREBASE_.*|CLERK_.*|AUTH_.*|AUTH0_.*|NEXTAUTH_.*|OAUTH_.*`,
	`GITHUB_.*|GH_.*|GITLAB_.*|DOCKER_.*|KUBE.*|VAULT_.*|CONSUL_.*|OTEL_.*|SENTRY_.*|DD_.*|DATADOG_.*|NEW_RELIC_.*|HONEYCOMB_.*|POSTHOG_.*|LOGTAIL_.*`,
	`JWT_.*|SECRET|SECRET_KEY|API_KEY|TOKEN|PASSWORD|USERNAME|URL|BASE_URL`,
}, `|`) + `)$`)

func ofServera(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "SERVERA_") }

// OwnVariable refuses a name that an extension may not add to other services.
func OwnVariable(name string) error {
	const at = "x-servera.extension.variables"
	switch {
	case !upperName.MatchString(name):
		return fmt.Errorf("%s: %q must be capital letters, digits and _, beginning with a letter", at, name)
	case platforms.MatchString(name):
		return fmt.Errorf("%s: %s is a name the platform gives to services: use one of the extension's own", at, name)
	case runtimes.MatchString(name):
		return fmt.Errorf("%s: %s is read by shells or languages themselves and could change what a service runs: use a name of the extension's own", at, name)
	case clients.MatchString(name):
		return fmt.Errorf("%s: %s is read by common libraries themselves and could send a service's data elsewhere: use a name of the extension's own", at, name)
	}
	return nil
}
