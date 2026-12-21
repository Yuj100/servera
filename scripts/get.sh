#!/bin/sh
# Install Servera on this server with one command:
#
#   curl -fsSL https://get.servera.build | sudo bash
#
# get.servera.build sends you here. This script does little: it finds the newest Servera release,
# downloads that release's own installer (install.sh), checks it against the release's
# checksums.txt, and runs it. The installer asks for the dashboard's and the apps' domains; it
# explains everything it does before it does it (docs/guides/installation.md).
#
# Options are the installer's, after `-s --`:
#
#   curl -fsSL https://get.servera.build | sudo bash -s -- --panel-domain servera.example.com \
#     --apps-domain apps.example.com --yes
#
# SERVERA_VERSION=v0.4.0 installs that release instead of the newest. To read the installer first,
# download it from the release (https://github.com/servera-build/servera/releases) and run it.
set -eu

REPO=${SERVERA_REPO:-servera-build/servera}
API=${SERVERA_API:-https://api.github.com}
DOWNLOADS=${SERVERA_DOWNLOADS:-https://github.com}

say() { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run it as root: curl -fsSL https://get.servera.build | sudo bash"
command -v curl >/dev/null || die "curl is needed"
command -v bash >/dev/null || die "bash is needed"
command -v sha256sum >/dev/null || die "sha256sum is needed"

# The newest release: the newest final one once there is one, else the newest release candidate.
# GitHub lists releases newest first; drafts are not listed to anyone without access.
version=${SERVERA_VERSION:-}
if [ -z "$version" ]; then
  say "Finding the newest Servera release"
  # One "tag prerelease" pair per line, in the list's order.
  if list=$(curl -fsSL -H 'Accept: application/vnd.github+json' "$API/repos/$REPO/releases?per_page=30" 2>/dev/null); then
    pairs=$(printf '%s' "$list" | tr ',' '\n' | sed -n 's/.*"tag_name": *"\([^"]*\)".*/T \1/p; s/.*"prerelease": *\(true\|false\).*/P \1/p' |
      awk '$1=="T"{t=$2} $1=="P"{print t, $2}')
  else
    # GitHub's API answers 60 requests an hour per address, and homes behind one provider address
    # share them. The releases' feed has no such limit; a version with a hyphen is a candidate.
    list=$(curl -fsSL "$DOWNLOADS/$REPO/releases.atom") || die "cannot read the releases of $REPO from GitHub"
    pairs=$(printf '%s' "$list" | sed -n 's|.*/releases/tag/\(v[0-9][0-9A-Za-z.+-]*\)".*|\1|p' | awk '{print $1, ($1 ~ /-/ ? "true" : "false")}')
  fi
  version=$(printf '%s\n' "$pairs" | awk '$2=="false"{print $1; exit}')
  [ -n "$version" ] || version=$(printf '%s\n' "$pairs" | awk 'NF==2{print $1; exit}')
  [ -n "$version" ] || die "no release of $REPO was found"
fi
case $version in
  v[0-9]*) ;;
  *) die "not a release version: $version" ;;
esac

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
base="$DOWNLOADS/$REPO/releases/download/$version"
say "Downloading the installer of Servera $version"
curl -fsSL "$base/install.sh" -o "$dir/install.sh" || die "cannot download $base/install.sh"
curl -fsSL "$base/checksums.txt" -o "$dir/checksums.txt" || die "cannot download $base/checksums.txt"
want=$(awk '$2=="install.sh"{print $1}' "$dir/checksums.txt")
got=$(sha256sum "$dir/install.sh" | awk '{print $1}')
[ -n "$want" ] && [ "$want" = "$got" ] || die "install.sh does not match the release's checksums.txt"

# The installer asks its questions on the terminal: this script came in through a pipe, so its
# standard input is not one.
if [ -t 0 ]; then
  bash "$dir/install.sh" --version "$version" "$@"
elif (exec </dev/tty) 2>/dev/null; then
  # In this process's place, not under it: in "curl | sudo bash", sudo hands the terminal to the
  # program it started, and Ubuntu 26.04's (sudo-rs) leaves one below it stopped at its second
  # question. The installer is read from an open file, so its folder can go first.
  exec 9<"$dir/install.sh"
  rm -rf "$dir"
  exec bash /dev/fd/9 --version "$version" "$@" </dev/tty
else
  bash "$dir/install.sh" --version "$version" "$@"
fi
