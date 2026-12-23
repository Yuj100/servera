#!/usr/bin/env bash
# Replaces the installation's own secrets with new ones (ADR 0116): after a lost laptop with a copy of
# .env, an administrator who left, or whenever they may have been read.
#
# It replaces, in /opt/servera/.env and everywhere they are used:
#
#   - SERVERA_SECRET_KEY: every value in Servera's database that is sealed with it is opened with the
#     old key and sealed with the new one
#   - SERVERA_DB_PASSWORD, the password of Servera's own database
#   - SERVERA_NODE_TOKEN, which this server's agent signs in with
#   - SERVERA_STORAGE_ADMIN_TOKEN and SERVERA_STORAGE_RPC_SECRET, of the object storage
#   - SERVERA_SETUP_TOKEN
#
# and signs everyone out, when asked to. What it does:
#
#   1. checks that this is the server Servera runs on, that no update or move is under way and that
#      everything opens with the key there is
#   2. keeps a copy of .env and a dump of Servera's database (mode 600)
#   3. stops the control plane and changes the database, in one transaction
#   4. writes the new .env and restarts Servera's own containers. Apps keep running
#   5. waits until Servera is healthy and checks that everything opens. When this server's agent or the
#      object storage does not come back it says so: the secrets are replaced all the same
#
# Cut off at any point, it is run again and goes on where it stopped; --sign-out counts then too.
#
#   sudo /opt/servera/rotate-secrets.sh             # asks first
#   sudo /opt/servera/rotate-secrets.sh --check     # only step 1
#
# Flags:
#   --check              say whether it can be done now, change nothing
#   --yes                do not ask
#   --sign-out           sign everyone out: every browser and every paired app
#   --dir DIR            installation directory (default /opt/servera)
#   --compose-file F     compose file (default DIR/compose.yaml)
#   --env-file F         the file with the secrets (default DIR/.env)
#   --state-dir DIR      where the old .env and the dump are kept (default /var/lib/servera/rotate-secrets)
#   --health-url URL     control-plane health URL (default http://127.0.0.1:8080/healthz)
#   --timeout SECONDS    how long to wait for health (default 180)
set -euo pipefail

DIR=/opt/servera
COMPOSE_FILE=""
ENV_FILE=""
STATE_DIR=/var/lib/servera/rotate-secrets
HEALTH_URL=http://127.0.0.1:8080/healthz
TIMEOUT=180
CHECK=0
YES=0
SIGN_OUT=""
# The tests have their own.
LOCK_DIR=${SERVERA_UPGRADE_STATE_DIR:-/var/lib/servera/upgrade}

log()  { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case $1 in
    --check)        CHECK=1; shift ;;
    --yes)          YES=1; shift ;;
    --sign-out)     SIGN_OUT=1; shift ;;
    --dir)          DIR=$2; shift 2 ;;
    --compose-file) COMPOSE_FILE=$2; shift 2 ;;
    --env-file)     ENV_FILE=$2; shift 2 ;;
    --state-dir)    STATE_DIR=$2; shift 2 ;;
    --health-url)   HEALTH_URL=$2; shift 2 ;;
    --timeout)      TIMEOUT=$2; shift 2 ;;
    -h|--help)      awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done
COMPOSE_FILE=${COMPOSE_FILE:-$DIR/compose.yaml}
ENV_FILE=${ENV_FILE:-$DIR/.env}
[ -f "$COMPOSE_FILE" ] || die "no compose file at $COMPOSE_FILE"
[ -f "$ENV_FILE" ] || die "no env file at $ENV_FILE"
[ -r "$ENV_FILE" ] && [ -w "$ENV_FILE" ] || die "run this as root: sudo $0"

# Every file made here holds secrets.
umask 077

# In the order they are written. compose would take one of these from the caller's environment before
# the one in .env.
KEYS=(SERVERA_DB_PASSWORD SERVERA_SECRET_KEY SERVERA_NODE_TOKEN SERVERA_SETUP_TOKEN SERVERA_STORAGE_RPC_SECRET SERVERA_STORAGE_ADMIN_TOKEN)
unset "${KEYS[@]}"

# value prints what a key has in an env file, without quotes.
value() { sed -n "s/^$1=//p" "$2" | tail -1 | sed -e "s/^'\(.*\)'\$/\1/" -e 's/^"\(.*\)"$/\1/'; }
compose() { docker compose --project-directory "$DIR" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"; }
# up runs `compose up -d` quietly and shows compose's output only when it fails.
up() {
  local out
  if ! out=$(compose up -d "$@" 2>&1); then
    printf '%s\n' "$out" >&2
    return 1
  fi
}
to_disk() { sync "$@" 2>/dev/null || sync; }

# ---- 1. can it be done now ------------------------------------------------------------------------

for k in SERVERA_SECRET_KEY SERVERA_DB_PASSWORD SERVERA_NODE_TOKEN; do
  [ -n "$(value "$k" "$ENV_FILE")" ] && continue
  [ -z "$(value SERVERA_SERVER_URL "$ENV_FILE")" ] ||
    die "Servera itself runs on another server: run this there. This server has one secret, its token: Servers → this server → New Join Command… in the dashboard replaces it"
  die "$ENV_FILE has no $k: this is not the server Servera runs on"
done
for c in docker openssl curl; do
  command -v "$c" >/dev/null || die "$c is needed"
done

# One change of this server at a time: upgrade.sh, the dashboard's updates and a move of Servera to
# another server hold the same lock.
if command -v flock >/dev/null; then
  mkdir -p "$LOCK_DIR"
  exec 9>"$LOCK_DIR/lock"
  flock -n 9 || die "an update is running, or Servera is moving to or from this server; try again when it has finished"
fi
for c in servera-upgrader servera-mover servera-receiver; do
  [ "$(docker inspect -f '{{.State.Running}}' "$c" 2>/dev/null || true)" != true ] ||
    die "an update is running, or Servera is moving to or from this server; try again when it has finished"
done

# The image as it runs, not what a tag means by now.
IMAGE=$(docker inspect -f '{{.Image}}' servera-server 2>/dev/null || true)
IMAGE=${IMAGE:-$(value SERVERA_SERVER_IMAGE "$ENV_FILE")}
[ -n "$IMAGE" ] || die "servera-server was not found: start Servera first"
DATA=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/servera-server"}}{{.Name}}{{end}}{{end}}' servera-server 2>/dev/null || true)
DATA=${DATA:-servera_servera-server-data}
# An older version takes a command it does not know for no command, and starts a second control plane.
docker run --rm --pull never --entrypoint grep "$IMAGE" -q "usage: servera-server rotate-secrets" /usr/local/bin/servera-server ||
  die "the version of Servera that runs here cannot do this yet: upgrade first (sudo $DIR/upgrade.sh)"

# tool works on the database, beside the control plane or instead of it. Secrets reach it on standard
# input: neither the list of processes nor docker inspect shows them.
tool() {
  docker rm -f servera-rotate-secrets >/dev/null 2>&1 || true
  docker run --rm -i --pull never --no-healthcheck --name servera-rotate-secrets --network servera-system \
    -v "$DATA:/var/lib/servera-server" \
    -e "SERVERA_DATABASE_URL=postgres://servera@servera-db:5432/servera?sslmode=disable" \
    "$IMAGE" rotate-secrets "$1"
}
# opens is what .env has for the database, as tool check reads it.
opens() {
  printf 'OLD_SECRET_KEY=%s\n' "$(value SERVERA_SECRET_KEY "$ENV_FILE")"
  printf 'OLD_DB_PASSWORD=%s\n' "$(value SERVERA_DB_PASSWORD "$ENV_FILE")"
}
reason() { sed -n 's/^error: //p' <<<"$1" | tail -1; }

# There from before the first change until everything is verified. "together" in it says that .env and
# the database go together again: upgrade.sh waits for that, and for no more.
RUN="$STATE_DIR/unfinished"
if [ ! -d "$RUN" ]; then
  FOUND=$({
    opens
    printf 'STORAGE_ADMIN_TOKEN=%s\n' "$(value SERVERA_STORAGE_ADMIN_TOKEN "$ENV_FILE")"
  } | tool check 2>&1) || die "nothing was changed: $(reason "$FOUND" | grep . || echo "$FOUND")"
  COUNT=$(sed -n 's/^\([0-9]*\) sealed values.*/\1/p' <<<"$FOUND")
  STORAGE=$(sed -n 's/^storage: //p' <<<"$FOUND")
  [ -z "$STORAGE" ] || warn "the object storage does not work now, and new secrets do not repair it ($STORAGE). See docker logs servera-storage"
  if [ "$CHECK" -eq 1 ]; then
    log "The secrets can be replaced now: all $COUNT sealed values open with the key in $ENV_FILE"
    exit 0
  fi

  if [ "$YES" -eq 0 ]; then
    [ -t 0 ] || die "nobody can answer here: add --yes, and --sign-out to sign everyone out"
    cat <<TEXT

  This gives the installation a new secret key, database password, server token and storage tokens.

    - Your apps and databases keep running. The dashboard and buckets are away for about a minute.
    - Deploys and backups that run now are broken off.
    - $ENV_FILE changes: the copy you keep elsewhere has to be saved again.

TEXT
    read -r -p "  Replace them now? [y/N] " answer
    case $answer in y | Y | yes) ;; *) die "nothing was changed" ;; esac
    if [ -z "$SIGN_OUT" ]; then
      read -r -p "  Sign everyone out too, in every browser and paired app? [y/N] " answer
      case $answer in y | Y | yes) SIGN_OUT=1 ;; esac
    fi
  fi

  # ---- 2. what it was, and what it will be ----------------------------------------------------------

  NEXT="$STATE_DIR/preparing"
  mkdir -p "$STATE_DIR"
  chmod 700 "$STATE_DIR"
  rm -rf "$NEXT" "$STATE_DIR"/*/new.env "$STATE_DIR"/*/attempt* "$STATE_DIR"/*/together
  mkdir "$NEXT"
  STAMP=$(date -u +%Y%m%dT%H%M%SZ)
  log "Keeping $ENV_FILE and a dump of Servera's database in $STATE_DIR/$STAMP"
  cat "$ENV_FILE" >"$NEXT/old.env"
  docker exec servera-db pg_dump -U servera -d servera -Fc >"$NEXT/before.dump" || die "the database could not be dumped; nothing was changed"
  [ -s "$NEXT/before.dump" ] || die "the dump of the database is empty; nothing was changed"
  docker exec -i servera-db pg_restore --list >/dev/null <"$NEXT/before.dump" || die "the dump of the database is not readable; nothing was changed"
  for k in "${KEYS[@]}"; do
    # An older .env has no setup token: the server makes one while it needs it.
    [ -n "$(value "$k" "$ENV_FILE")" ] || continue
    case $k in
      SERVERA_SECRET_KEY)  new=$(openssl rand -base64 32) ;;
      SERVERA_DB_PASSWORD) new=$(openssl rand -hex 24) ;;
      SERVERA_SETUP_TOKEN) new=$(openssl rand -hex 16) ;;
      *)                   new=$(openssl rand -hex 32) ;;
    esac
    [ -n "$new" ] || die "openssl made no secret; nothing was changed"
    printf '%s=%s\n' "$k" "$new" >>"$NEXT/new.env"
  done
  new=""
  printf 'ATTEMPT=%s\nSTAMP=%s\nSIGN_OUT=%s\n' "$STAMP-$(openssl rand -hex 6)" "$STAMP" "${SIGN_OUT:-0}" >"$NEXT/attempt"
  to_disk "$NEXT"/*
  mv "$NEXT" "$RUN" # from here on the new secrets are known, whatever happens
  to_disk
else
  [ "$CHECK" -eq 0 ] || { log "An earlier run was cut off: run $0 without --check, and it goes on"; exit 0; }
  log "Going on with the run of $(value STAMP "$RUN/attempt") that was cut off"
  if [ -n "$SIGN_OUT" ] && [ "$(value SIGN_OUT "$RUN/attempt")" != 1 ]; then
    sed 's/^SIGN_OUT=.*/SIGN_OUT=1/' "$RUN/attempt" >"$RUN/attempt.next"
    to_disk "$RUN/attempt.next"
    mv "$RUN/attempt.next" "$RUN/attempt"
  fi
fi
STAMP=$(value STAMP "$RUN/attempt")
KEPT="$STATE_DIR/$STAMP"

# on_exit starts the control plane again when this ends early. Whether the database has changed or not,
# that does no harm: with an .env the database does not go with it cannot connect.
STOPPED=0
on_exit() {
  local rc=$?
  trap - EXIT
  if [ "$rc" -ne 0 ] && [ "$STOPPED" = 1 ]; then
    up --no-deps servera-server || true
    if [ -d "$RUN" ]; then
      warn "this is not finished: run $0 again, and it goes on where it stopped"
    fi
  fi
  exit "$rc"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

# ---- 3. the database --------------------------------------------------------------------------------

# Everything but the database is as it was before the new secrets: it may be stopped, after a restart.
up --no-deps servera-db || die "Servera's database did not start"
STOPPED=1
log "Stopping the control plane (apps keep running)"
compose stop servera-server >/dev/null 2>&1 || die "the control plane could not be stopped"
log "Sealing the database's secrets with the new key"
rc=0
OUT=$({
  printf 'OLD_SECRET_KEY=%s\n' "$(value SERVERA_SECRET_KEY "$RUN/old.env")"
  printf 'OLD_DB_PASSWORD=%s\n' "$(value SERVERA_DB_PASSWORD "$RUN/old.env")"
  printf 'NEW_SECRET_KEY=%s\n' "$(value SERVERA_SECRET_KEY "$RUN/new.env")"
  printf 'NEW_DB_PASSWORD=%s\n' "$(value SERVERA_DB_PASSWORD "$RUN/new.env")"
  cat "$RUN/attempt"
} | tool apply 2>&1) || rc=$?
if [ "$rc" -eq 3 ]; then # for certain: the new secrets are used nowhere
  # Unless .env has them already, and an older database was put back since: then both are needed.
  [ "$(value SERVERA_SECRET_KEY "$ENV_FILE")" = "$(value SERVERA_SECRET_KEY "$RUN/new.env")" ] || rm -rf "$RUN"
  die "nothing was changed: $(reason "$OUT")"
fi
[ "$rc" -eq 0 ] || die "the database did not say whether it was changed: $(reason "$OUT" | grep . || echo "$OUT")"
sed 's/^/    /' <<<"$OUT"

# ---- 4. .env and the containers -----------------------------------------------------------------------

log "Writing the new secrets to $ENV_FILE"
awk '{ i = index($0, "="); k = substr($0, 1, i - 1) }
  NR == FNR { new[k] = substr($0, i + 1); next }
  i && k in new { print k "=" new[k]; next }
  { print }' "$RUN/new.env" "$ENV_FILE" >"$ENV_FILE.rotating"
[ "$(wc -l <"$ENV_FILE.rotating")" -ge "$(wc -l <"$ENV_FILE")" ] || die "$ENV_FILE could not be written"
chown --reference="$ENV_FILE" "$ENV_FILE.rotating" 2>/dev/null || true
to_disk "$ENV_FILE.rotating"
mv "$ENV_FILE.rotating" "$ENV_FILE"
to_disk
FOUND=$(opens | tool check 2>&1) || die "the database does not go with the new $ENV_FILE: $(reason "$FOUND" | grep . || echo "$FOUND")"
: >"$RUN/together"
to_disk
log "Restarting Servera's own containers"
# The agent comes last: until then the running one wakes sleeping services and serves functions here.
REST=$(compose config --services | grep -vx servera-agent) || die "$COMPOSE_FILE names no services"
# shellcheck disable=SC2086 # one word per service
up $REST || die "Servera's containers did not start"

# ---- 5. verify -----------------------------------------------------------------------------------------

healthy() { curl -fsS "$HEALTH_URL" >/dev/null 2>&1; }
# The agent's container is a new one: what its log says was said with the new token.
agent_back() { docker logs servera-agent 2>&1 | grep -c '"connected to control plane"' >/dev/null; }
within() { # seconds command
  local deadline=$((SECONDS + $1))
  until "$2"; do
    [ $SECONDS -lt $deadline ] || return 1
    sleep 2
  done
}
within "$TIMEOUT" healthy ||
  die "Servera has the new secrets and did not become healthy within ${TIMEOUT}s; see docker logs servera-server. It can be updated as it is"
up || die "Servera's containers did not start"
AGENT_AWAY=0
within "$TIMEOUT" agent_back || AGENT_AWAY=1
SEEN=$(docker exec servera-server servera-server rotate-secrets verify 2>&1) ||
  die "Servera runs with the new secrets, but not everything goes with them: $(reason "$SEEN" | grep . || echo "$SEEN")"
STOPPED=0
SIGNED_OUT=$(value SIGN_OUT "$RUN/attempt") # what the database was asked, and did

mv "$RUN" "$KEPT" # finished; what a run cut off here leaves behind, the next one deletes
rm -f "$KEPT/new.env" "$KEPT"/attempt* "$KEPT/together"
to_disk

UNTIL=$(date -u -d '+15 days' +%Y-%m-%d 2>/dev/null || date -u -v+15d +%Y-%m-%d)
log "This installation has new secrets. All $(sed -n 's/^\([0-9]*\) sealed values.*/\1/p' <<<"$SEEN") sealed values open with the new key"
if [ "$SIGNED_OUT" = 1 ]; then
  log "Everyone was signed out, in every browser and paired app"
else
  log "Nobody was signed out: browsers and paired apps that were signed in still are. Run this again with --sign-out to end that"
fi
[ "$AGENT_AWAY" -eq 0 ] ||
  warn "this server's agent did not connect within ${TIMEOUT}s: apps keep running, and nothing is deployed here until it does. See docker logs servera-agent"
STORAGE=$(sed -n 's/^storage: //p' <<<"$SEEN")
[ -z "$STORAGE" ] ||
  warn "the object storage does not work, so buckets are away ($STORAGE). See docker logs servera-storage"
cat <<TEXT

  What is left for you:

    - Save $ENV_FILE outside this server again, in place of the old copy.
    - The old .env is $KEPT/old.env, beside a dump of the database from before.
      Every backup of Servera's own database from before today opens only with the SERVERA_SECRET_KEY
      in it. Servera keeps its last 14 daily ones, so delete the folder after $UNTIL:
        sudo rm -r $KEPT
      If you keep older backups yourself, keep the old key with them.
    - Your apps' own passwords and keys, their databases' and their buckets' are as they were. Change
      those that may have been read: Servera cannot know which.
    - API tokens and the other servers' tokens are as they were: Servera keeps only their hashes, which
      open nothing. Servers → a server → New Join Command… gives one a new token.
    - The recovery key is as it was, or the copies of your backups elsewhere would not open any more. If
      it may have been read, change the access to the storage that holds them.
TEXT
THEIRS=$(sed -n 's/^from elsewhere: //p' <<<"$SEEN")
for k in SERVERA_GITHUB_TOKEN SERVERA_CLOUDFLARE_TOKEN; do
  [ -z "$(value "$k" "$ENV_FILE")" ] || THEIRS="${THEIRS:+$THEIRS
}$k in $ENV_FILE"
done
if [ -n "$THEIRS" ]; then
  printf '    - Servera also keeps what others gave you. If it may have been read, replace it where it was made:\n'
  printf '%s\n' "$THEIRS" | sed 's/^/        /'
fi
STAY=$(sed -n 's/^stays: //p' <<<"$SEEN")
if [ -n "$STAY" ]; then
  printf '    - These are as they were too:\n'
  printf '%s\n' "$STAY" | sed 's/^/        /'
fi
COPIES=$(sed -n 's/^old copy: //p' <<<"$SEEN")
if [ -n "$COPIES" ]; then
  printf '    - These servers keep an old copy of Servera, with the secrets of then. Press Delete… beside it, on the page of the server:\n'
  printf '%s\n' "$COPIES" | sed 's/^/        /'
fi
echo
