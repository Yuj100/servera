#!/usr/bin/env bash
# Installs a private Servera (ADR 0099) in a fresh Ubuntu 24.04 virtual machine, as the Mac app's
# helper does, and checks what makes it private and what must work all the same:
#   1. runs cut off in the middle of a package, after the name was given, after .env was written and
#      before the database first ran are gone on with, with the same name and key
#   2. the name is held, never pointed anywhere; no certificate is asked for; the edge listens on
#      the machine only
#   3. an app opens at http://<label>.localhost through the edge, and a service reaches its bucket
#   4. what needs the outside is refused with a reason
#   5. a second run upgrades, and a reboot brings everything back
#
# The names service is a stand-in inside the VM that records every call.
# Needs Lima (brew install lima). Usage: scripts/vm-private-install-test.sh [--keep]
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
VM=servera-private
KEEP=0
[ "${1:-}" = "--keep" ] && KEEP=1
REG=ghcr.io/servera-build/servera
V=v0.0.0-private.1
WORK=$(mktemp -d)
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')

step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
vm() { limactl shell --workdir / "$VM" "$@"; }
vmsh() { vm sudo bash -c "$1"; }
check() { # DESC NEEDLE SHELL-COMMAND
  local out
  out=$(vmsh "$3" 2>&1 || true)
  if grep -qF -- "$2" <<<"$out"; then ok "$1"; else fail "$1: expected '$2' in: $(tail -c 600 <<<"$out")"; fi
}
eventually() { # SECONDS DESC NEEDLE SHELL-COMMAND
  local end=$((SECONDS + $1))
  while [ $SECONDS -lt $end ]; do
    grep -qF -- "$3" <<<"$(vmsh "$4" 2>&1 || true)" && { ok "$2"; return; }
    sleep 3
  done
  check "$2" "$3" "$4"
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }

cleanup() {
  if [ "$KEEP" -eq 0 ]; then limactl delete -f "$VM" >/dev/null 2>&1 || true; else echo "VM kept: limactl shell $VM"; fi
  rm -rf "$WORK"
}
trap cleanup EXIT
command -v limactl >/dev/null || fail "install Lima first: brew install lima"

step "Images and a fresh Ubuntu 24.04 VM"
for t in server agent; do
  docker build -q -f "$ROOT/deploy/docker/Dockerfile" --target "$t" --platform "linux/$ARCH" --build-arg VERSION="$V" -t "$REG-$t:$V" "$ROOT" >/dev/null
done
docker save -o "$WORK/servera.tar" "$REG-server:$V" "$REG-agent:$V"
limactl delete -f "$VM" >/dev/null 2>&1 || true
limactl create --name "$VM" --cpus 4 --memory 6 --disk 40 --mount-none --tty=false template://ubuntu-24.04 >/dev/null 2>&1
limactl start "$VM" >/dev/null 2>&1
limactl copy "$ROOT/scripts/install.sh" "$VM:/tmp/install.sh"
limactl copy "$WORK/servera.tar" "$VM:/tmp/servera.tar"
cat > "$WORK/names.py" <<'PY'
import http.server, json
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        with open("/var/log/names.log", "a") as f: f.write(self.path + "\n")
        hold = self.path == "/v1/hold"
        out = {"name": "k7f3q", "fqdn": "k7f3q.servera.run", "held": True}
        if hold: out["key"] = "k" * 43
        b = json.dumps(out, separators=(",", ":")).encode()
        self.send_response(201 if hold else 200); self.end_headers(); self.wfile.write(b)
    def log_message(self, *a): pass
http.server.ThreadingHTTPServer(("0.0.0.0", 7777), H).serve_forever()
PY
limactl copy "$WORK/names.py" "$VM:/tmp/names.py"
vmsh "install -m 0755 /tmp/names.py /usr/local/bin/names.py
printf '[Service]\nExecStart=/usr/bin/python3 /usr/local/bin/names.py\n[Install]\nWantedBy=multi-user.target\n' > /etc/systemd/system/names.service
systemctl enable --now names.service" >/dev/null 2>&1
# Containers reach the stand-in at the VM's own address.
IP=$(vmsh "ip -4 route get 1.1.1.1" | grep -o 'src [0-9.]*' | cut -d' ' -f2)
NAMES="SERVERA_NAMES_URL=http://$IP:7777"
INSTALL="env $NAMES bash /tmp/install.sh --version $V --images /tmp/servera.tar --private --node-name studio-mac --yes"
ok "VM up"

step "Cut off four times, then finished"
# In the middle of Docker's packages: the next run must finish them, and get what is still missing.
CUT="pkill -KILL -f '[/]tmp/install.sh'; pkill -KILL apt-get; pkill -KILL dpkg; true"
vmsh "$INSTALL >/tmp/zero.log 2>&1 & p=\$!; while ! grep -q 'unpack.* docker-ce' /var/log/dpkg.log && kill -0 \$p 2>/dev/null; do sleep 0.02; done; $CUT" || true
vmsh "command -v dockerd >/dev/null && systemctl is-active docker >/dev/null" && fail "the packages were installed before the cut"
# The first cut: the name is given and .env is not written.
vmsh "$INSTALL >/tmp/one.log 2>&1 & p=\$!; while [ ! -s /opt/servera/.free-name/v1/hold ] && kill -0 \$p 2>/dev/null; do sleep 0.02; done; pkill -KILL -P \$p; kill -KILL \$p; true" || true
vmsh "test -s /opt/servera/.free-name/v1/hold || test -s /opt/servera/.env" || fail "the first run left no name: $(vmsh 'tail -5 /tmp/one.log')"
# The second: .env is there, the stack is not.
vmsh "$INSTALL >/tmp/two.log 2>&1 & p=\$!; while [ ! -s /opt/servera/.env ] && kill -0 \$p 2>/dev/null; do sleep 0.02; done; pkill -KILL -P \$p; kill -KILL \$p; true" || true
vmsh "test -s /opt/servera/.env" || fail "the second run wrote no .env: $(vmsh 'tail -5 /tmp/two.log')"
SECRET=$(vmsh "grep SERVERA_SECRET_KEY= /opt/servera/.env | sha256sum")
# The last: the stack's containers are made and its database never ran. That is no installation to upgrade.
vmsh "$INSTALL >/tmp/three.log 2>&1 & p=\$!; while [ -z \"\$(docker ps -aq -f name=servera-server)\" ] && kill -0 \$p 2>/dev/null; do sleep 0.02; done; pkill -KILL -f 'docker-compose|docker compose'; pkill -KILL -P \$p; kill -KILL \$p; true" || true
printf '  the database at the cut: %s\n' "$(vmsh "docker inspect -f '{{.State.StartedAt}}' servera-db" 2>&1 || true)"
vmsh "$INSTALL" > "$WORK/install.log" 2>&1 || fail "install: $(tail -15 "$WORK/install.log")"
check "one name claimed over five runs" "1" "grep -c /v1/hold /var/log/names.log"
[ "$SECRET" = "$(vmsh "grep SERVERA_SECRET_KEY= /opt/servera/.env | sha256sum")" ] || fail "the last run made new secrets"
TOKEN=$(vmsh "sed -n 's/^SERVERA_SETUP_TOKEN=//p' /opt/servera/.env")
[ -n "$TOKEN" ] && ! grep -q "$TOKEN" "$WORK/install.log" || fail "the installer printed the setup token"
ok "the setup token is not in the installer's output"

# The firewall lets SSH in only, and the stand-in is on the machine itself.
vmsh "ufw allow 7777/tcp && docker restart servera-server" >/dev/null 2>&1

step "Owner, an app and a bucket"
API="curl -sS -c /tmp/jar -b /tmp/jar -H Content-Type:application/json http://127.0.0.1:8080/api/v1"
check "the owner account" "owner@example.com" "sleep 5; $API/setup -d '{\"email\":\"owner@example.com\",\"password\":\"vm-test-password-123\",\"setupToken\":\"$TOKEN\"}'"
check "the API says it is private" '"door":"none"' "$API/me"
check "the server has its given name" '"name":"studio-mac"' "$API/nodes"
PROJECT_JSON=$(vmsh "$API/projects -d '{\"name\":\"home\"}'")
PROJECT=$(json 'd["project"]["id"]' <<<"$PROJECT_JSON")
ENV=$(vmsh "$API/projects/$PROJECT" | json 'd["environments"][0]["id"]')
SVC=$(vmsh "$API/projects/$PROJECT/services -d '{\"name\":\"hello\",\"source\":{\"type\":\"image\",\"image\":\"traefik/whoami:v1.10\"},\"deploy\":true}'" | json 'd["id"]')
DOMAIN=$(vmsh "$API/services/$SVC/domains?environment=$ENV -d '{}'")
HOST=$(json 'd["hostname"]' <<<"$DOMAIN")
LOCAL="${HOST%%.*}.localhost"
APP="curl -sS --max-time 10 --resolve $LOCAL:80:127.0.0.1 http://$LOCAL/"
eventually 240 "the app opens at http://$LOCAL" "Hostname" "$APP"
check "its domain names the local address" "\"localHostname\":\"$LOCAL\"" "$API/services/$SVC/domains?environment=$ENV"
check "the dashboard opens under .localhost" "needsSetup" "curl -sS --resolve k7f3q.servera.run.localhost:80:127.0.0.1 http://k7f3q.servera.run.localhost/api/v1/setup"
check "an environment's network finds the storage host at the edge" "AccessDenied" \
  "docker run --rm --network \$(docker network ls --format '{{.Name}}' | grep -m1 '^servera-env') curlimages/curl:8.11.1 -sS --max-time 10 http://s3.k7f3q.servera.run/any-bucket/key"

step "Private"
eventually 90 "the name was renewed" "/v1/renew" "cat /var/log/names.log"
if vmsh "grep -q '/update' /var/log/names.log"; then fail "a certificate challenge was asked for"; fi
ok "no certificate challenge"
CONFIG=$(vmsh 'curl -sS --unix-socket "$(ls /var/lib/docker/volumes/*edge-admin/_data/admin.sock)" http://localhost/config/')
grep -q "$LOCAL" <<<"$CONFIG" || fail "the edge's configuration: $(head -c 400 <<<"$CONFIG")"
if grep -q '"tls"' <<<"$CONFIG"; then fail "the edge has a TLS configuration"; fi
if vmsh "docker exec servera-edge ls /data/caddy/acme 2>/dev/null | grep -q ."; then fail "the edge opened a certificate account"; fi
ok "the edge knows no certificate authority"
if vmsh "ss -ltnH '( sport = :80 or sport = :443 or sport = :8080 )' | awk '{print \$4}' | grep -v '^127.0.0.1:'"; then fail "a port is open beyond the machine"; fi
ok "80, 443 and 8080 are open to the machine only"
check "a TCP proxy is refused with a reason" "this installation is private" "$API/services/$SVC/tcp-proxies?environment=$ENV -d '{\"applicationPort\":80}'"
check "another server is refused with a reason" "this installation is private" "$API/nodes -d '{\"name\":\"other\"}'"

step "Again, and after a reboot"
vmsh "$INSTALL" >"$WORK/again.log" 2>&1 || fail "second run: $(tail -15 "$WORK/again.log")"
check "still one name" "1" "grep -c /v1/hold /var/log/names.log"
check "still private" '"door":"none"' "$API/me"
limactl stop "$VM" >/dev/null 2>&1
limactl start "$VM" >/dev/null 2>&1
eventually 240 "the app is back after a reboot" "Hostname" "$APP"
printf '\n\033[1;32mPrivate installation test passed.\033[0m\n'
