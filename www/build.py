#!/usr/bin/env python3
"""Builds servera.build into www/public: the home page from src/home.html, src/site.css and
src/site.js; the privacy and support pages below; and what search engines and AI assistants read
(sitemap.xml, robots.txt, llms.txt, a Markdown copy of the home page, structured data). The mark
comes from web/src/app/mark.ts and the template gallery from templates/. Run it after changing
any of them, and commit what it writes:

    python3 www/build.py

`--og` also renders the social preview image (public/og.png) with headless Chrome (set CHROME if
it is not in /Applications).
"""
from __future__ import annotations

import html
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent
REPO = ROOT.parent
PUBLIC = ROOT / "public"
SRC = ROOT / "src"
SITE = "https://servera.build"
DOCS = "https://docs.servera.build"
GITHUB_URL = "https://github.com/servera-build/servera"
DESCRIPTION = ("Servera is an open-source platform that deploys your apps, databases and domains on servers "
               "you control: push to deploy, previews for pull requests, databases with backups and "
               "point-in-time recovery, and a native Mac app.")


def git(*args: str) -> str:
    try:
        return subprocess.run(["git", *args], cwd=REPO, capture_output=True, text=True, check=True).stdout.strip()
    except (OSError, subprocess.CalledProcessError):
        return ""


# The release the page names: the newest release in CHANGELOG.md, so the release commit itself
# builds the page that names it.
VERSION = (re.search(r"^## (v\d[^ ]*) \(", (REPO / "CHANGELOG.md").read_text(), re.M) or [None, git("describe", "--tags", "--abbrev=0") or "v0.1.0"])[1]


def changed(*paths: str) -> str:
    """When any of these files last changed in git, as a date (for sitemap.xml)."""
    dates = [git("log", "-1", "--format=%cs", "--", p) for p in paths]
    return max([d for d in dates if d] or ["2026-12-20"])


# --- the mark, icons and templates ------------------------------------------------------------

MARK_TS = (REPO / "web/src/app/mark.ts").read_text()
HALVES = re.findall(r"'([^']+)'", re.search(r"export const MARK_HALVES =(.*?)(?:\n\n|\nexport|\Z)", MARK_TS, re.S).group(1))
MARK = '<svg viewBox="3 3 26 26" fill="currentColor" aria-hidden="true">' + "".join(f'<path d="{d}"/>' for d in HALVES) + "</svg>"
LOGOS = REPO / "web/src/assets/logos"
PG = (LOGOS / "postgresql.svg").read_text().strip()
REDIS = (LOGOS / "redis.svg").read_text().strip()
GITHUB = ('<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .3a12 12 0 0 0-3.8 23.38c.6.12.83-.26.83-.57v-2.02c-3.34.72-4.04-1.61-4.04-1.61-.55-1.39-1.34-1.76-1.34-1.76-1.09-.74.08-.73.08-.73 1.2.09 1.84 1.24 1.84 1.24 1.07 1.83 2.81 1.3 3.5 1 .1-.78.42-1.31.76-1.61-2.66-.3-5.47-1.33-5.47-5.93 0-1.31.47-2.38 1.24-3.22-.13-.3-.54-1.52.12-3.18 0 0 1-.32 3.3 1.23a11.5 11.5 0 0 1 6 0c2.28-1.55 3.29-1.23 3.29-1.23.66 1.66.25 2.88.12 3.18a4.65 4.65 0 0 1 1.23 3.22c0 4.61-2.8 5.63-5.48 5.92.43.37.81 1.1.81 2.22v3.29c0 .32.22.69.83.57A12 12 0 0 0 12 .3"/></svg>')


def meta(compose: str, key: str) -> str:
    m = re.search(rf"^  {key}: (.+)$", compose, re.M)
    return m.group(1).strip().strip('"') if m else ""


def scope_svg(svg: str, prefix: str) -> str:
    """An icon's own ids and classes, renamed after its template: inline on one page, a <style> in
    one icon or a gradient's id would otherwise reach every other icon."""
    svg = re.sub(r"<\?xml[^>]*>\s*", "", svg)
    for name in set(re.findall(r'\bid="([^"]+)"', svg)):
        svg = re.sub(rf'\bid="{re.escape(name)}"', f'id="{prefix}-{name}"', svg)
        svg = svg.replace(f"url(#{name})", f"url(#{prefix}-{name})").replace(f'href="#{name}"', f'href="#{prefix}-{name}"')
    for name in set(c for cls in re.findall(r'\bclass="([^"]+)"', svg) for c in cls.split()):
        svg = re.sub(rf'(?<=class=")([^"]*\b){re.escape(name)}\b', rf"\g<1>{prefix}-{name}", svg)
        svg = re.sub(rf"\.{re.escape(name)}\b(?=[^{{}}]*\{{)", f".{prefix}-{name}", svg)
    return svg


def load_templates() -> list[dict]:
    """The templates a project can start from (not the retired ones), with their marks."""
    out = []
    for d in sorted((REPO / "templates").iterdir()):
        compose_f, icon_f = d / "compose.yaml", d / "icon.svg"
        if not compose_f.exists() or not icon_f.exists():
            continue
        compose = compose_f.read_text()
        if re.search(r"^  retired:", compose, re.M):
            continue
        icon = scope_svg(icon_f.read_text().strip(), d.name)
        full = bool(re.search(r"icon:\s*\{[^}]*full:\s*true", compose))
        color = (re.search(r'icon:\s*\{[^}]*color:\s*"(#[0-9a-fA-F]{3,8})"', compose) or [None, ""])[1]
        if not full:
            icon = re.sub(r"<svg ", '<svg fill="currentColor" aria-hidden="true" ', icon, count=1)
        out.append({"key": d.name, "name": meta(compose, "name") or d.name, "category": meta(compose, "category"),
                    "description": meta(compose, "description"), "icon": icon, "full": full, "color": color})
    return out


TEMPLATES = load_templates()

# --- the page frame ----------------------------------------------------------------------------

CSS = (SRC / "site.css").read_text()
NAV = f"""<nav id="nav"><div class="wrap">
  <a class="brand" href="/" aria-label="Servera home">{MARK}Servera</a>
  <div class="navlinks"><a href="/#platform">Platform</a><a href="/templates/">Templates</a><a href="{DOCS}">Docs</a></div>
  <div class="navright">
    <a class="star" href="{GITHUB_URL}" aria-label="Servera on GitHub">{GITHUB}<span>GitHub</span></a>
    <a class="btn btn-primary" href="/#start">Get started</a>
  </div>
</div></nav>"""
FOOTER = f"""<footer><div class="wrap">
  <span class="brand foot">{MARK}Servera</span><span>Open source under Apache 2.0</span>
  <div class="fl"><a href="{DOCS}">Docs</a><a href="{GITHUB_URL}">GitHub</a><a href="{GITHUB_URL}/discussions">Discussions</a><a href="/support">Support</a><a href="/privacy">Privacy</a></div>
</div></footer>"""

ORG = {"@type": "Organization", "@id": f"{SITE}/#org", "name": "Servera", "url": SITE,
       "logo": f"{SITE}/icon-512.png", "sameAs": ["https://github.com/servera-build", GITHUB_URL]}


def write(path: str, text: str) -> None:
    out = PUBLIC / path
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(text)


def frame(path: str, title: str, description: str, body: str, *, script: bool = False, ld: list | None = None,
          markdown: str | None = None, og: str = "/og.png") -> str:
    """A whole page: its head (title, description, canonical address, social preview, structured
    data), the navigation, the body and the footer."""
    url = f"{SITE}/{path}" if path else f"{SITE}/"
    graph = json.dumps({"@context": "https://schema.org", "@graph": [ORG, *(ld or [])]}, separators=(",", ":"))
    alt = f'\n<link rel="alternate" type="text/markdown" href="{markdown}">' if markdown else ""
    js = '\n<script src="/site.js" defer></script>' if script else ""
    return f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)}</title>
<meta name="description" content="{html.escape(description)}">
<link rel="canonical" href="{url}">{alt}
<meta name="theme-color" content="#000000">
<meta property="og:type" content="website">
<meta property="og:site_name" content="Servera">
<meta property="og:title" content="{html.escape(title)}">
<meta property="og:description" content="{html.escape(description)}">
<meta property="og:url" content="{url}">
<meta property="og:image" content="{SITE}{og}">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<style>{CSS}</style>
<script type="application/ld+json">{graph}</script>{js}
<script defer src="https://stats.servera.build/script.js" data-website-id="b889ff53-2dc8-44b9-80c3-c29e756568b6" data-domains="servera.build" data-do-not-track="true"></script>
</head>
<body>
{NAV}
{body.strip()}
{FOOTER}
</body>
</html>
"""


def doc(path: str, title: str, description: str, body: str, updated: str | None = None) -> None:
    """A reading page (privacy, support): a title, an optional date and the text."""
    stamp = f'<p class="updated">Updated {updated}</p>' if updated else ""
    page = f'<main class="doc"><h1>{html.escape(title)}</h1>{stamp}\n{body.strip()}\n</main>'
    write(f"{path}/index.html", frame(path, f"{title} · Servera", description, page))


PUBLIC.mkdir(exist_ok=True)

doc("privacy", "Privacy Policy", "What the Servera app, its push relay and this website do with your data.", """
<p class="lead">Servera is software you run on your own servers. The Servera app talks to the
installation you connect it to, and to nobody else unless you turn on notifications. The app
collects no analytics, we do not track you, we show no ads, and we sell nothing.</p>

<p>"We" are the maintainers of the open-source Servera project
(<a href="https://github.com/servera-build">github.com/servera-build</a>). This policy covers the
Servera app for iPhone and iPad, the push relay at <code>relay.servera.build</code>, and this website.</p>

<h2>The app</h2>
<ul>
<li><strong>What it connects to.</strong> The app connects only to the Servera installation you pair
it with, at the address you choose. Your projects, services, logs, metrics and members come from
that installation and travel only between it and your device. We never receive them.</li>
<li><strong>What it keeps on your device.</strong> Each installation's name and address, and the
token that signs the device in, kept in the iOS Keychain and shared with the app's own widgets so
they can show your installation's status. Removing an installation in the app deletes them, and
the installation can revoke the device at any time.</li>
<li><strong>Camera.</strong> Used only to scan the pairing code your dashboard shows. Nothing it
sees is stored or sent anywhere.</li>
<li><strong>Face ID.</strong> Used to confirm a redeploy, a rollback or a stop. iOS checks your face
and tells the app only whether it matched.</li>
<li><strong>The demo.</strong> "Try the Demo" runs entirely on your device, from sample data that
ships with the app. It makes no network requests.</li>
<li><strong>No analytics or tracking.</strong> The app contains no analytics, advertising or tracking
code. If you choose in iOS Settings to share analytics with app developers, Apple may pass us
anonymous crash reports.</li>
</ul>

<h2>Notifications and Live Activities</h2>
<p>Notifications are off until you turn them on. When you do:</p>
<ul>
<li>The app gets a push token from Apple and registers it with the project's push relay at
<code>relay.servera.build</code>. The relay stores that token, whether it belongs to a development
or an App Store build, and a fingerprint (a SHA-256 hash) of a random key it gives the app. That is
all it keeps about you.</li>
<li>Each notification is sealed on your installation with a key that only your device holds. The
relay cannot read it; it hands it to Apple's push service, which delivers it.</li>
<li>Live Activities, which follow a deploy on your Lock Screen, are drawn by iOS without the app,
so they cannot be sealed. For these, the relay passes on only the deploy's stage (for example
"Deploying" or "Failed") and when it started. The service's name is put on the activity by the app,
on your device.</li>
<li>The relay does not keep the notifications it passes on. Turning notifications off or removing
the installation from the app deletes the relay's record, and a record unused for 90 days is
deleted on its own.</li>
<li>Apple's push service delivers the notifications, under
<a href="https://www.apple.com/legal/privacy/">Apple's privacy policy</a>.</li>
</ul>

<h2>This website and the relay's server</h2>
<p>This website and the documentation set no cookies. We count visits with
<a href="https://umami.is">Umami</a>, which we run on our own server at
<code>stats.servera.build</code>: it records the page, the site that linked to it, the country, and
the kind of browser and device, without cookies and without storing IP addresses or anything else
that identifies you. Browsers that send Do Not Track are not counted. We look at these counts only
in total, to see what people read, and share them with no one.</p>
<p>Like any web server, the server that runs this website and the relay records each request (the
time, the IP address, the page, the result and the browser's user agent) to keep the service running
and to stop abuse. These records are kept for at most 30 days and are not shared.</p>

<h2>Servera on your own servers</h2>
<p>The data on a Servera installation belongs to whoever runs it; Servera does not send it to us.
When it checks for updates, an installation asks GitHub and the container registry for the latest
release, not us.</p>

<h2>Children</h2>
<p>Servera is a tool for running software on servers and is not directed at children.</p>

<h2>Your choices</h2>
<p>Because we hold almost nothing about you, there is little to ask for: turning notifications off
or removing an installation from the app deletes what the relay holds. For anything else, ask us
below.</p>

<h2>Changes</h2>
<p>If this policy changes, the new version will be posted here with a new date.</p>

<h2>Contact</h2>
<p>Ask in <a href="https://github.com/servera-build/servera/discussions">GitHub Discussions</a>, or
report a security problem privately through
<a href="https://github.com/servera-build/servera/security/advisories/new">a security advisory</a>.</p>
""", updated="20 December 2026")

doc("support", "Support", "Help with Servera and the Servera app.", """
<p class="lead">Servera is open source and supported in the open. Most answers are in the
documentation; for everything else, the people who build it are on GitHub.</p>

<h2>Get started</h2>
<ul>
<li><a href="https://docs.servera.build">Documentation</a>: installing Servera on your server,
deploying apps and databases, domains, backups and more.</li>
<li><a href="https://docs.servera.build/guides/phones">Connect the app</a>: on your dashboard, open
Account and choose Connect an App under Apps, then scan the code with the app.</li>
<li>No server yet? Open the app and choose "Try the Demo" to look around.</li>
</ul>

<h2>Ask a question or report a problem</h2>
<ul>
<li><a href="https://github.com/servera-build/servera/discussions">GitHub Discussions</a>: questions,
ideas and help from the community and the maintainers.</li>
<li><a href="https://github.com/servera-build/servera/issues">Issues</a>: something does not work as
it should. Say what you did, what you expected and what happened, with your Servera version
(Settings → Updates) and your iOS version.</li>
<li><a href="https://github.com/servera-build/ios/issues">App issues</a>: problems with the iPhone and
iPad app itself.</li>
<li>Security problems: please report them privately through
<a href="https://github.com/servera-build/servera/security/advisories/new">a security advisory</a>,
not in a public issue.</li>
</ul>

<h2>Privacy</h2>
<p>How the app and the push relay handle your data: <a href="/privacy">Privacy Policy</a>.</p>
""")


doc("404", "Not found", "This page does not exist.", """
<p class="lead">There is nothing here. Try the <a href="https://docs.servera.build">documentation</a>
or <a href="https://github.com/servera-build/servera">the project on GitHub</a>.</p>
""")
(PUBLIC / "404" / "index.html").replace(PUBLIC / "404.html")
(PUBLIC / "404").rmdir()

# --- the home page -----------------------------------------------------------------------------


def tile(t: dict) -> str:
    style = f' style="--brand:{t["color"]}"' if t["color"] else ""
    cls = "tpl full" if t["full"] else "tpl"
    return (f'<li class="{cls}"{style} data-name="{html.escape(t["name"].lower())} {html.escape(t["category"].lower())}">'
            f'<a href="/templates/{t["key"]}/" title="{html.escape(t["description"])}"><span class="tpl-icon">{t["icon"]}</span>'
            f'<span class="tpl-name">{html.escape(t["name"])}</span></a></li>')


home = (SRC / "home.html").read_text()
for key, value in {"MARK": MARK, "GITHUB": GITHUB, "PG": PG, "REDIS": REDIS, "VERSION": VERSION,
                   "COUNT": str(len(TEMPLATES)), "GRID": "\n".join(tile(t) for t in TEMPLATES)}.items():
    home = home.replace("{{" + key + "}}", value)
assert "{{" not in home, re.findall(r"\{\{\w+\}\}", home)
# The page's own nav and footer are the shared ones.
home = re.sub(r"<nav id=\"nav\">.*?</nav>\n", "", home, count=1, flags=re.S)
home = re.sub(r"<footer>.*?</footer>\n?", "", home, count=1, flags=re.S)

APP = {"@type": "SoftwareApplication", "@id": f"{SITE}/#app", "name": "Servera", "url": SITE,
       "description": DESCRIPTION, "applicationCategory": "DeveloperApplication", "operatingSystem": "Linux",
       "softwareVersion": VERSION.lstrip("v"), "license": "https://www.apache.org/licenses/LICENSE-2.0",
       "offers": {"@type": "Offer", "price": "0", "priceCurrency": "USD"}, "publisher": {"@id": f"{SITE}/#org"}}
CODE = {"@type": "SoftwareSourceCode", "name": "Servera", "codeRepository": GITHUB_URL,
        "license": "https://www.apache.org/licenses/LICENSE-2.0", "programmingLanguage": ["Go", "TypeScript", "Swift"],
        "targetProduct": {"@id": f"{SITE}/#app"}}
WEBSITE = {"@type": "WebSite", "@id": f"{SITE}/#website", "url": SITE, "name": "Servera", "publisher": {"@id": f"{SITE}/#org"}}
write("index.html", frame("", "Servera · Deploy anything, own every server", DESCRIPTION, home, script=True,
                          ld=[WEBSITE, APP, CODE], markdown="/index.md"))
write("site.js", (SRC / "site.js").read_text())

# The same page in Markdown, for AI assistants and agents that ask for it (llmstxt.org): what the
# page says, in words, with the links.
categories: dict[str, list[str]] = {}
for t in TEMPLATES:
    categories.setdefault(t["category"] or "Other", []).append(t["name"])
write("index.md", f"""# Servera

{DESCRIPTION}

- License: Apache 2.0. Source: {GITHUB_URL}
- Current release: {VERSION}
- Install on a server (Ubuntu 24.04 or 26.04, 2 GB of RAM, ports 80 and 443): `curl -fsSL https://get.servera.build | sudo bash`
- Documentation: {DOCS}

## What it does

- **Deploys:** push to a branch and it builds with Railpack or your Dockerfile; the new version takes traffic once it answers, and a database deploy that does not start rolls back.
- **Previews:** every pull request gets its own environment with empty databases and a link on the pull request; closing it removes everything.
- **Databases:** Postgres, MySQL, MariaDB, Redis (Valkey) and MongoDB. Postgres can keep a standby on another server; backups go off-site, point-in-time recovery reaches back 7 days by default (up to 30), and a restore drill checks the backups every week.
- **Domains:** automatic TLS certificates; Cloudflare can set up the DNS records.
- **AI agents:** a CLI and an MCP server, so Claude Code, Cursor and Codex can deploy and run projects ({DOCS}/guides/agents).
- **Mac app:** a native app with everything the dashboard does; a folder dropped on it deploys ({DOCS}/guides/drop-a-folder). Download: https://github.com/servera-build/ios/releases/latest/download/Servera.dmg
- **Moving from Railway:** imports a project's services, variables and domains and copies its databases' data, while Railway keeps serving until traffic is switched ({DOCS}/guides/import-from-railway).

## Templates ({len(TEMPLATES)})

""" + "\n".join(f"- {c}: {', '.join(sorted(names))}" for c, names in sorted(categories.items())) + "\n")

# --- the template pages ------------------------------------------------------------------------
# One page per template, made only of what Servera itself knows about it: what it is (written for
# the template), the services it creates and which become managed databases, the secrets generated
# for it, where its domain goes, how the first sign-in is protected (SIGN_IN_GUIDE), and that it is
# deployed and checked every night. Nothing is copied from the app's own site.

SIGN_IN_GUIDE = "docs/guides/template-sign-in.md"

MANAGED = {"postgres": "Postgres", "mysql": "MySQL", "mariadb": "MariaDB", "mongo": "MongoDB",
           "redis": "Redis", "valkey/valkey": "Redis (Valkey)"}
SECRET = re.compile(r"\$\{([A-Z0-9_]+)\}")


def services_of(compose: str) -> list[dict]:
    """The services in a template's Compose file, read from its plain two-space layout."""
    block = compose.split("\nservices:\n", 1)[1]
    block = re.split(r"\n(?=[a-z])", block, maxsplit=1)[0]
    out = []
    for m in re.finditer(r"^  ([a-z0-9][a-z0-9_-]*):\n(.*?)(?=^  [a-z0-9][a-z0-9_-]*:\n|\Z)", block, re.S | re.M):
        key, body = m.group(1), m.group(2)
        image = (re.search(r"^    image: (\S+)", body, re.M) or [None, ""])[1]
        name = (re.search(r"x-servera: \{[^}]*name: ([^,}]+)", body) or [None, key])[1].strip()
        base = image.split(":")[0].split("@")[0]
        kind = "database" if base in MANAGED else "bucket" if re.search(r"(minio|silo|rustfs|garage)", base) else "app"
        out.append({"key": key, "name": name, "image": image, "kind": kind,
                    "public": bool(re.search(r"^    ports:", body, re.M)),
                    "volumes": len(re.findall(r"^      - [a-z0-9_-]+:/", body, re.M)) if kind == "app" else 0})
    return out


def sign_ins() -> dict[str, str]:
    """The table of SIGN_IN_GUIDE, by template name, as HTML."""
    guide = (REPO / SIGN_IN_GUIDE).read_text()
    rows = {}
    for name, text in re.findall(r"^\| ([^|]+?) \| (.+?) \|$", guide, re.M):
        if name.strip() in ("Template", "---"):
            continue
        t = html.escape(text.strip())
        t = re.sub(r"`([^`]+)`", r"<code>\1</code>", t)
        t = re.sub(r"\*\*([^*]+)\*\*", r"<strong>\1</strong>", t)
        rows[name.strip()] = t
    return rows


SIGN_IN = sign_ins()
LICENSES = {}
for t in TEMPLATES:
    compose = (REPO / "templates" / t["key"] / "compose.yaml").read_text()
    t["license"] = meta(compose, "license")
    t["website"] = meta(compose, "website")
    t["services"] = services_of(compose)
    t["secrets"] = sorted({v for v in SECRET.findall(compose)
                           if re.search(r"(PASSWORD|SECRET|TOKEN|_KEY$|_PASS$)", v)})
    t["sign_in"] = SIGN_IN.get(t["name"], "")
    t["changed"] = changed(f"templates/{t['key']}")


def slug(text: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")


def service_line(s: dict) -> str:
    if s["kind"] == "database":
        return f'<li><b>{html.escape(s["name"])}</b><span>Managed database · backups and the database browser · <code>{html.escape(s["image"])}</code></span></li>'
    if s["kind"] == "bucket":
        return f'<li><b>{html.escape(s["name"])}</b><span>Bucket: S3-compatible storage on your installation</span></li>'
    where = "On its own domain" if s["public"] else "Private: reached by the others, not from the internet"
    vols = {0: "", 1: " · a volume"}.get(s["volumes"], f" · {s['volumes']} volumes")
    return f'<li><b>{html.escape(s["name"])}</b><span>{where}{vols} · <code>{html.escape(s["image"])}</code></span></li>'


RENDER_OG = "--og" in sys.argv


def template_og(key: str) -> str:
    """The template's own preview when it has one (or is about to be rendered), else the site's."""
    path = f"/og/templates/{key}.jpg"
    return path if RENDER_OG or (PUBLIC / path.lstrip("/")).exists() else "/og.png"


def template_page(t: dict) -> None:
    key, name = t["key"], t["name"]
    url = f"templates/{key}"
    related = [r for r in TEMPLATES if r["category"] == t["category"] and r["key"] != key][:6]
    icon_style = f' style="--brand:{t["color"]}"' if t["color"] else ""
    apps = [s for s in t["services"] if s["kind"] == "app"]
    names = ", ".join(s["name"] for s in t["services"])
    secrets = "".join(f"<code>{html.escape(v)}</code>" for v in t["secrets"]) or "None"
    upstream = f'<a href="{html.escape(t["website"])}">{html.escape(t["website"].split("//")[-1].rstrip("/"))}</a>' if t["website"] else ""
    body = f"""<main class="tp wrap">
  <nav class="crumbs" aria-label="Breadcrumb"><a href="/templates/">Templates</a><span>/</span><a href="/templates/#{slug(t['category'])}">{html.escape(t['category'])}</a></nav>
  <header class="tp-head">
    <span class="tp-icon{' full' if t['full'] else ''}"{icon_style}>{t['icon']}</span>
    <div>
      <h1>{html.escape(name)}</h1>
      <p class="lede">{html.escape(t['description'])}</p>
    </div>
  </header>
  <div class="tp-grid">
    <div class="tp-main">
      <section class="panel tp-card"><h2>What it creates</h2><ul class="svc">{''.join(service_line(s) for s in t['services'])}</ul></section>
      <section class="panel tp-card"><h2>The first sign-in</h2><p>{t['sign_in']}</p></section>
      <section class="panel tp-card"><h2>Start it</h2>
        <p>On your installation, choose <b>New Project → Template → {html.escape(name)}</b>, or from a terminal:</p>
        <div class="cmd panel"><span class="p">$</span><span>servera add -t {key}</span><button class="copy" data-copy="servera add -t {key}" aria-label="Copy the command"><svg class="cp" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="12" height="12" rx="2.5"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg><svg class="ok" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg><span class="tip">Copied</span></button></div>
        <p class="note">No Servera yet? <a href="/#start">Install it on a server</a> with one command.</p>
      </section>
    </div>
    <aside class="tp-side panel">
      <dl>
        <dt>Category</dt><dd>{html.escape(t['category'])}</dd>
        <dt>License</dt><dd>{html.escape(t['license'] or '—')}</dd>
        {f'<dt>Website</dt><dd>{upstream}</dd>' if upstream else ''}
        <dt>Generated for it</dt><dd class="secrets">{secrets}</dd>
        <dt>Checked</dt><dd>Deployed and checked on a test server every night</dd>
        <dt>Template</dt><dd><a href="{GITHUB_URL}/tree/main/templates/{key}">compose.yaml on GitHub</a></dd>
      </dl>
    </aside>
  </div>
  {f'''<section class="tp-related"><h2>More in {html.escape(t["category"])}</h2><ul class="grid">{"".join(tile(r) for r in related)}</ul></section>''' if related else ''}
</main>"""
    crumbs = {"@type": "BreadcrumbList", "itemListElement": [
        {"@type": "ListItem", "position": 1, "name": "Templates", "item": f"{SITE}/templates/"},
        {"@type": "ListItem", "position": 2, "name": t["category"], "item": f"{SITE}/templates/#{slug(t['category'])}"},
        {"@type": "ListItem", "position": 3, "name": name, "item": f"{SITE}/{url}"}]}
    about = {"@type": "SoftwareApplication", "name": name, "applicationCategory": t["category"],
             **({"url": t["website"]} if t["website"] else {}), **({"license": t["license"]} if t["license"] else {})}
    page = {"@type": "WebPage", "@id": f"{SITE}/{url}", "url": f"{SITE}/{url}", "name": f"{name} on Servera",
            "dateModified": t["changed"], "about": about, "isPartOf": {"@id": f"{SITE}/#website"}}
    description = f"Self-host {name} on your own server with Servera: {names}, set up in one step. {t['description']}"
    write(f"{url}/index.html", frame(url, f"Self-host {name} · Servera", description[:300], body, script=True,
                                     ld=[WEBSITE, page, crumbs], markdown=f"/{url}/index.md", og=template_og(key)))
    plain = lambda s: re.sub(r"<[^>]+>", "", s).replace("&amp;", "&").replace("&#x27;", "'").replace("&quot;", '"')
    write(f"{url}/index.md", f"""# {name} on Servera

{t['description']}

- Category: {t['category']}
- License: {t['license'] or 'unknown'}
{f"- Website: {t['website']}" + chr(10) if t['website'] else ''}- Template: {GITHUB_URL}/tree/main/templates/{key}
- Deployed and checked on a test server every night.

## What it creates

""" + "\n".join(f"- {s['name']}: " + ("managed database" if s['kind'] == 'database' else "bucket" if s['kind'] == 'bucket'
                   else ("on its own domain" if s['public'] else "private")) + f" (`{s['image']}`)" for s in t["services"]) + f"""

Generated for it: {', '.join(t['secrets']) or 'nothing'}.

## The first sign-in

{plain(t['sign_in'])}

## Start it

On a Servera installation: New Project → Template → {name}, or `servera add -t {key}`.
""")


for t in TEMPLATES:
    template_page(t)

# The gallery: every template by category.
by_cat: dict[str, list[dict]] = {}
for t in TEMPLATES:
    by_cat.setdefault(t["category"] or "Other", []).append(t)
gallery = f"""<main class="wrap tg">
  <div class="head"><div class="label">Templates</div>
    <h1>{len(TEMPLATES)} apps, one click each. <span class="soft">Databases wired in, secrets generated.</span></h1>
    <p class="lede">Each template is an app with the databases it needs, set up on your own server in one step. Every one is deployed and checked on a test server every night.</p>
  </div>
  <label class="search"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg><input id="q" placeholder="Search templates" autocomplete="off"></label>
  <p class="tg-empty" hidden>No template by that name yet. <a href="{GITHUB_URL}/issues/new?title=Template:%20">Ask for one</a>.</p>
  {''.join(f'<section class="tg-cat" id="{slug(c)}"><h2>{html.escape(c)}</h2><ul class="grid">{"".join(tile(t) for t in ts)}</ul></section>' for c, ts in sorted(by_cat.items()))}
</main>"""
write("templates/index.html", frame("templates", f"{len(TEMPLATES)} self-hosted apps, one click each · Servera Templates",
                                    f"Self-host {len(TEMPLATES)} open-source apps on your own server with Servera, each with its databases set up and its admin protected: "
                                    + ", ".join(t["name"] for t in TEMPLATES[:12]) + " and more.", gallery, script=True, ld=[WEBSITE]))

# --- what crawlers read ------------------------------------------------------------------------

PAGES = {"": changed("www/src", "templates"), "templates/": changed("templates", SIGN_IN_GUIDE),
         **{f"templates/{t['key']}/": max(t["changed"], changed(SIGN_IN_GUIDE)) for t in TEMPLATES},
         "support": changed("www/build.py"), "privacy": changed("www/build.py")}
write("sitemap.xml", '<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n'
      + "".join(f"  <url><loc>{SITE}/{p}</loc><lastmod>{d}</lastmod></url>\n" for p, d in PAGES.items()) + "</urlset>\n")

# Search engines, AI search and AI training are all welcome: an open-source project wants to be
# known. Each group is named so the choice is on record.
BOTS = ["Googlebot", "Bingbot", "OAI-SearchBot", "ChatGPT-User", "GPTBot", "Claude-SearchBot", "Claude-User",
        "ClaudeBot", "PerplexityBot", "Perplexity-User", "Google-Extended", "Applebot", "Applebot-Extended", "CCBot"]
write("robots.txt", "".join(f"User-agent: {b}\n" for b in BOTS) + "Allow: /\n\nUser-agent: *\nAllow: /\n\n"
      f"Sitemap: {SITE}/sitemap.xml\n")

write("llms.txt", f"""# Servera

> {DESCRIPTION}

Servera is installed on your own Linux servers with one command and is free and open source
(Apache 2.0). It runs apps from a Git repository, a folder or a Docker image, managed databases,
domains with TLS, previews for pull requests and {len(TEMPLATES)} one-click templates, across one or
several servers.

## Start here

- [What Servera is, in Markdown]({SITE}/index.md)
- [Installation]({DOCS}/guides/installation): one command on Ubuntu 24.04 or 26.04
- [AI agents]({DOCS}/guides/agents): the CLI and the MCP server
- [Starting a project]({DOCS}/guides/new-project): repositories, databases, images and templates
- [Moving from Railway]({DOCS}/guides/import-from-railway)

## Reference

- [Source code]({GITHUB_URL})
- [Documentation]({DOCS})
- [Changelog]({GITHUB_URL}/blob/main/CHANGELOG.md)
""")

# --- media and icons ---------------------------------------------------------------------------

(PUBLIC / "media").mkdir(exist_ok=True)
# Each recording's poster is the frame that makes its point before it plays: the folder over the
# dock, and the template's service live on the canvas.
for name, at in (("mac-folder-drop", "4.2"), ("deploy-template", "18.5")):
    shutil.copyfile(REPO / f"docs/images/{name}.mp4", PUBLIC / f"media/{name}.mp4")
    poster = PUBLIC / f"media/{name}.jpg"
    if shutil.which("ffmpeg") and not poster.exists():
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-ss", at, "-i", str(PUBLIC / f"media/{name}.mp4"),
                        "-frames:v", "1", "-q:v", "3", str(poster)], check=True)
for name in ("favicon.svg", "apple-touch-icon.png", "icon-512.png"):
    shutil.copyfile(REPO / "web/public" / name, PUBLIC / name)

# --- the social preview ------------------------------------------------------------------------

if "--og" in sys.argv:
    chrome = os.environ.get("CHROME", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
    og = f"""<!doctype html><html><head><style>{CSS}
body{{width:1200px;height:630px;overflow:hidden;display:flex;flex-direction:column;justify-content:center;padding:0 96px;
background:radial-gradient(60% 70% at 30% 20%,rgb(255 255 255/.09),transparent 70%),#000}}
.ogmark{{width:64px;height:64px;color:var(--fg)}}.ogmark svg{{width:64px;height:64px}}
h1{{font-size:88px;line-height:1.02;font-weight:600;letter-spacing:-.042em;margin:40px 0 0}}
p{{margin-top:26px;font-size:28px;color:var(--muted);max-width:40ch;line-height:1.35}}
.u{{position:absolute;top:84px;right:96px;font:500 22px var(--mono);color:var(--subtle)}}</style></head>
<body><div class="ogmark">{MARK}</div><h1>Deploy anything.<br>Own every server.</h1>
<p>The open-source platform for apps, databases and domains on your own servers.</p><div class="u">servera.build</div></body></html>"""
    with tempfile.TemporaryDirectory() as work:
        page = pathlib.Path(work) / "og.html"
        page.write_text(og)
        subprocess.run([chrome, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
                        "--window-size=1200,630", f"--screenshot={PUBLIC / 'og.png'}", f"file://{page}"],
                       check=True, capture_output=True)
    print("rendered", PUBLIC / "og.png")

    # One per template: its mark, its name and what it is, as the home's preview draws them.
    (PUBLIC / "og/templates").mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as work:
        for t in TEMPLATES:
            mark_style = f"color:{t['color']}" if t["color"] else "color:var(--fg)"
            card = f"""<!doctype html><html><head><style>{CSS}
body{{width:1200px;height:630px;overflow:hidden;display:flex;flex-direction:column;justify-content:center;padding:0 96px;
background:radial-gradient(60% 70% at 30% 20%,rgb(255 255 255/.09),transparent 70%),#000}}
.tile{{width:112px;height:112px;border-radius:28px;display:grid;place-items:center;background:var(--surface);border:1px solid var(--border);box-shadow:inset 0 1px 0 var(--hi)}}
.tile svg{{width:60px;height:60px}}
h1{{font-size:76px;line-height:1.02;font-weight:600;letter-spacing:-.04em;margin:44px 0 0}}
p{{margin-top:22px;font-size:27px;color:var(--muted);max-width:44ch;line-height:1.35}}
.u{{position:absolute;top:84px;right:96px;display:flex;align-items:center;gap:12px;font:500 22px var(--mono);color:var(--subtle)}}
.u svg{{width:30px;height:30px;color:var(--fg)}}</style></head>
<body><div class="tile" style="{mark_style}">{t['icon']}</div><h1>Self-host {html.escape(t['name'])}</h1>
<p>{html.escape(t['description'])}</p><div class="u">{MARK}servera.build</div></body></html>"""
            page = pathlib.Path(work) / f"{t['key']}.html"
            page.write_text(card)
            png = pathlib.Path(work) / f"{t['key']}.png"
            subprocess.run([chrome, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
                            "--window-size=1200,630", f"--screenshot={png}", f"file://{page}"], check=True, capture_output=True)
            subprocess.run(["sips", "-s", "format", "jpeg", "-s", "formatOptions", "82", str(png), "--out",
                            str(PUBLIC / "og/templates" / f"{t['key']}.jpg")], check=True, capture_output=True)
    print("rendered", len(TEMPLATES), "template previews")

print("built", PUBLIC, f"({len(TEMPLATES)} templates, {VERSION})")
