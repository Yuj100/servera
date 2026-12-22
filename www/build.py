#!/usr/bin/env python3
"""Builds servera.build into www/public: the home page from src/home.html, src/home.css and
src/home.js; what every page shares from src/site.css and src/site.js; the privacy and support pages
below; and what search engines and AI assistants read (sitemap.xml, robots.txt, llms.txt, a Markdown
copy of the home page, structured data). The mark comes from web/src/app/mark.ts and the template
gallery from templates/. Run it after changing any of them, and commit what it writes:

    python3 www/build.py

`--og` also renders the home page's social preview (public/og.png), which is its first screen, with
headless Chrome (set CHROME if it is not in /Applications); `--og-templates` renders one for each
template.
"""
from __future__ import annotations

import hashlib
import html
import json
import math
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
TITLE = "Servera · Your apps, on your servers, with a way back"
DESCRIPTION = ("An open-source alternative to Railway: your apps and databases on your own servers, with a way back "
               "from a bad deploy, a deleted database, a careless agent or a lost server.")
INSTALL = "curl -fsSL https://get.servera.build | sudo bash"
MAC = "https://github.com/servera-build/ios/releases/latest/download/Servera.dmg"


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
PG = (LOGOS / "postgresql.svg").read_text().strip().replace("<svg ", '<svg aria-hidden="true" ', 1)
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
NAV = f"""<nav id="nav" aria-label="Servera"><div class="wrap">
  <a class="brand" href="/" aria-label="Servera home">{MARK}Servera</a>
  <a href="{DOCS}">Docs</a><a href="{GITHUB_URL}">GitHub</a>
  <a class="btn btn-primary" href="/#start">Install</a>
</div></nav>"""
FOOTER = f"""<footer><div class="wrap">
  <span>Free and open source, under Apache 2.0.</span>
  <div class="fl"><a href="/templates/">Templates</a><a href="{DOCS}">Docs</a><a href="{GITHUB_URL}">GitHub</a><a href="/support">Support</a><a href="/privacy">Privacy</a></div>
</div></footer>"""

ORG = {"@type": "Organization", "@id": f"{SITE}/#org", "name": "Servera", "url": SITE,
       "logo": f"{SITE}/icon-512.png", "sameAs": ["https://github.com/servera-build", GITHUB_URL]}


def write(path: str, text: str) -> None:
    out = PUBLIC / path
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(text)


def frame(path: str, title: str, description: str, body: str, *, script: bool = False, ld: list | None = None,
          markdown: str | None = None, og: str = "/og.png", css: str = "", js: str = "") -> str:
    """A whole page: its head (title, description, canonical address, social preview, structured
    data), the navigation, the body and the footer."""
    url = f"{SITE}/{path}" if path else f"{SITE}/"
    graph = json.dumps({"@context": "https://schema.org", "@graph": [ORG, *(ld or [])]}, separators=(",", ":"))
    alt = f'\n<link rel="alternate" type="text/markdown" href="{markdown}">' if markdown else ""
    # The script's address changes with it, so that a page never runs with the script of another day.
    scripts = "".join(f'\n<script src="/{name}?{hashlib.sha256((SRC / name).read_bytes()).hexdigest()[:8]}" defer></script>'
                      for name in ["site.js"] * script + [js] * bool(js))
    return f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)}</title>
<meta name="description" content="{html.escape(description)}">
<link rel="canonical" href="{url}">{alt}
<meta name="theme-color" content="#ffffff" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#000000" media="(prefers-color-scheme: dark)">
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
<style>{CSS}{css}</style>
<script type="application/ld+json">{graph}</script>{scripts}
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


write("404/index.html", frame("404", "Not found · Servera", "This page does not exist.", """
<main class="nowhere"><h1>Nothing here but <a href="/">a way back.</a></h1></main>
"""))
(PUBLIC / "404" / "index.html").replace(PUBLIC / "404.html")
(PUBLIC / "404").rmdir()

# --- the home page -----------------------------------------------------------------------------


def tile(t: dict) -> str:
    style = f' style="--brand:{t["color"]}"' if t["color"] else ""
    cls = "tpl full" if t["full"] else "tpl"
    return (f'<li class="{cls}"{style} data-name="{html.escape(t["name"].lower())} {html.escape(t["category"].lower())}">'
            f'<a href="/templates/{t["key"]}/" title="{html.escape(t["description"])}"><span class="tpl-icon">{t["icon"]}</span>'
            f'<span class="tpl-name">{html.escape(t["name"])}</span></a></li>')


# The two maps of the page stand still in the HTML, one picture for each shape of the window, so
# that they are whole before and without the script. home.js moves the same cables: where they rest
# is worked out in both the same way (lie, even, slopes and thread there), from the numbers in
# home.css.

HOME_CSS = (SRC / "home.css").read_text()
PLUG = 34
PLUG_PATH = ("M-17 4a4 4 0 0 1 4-4h26a4 4 0 0 1 4 4v9c0 6.5-4.5 11.5-10 13.200V28H-7v-1.800C-12.500 24.500-17 19.500-17 13Z"
             "M-5.900 29.600H5.900l-.4 2.600h-11ZM-5.100 33.800H5.100l-.5 2.600h-9.200Z")
PINS = "M-9.750-11.400a1.600 1.600 0 0 1 1.600-1.600h1.300a1.600 1.600 0 0 1 1.600 1.600V3h-4.500ZM5.250-11.400a1.600 1.600 0 0 1 1.600-1.600h1.300a1.600 1.600 0 0 1 1.600 1.600V3h-4.500Z"
# How the last scene's plug lies on the pill, from where its cable comes out: the plug, its neck and
# the points of the cable, as they came to rest when it was let go.
LOOSE = [(127.1, -20), (93.1, -20), (72.2, -10), (49, -10), (25.9, -10), (3, -13.3), (-14.7, -28.2), (-27.1, -47.7),
         (-43, -64.7), (-66.2, -65.7), (-83.4, -49.8), (-83.7, -26.4), (-67, -10), (-43.9, -10), (-20.8, -10), (0, 0)]


def shapes() -> dict[str, tuple[dict, dict]]:
    """The numbers of both scenes in every shape of the window, read from home.css."""
    def numbers(selector: str) -> list[dict]:
        return [{k: float(v) for k, v in re.findall(r"--(\w+):(-?[\d.]+);", block + ";")}
                for block in re.findall(rf"(?m)^\s*{re.escape(selector)}\{{(.*?)\}}", HOME_CSS, re.S)]
    wide, tall, phone, long, flat = numbers(".stage")
    last, last_phone, last_short, last_flat = numbers("#yard")
    tall = wide | tall
    phone = tall | phone
    return {"wide": (wide, wide | last), "tall": (tall, tall | last),
            "phone": (phone, phone | last | last_phone), "long": (phone | long, phone | last | last_phone),
            "short": (phone, phone | last | last_phone | last_short),
            "flat": (wide | flat, wide | flat | last | last_flat)}


def lie(h: tuple, r: tuple, side: int, size: float, flip: int, under: float) -> list[tuple]:
    y = h[1] + PLUG * size
    low = max(y, under)
    d = r[1] - low
    a = min(50, d * .36) * flip
    line = [(h[0], y)] if low > y else []
    for i in range(97):
        t = i / 96
        o, q = h[0] + side * 60, math.pi * t
        if side and t < .5:
            line.append((h[0] + side * 30 * (1 - math.cos(2 * q)), y + d * 1.2 * t))
        elif side:
            line.append((o + (r[0] - o) * (1 - math.sin(q)), y + d * (.6 - .4 * math.cos(q))))
        else:
            line.append((h[0] + (r[0] - h[0]) * t - a * math.sin(2 * math.pi * t) * math.sin(math.pi * t) * (.85 + .3 * t), low + d * t))
    return line


def even(line: list[tuple], n: int) -> list[tuple]:
    at = [0.0]
    for a, b in zip(line, line[1:]):
        at.append(at[-1] + math.dist(a, b))
    out, i = [], 0
    for k in range(n):
        want = at[-1] * k / (n - 1)
        while i < len(line) - 2 and at[i + 1] < want:
            i += 1
        q = (want - at[i]) / ((at[i + 1] - at[i]) or 1)
        out.append(tuple(a + (b - a) * q for a, b in zip(line[i], line[i + 1])))
    return out


def slopes(q: list[float], first: float) -> list[float]:
    n, c, v = len(q) - 1, [0.0], [first]
    for i in range(1, n + 1):
        m = (4 if i < n else 2) - c[-1]
        c.append(1 / m)
        v.append((3 * (q[min(i + 1, n)] - q[i - 1]) - v[-1]) / m)
    for i in range(n - 1, 0, -1):
        v[i] -= c[i] * v[i + 1]
    return v


def thread(p: list[tuple]) -> str:
    h, t, s = p[:3]
    k = math.dist(s, t) / (math.dist(t, h) or 1)
    x, y = [q[0] for q in p[1:]], [q[1] for q in p[1:]]
    vx, vy = slopes(x, (t[0] - h[0]) * k), slopes(y, (t[1] - h[1]) * k)
    d = f"M{h[0] + (t[0] - h[0]) * .7:.1f} {h[1] + (t[1] - h[1]) * .7:.1f}L{t[0]:.1f} {t[1]:.1f}"
    for i in range(1, len(x)):
        d += (f"C{x[i - 1] + vx[i - 1] / 3:.1f} {y[i - 1] + vy[i - 1] / 3:.1f} "
              f"{x[i] - vx[i] / 3:.1f} {y[i] - vy[i] / 3:.1f} {x[i]:.1f} {y[i]:.1f}")
    return d


def still(name: str, g: dict) -> str:
    """The first scene at rest: the lines between the services, the three cables and their plugs."""
    card = lambda k: (g[k + "x"] + g["pad"], g[k + "y"] + g["top"], g[k + "w"] - 2 * g["pad"], g["card"])
    s, t = card("s"), card("p")
    if t[1] < s[1] + s[3] + 60 and t[0] + t[2] < s[0]:
        x, y, ex, ty = s[0] - 4, s[1] + s[3] / 2, t[0] + t[2], t[1] + t[3] / 2
        m = (x + ex) / 2
        r = min(14, x - m, (ty - y) / 2)
        uses = (f"M{x:g} {y:g}H{m + r:g}Q{m:g} {y:g} {m:g} {y + r:g}V{ty - r:g}Q{m:g} {ty:g} {m - r:g} {ty:g}H{ex + 7:g}",
                f"M{ex:g} {ty:g}L{ex + 7:g} {ty - 4.5:g}V{ty + 4.5:g}Z")
    else:
        x, y, ty = (max(s[0], t[0]) + min(s[0] + s[2], t[0] + t[2])) / 2, s[1] + s[3] + 4, t[1]
        uses = f"M{x:g} {y:g}V{ty - 7:g}", f"M{x:g} {ty:g}L{x - 4.5:g} {ty - 7:g}H{x + 4.5:g}Z"
    disk = g["py"] + g["top"] + g["card"] + g["drop"] / 2
    pair = f'<path class="l" d="M{g["px"] + g["pw"] + 5:g} {disk:g}H{g["bx"] - 5:g}"/>' if name in ("wide", "tall", "flat") else ""
    cables = plugs = ""
    upright = g["py"] > g["sy"] + g["sh"]
    for k in "psb":
        h = (g[k + "x"] + g[k + "w"] / 2, g[k + "y"] + g[k + "h"])
        side = -1 if h[0] < g["lx"] else 1 if h[0] > g["lx"] + g["lw"] else 0
        r = (h[0], g["ly"] + 6) if not side else (g["lx"] + 12 if side < 0 else g["lx"] + g["lw"] - 12, g["ly"] + g["lh"] / 2)
        under = g["py"] + g["ph"] if k == "s" and upright else 0
        cables += thread([h, *even(lie(h, r, side, g["plug"], -1 if k == "b" else 1, under), 15)])
        plugs += f'<use href="#plug" transform="translate({h[0]:g} {h[1]:g}) scale({g["plug"]:g})"/>'
    return (f'<svg class="still {name}" viewBox="0 0 {g["W"]:g} {g["H"]:g}" aria-hidden="true"><path class="l" d="{uses[0]}"/>'
            f'<path class="tip" d="{uses[1]}"/>{pair}<path class="c" d="{cables}"/>{plugs}</svg>')


def loose(names: str, g: dict) -> str:
    """The last scene before anyone has touched it: a plug that lies on the pill."""
    (hx, hy), (tx, ty) = LOOSE[:2]
    turn = math.degrees(math.atan2(ty - hy, tx - hx)) - 90
    x, y = (g["sx"] + g["sw"] / 2), g["ly"] + 6
    return (f'<svg class="still {names}" viewBox="0 0 {g["W"]:g} {g["H"]:g}" aria-hidden="true"><g transform="translate({x:g} {y:g}) scale({g["plug"]:g})">'
            f'<path class="c" d="{thread(LOOSE)}"/><g transform="translate({hx:g} {hy:g}) rotate({turn:g})"><use href="#pins"/><use href="#plug"/></g></g></svg>')


SHAPES = shapes()
STILL = (f'<svg width="0" height="0" class="still" aria-hidden="true"><defs><path id="plug" d="{PLUG_PATH}"/><path id="pins" d="{PINS}"/></defs></svg>'
         + "".join(still(name, g) for name, (g, _) in SHAPES.items() if name != "short"))
LAST = "".join(loose(names, SHAPES[names.split()[0]][1]) for names in ("wide", "tall", "phone long", "short", "flat"))
curl, _, shell = INSTALL.partition(" | ")
LINE = (f'<div class="line"><code><span>{curl}</span> <span>| {shell}</span></code>'
        f'<button type="button" data-copy="{INSTALL}" aria-label="Copy the install line"><span><i>Copy</i><i>Copied</i></span></button></div>')

home = re.sub(r"\s*<!--.*?-->", "", (SRC / "home.html").read_text(), flags=re.S)
# The ways to break the map: what the pill says, and the answers in words.
WAYS = {key: rest for key, *rest in (re.split(r"\s*\|\s*", row.strip()) for row in
                                     re.search(r"\{\{WAYS\n(.*?)\n\s*\}\}", home, re.S)[1].splitlines())}
home = re.sub(r"\{\{WAYS.*?\}\}", lambda _: '<div class="ways" role="group" aria-label="Ways to break it">' + "".join(
    f'<button type="button" data-way="{key}"><span>{name}</span><span>{short}</span></button>' for key, (name, short, _) in WAYS.items()) + "</div>", home, count=1, flags=re.S)
home = re.sub(r"\{\{WITH (\w+)\}\}(.*?)\{\{/WITH\}\}", lambda m: m[2] if m[1] in WAYS else "", home, flags=re.S)
home = home.replace("{{ANSWERS}}", "\n    ".join(f"<div><dt>{name}.</dt><dd>{answer}</dd></div>" for name, _, answer in WAYS.values()))
for key, value in {"MARK": MARK, "GITHUB": GITHUB, "PG": scope_svg(PG, "a"), "PG2": scope_svg(PG, "b"), "DOCS": DOCS, "MAC": MAC,
                   "COUNT": str(len(TEMPLATES)), "STILL": STILL, "LAST": LAST, "LINE": LINE,
                   "LOOSE": " ".join(f"{x:g},{y:g}" for x, y in LOOSE)}.items():
    home = home.replace("{{" + key + "}}", value)
assert "{{" not in home, re.findall(r"\{\{\w+\}\}", home)

APP = {"@type": "SoftwareApplication", "@id": f"{SITE}/#app", "name": "Servera", "url": SITE,
       "description": DESCRIPTION, "applicationCategory": "DeveloperApplication", "operatingSystem": "Linux",
       "softwareVersion": VERSION.lstrip("v"), "license": "https://www.apache.org/licenses/LICENSE-2.0",
       "offers": {"@type": "Offer", "price": "0", "priceCurrency": "USD"}, "publisher": {"@id": f"{SITE}/#org"}}
CODE = {"@type": "SoftwareSourceCode", "name": "Servera", "codeRepository": GITHUB_URL,
        "license": "https://www.apache.org/licenses/LICENSE-2.0", "programmingLanguage": ["Go", "TypeScript", "Swift"],
        "targetProduct": {"@id": f"{SITE}/#app"}}
WEBSITE = {"@type": "WebSite", "@id": f"{SITE}/#website", "url": SITE, "name": "Servera", "publisher": {"@id": f"{SITE}/#org"}}
write("index.html", frame("", TITLE, DESCRIPTION, home, script=True, ld=[WEBSITE, APP, CODE], markdown="/index.md",
                          css=HOME_CSS, js="home.js"))
for name in ("site.js", "home.js"):
    write(name, (SRC / name).read_text())

# The same page in Markdown, for AI assistants and agents that ask for it (llmstxt.org): its own
# sentences, with the links.


def plain(text: str) -> str:
    text = re.sub(r'<a href="([^"]+)">(.*?)</a>', lambda m: f"[{m[2]}]({SITE + m[1] if m[1].startswith('/') else m[1]})", text)
    return html.unescape(re.sub(r"<[^>]+>", "", text)).replace("\u00a0", " ")


def sections(page: str) -> str:
    title, back = re.search(r'<section class="screen time".*?<h2>(.*?)</h2>\s*<p>(.*?)</p>', page, re.S).groups()
    facts = re.findall(r"<p>(.*?)</p>", re.search(r'<section class="facts">(.*?)</section>', page, re.S)[1], re.S)
    out = "## What breaks, and what happens\n\n"
    out += "\n".join(f"- **{plain(name)}.** {plain(answer)}" for name, _, answer in WAYS.values())
    out += f"\n- **{plain(title)}** {plain(back)}\n\n"
    return out + "\n\n".join(plain(p) for p in facts) + "\n\n"


categories: dict[str, list[str]] = {}
for t in TEMPLATES:
    categories.setdefault(t["category"] or "Other", []).append(t["name"])
write("index.md", f"""# Servera

{DESCRIPTION}

- License: Apache 2.0, without a paid tier. Source: {GITHUB_URL}
- Current release: {VERSION}
- Install on a server (Ubuntu 24.04 or 26.04, 2 GB of memory, ports 80 and 443): `{INSTALL}`
- Without a server: Servera for Mac turns the Mac itself into one ({DOCS}/guides/your-own-computer). Download: {MAC}
- Documentation: {DOCS}

{sections(home)}## Templates ({len(TEMPLATES)})

""" + "\n".join(f"- {c}: {', '.join(sorted(names))}" for c, names in sorted(categories.items())) + "\n")

# --- the template pages ------------------------------------------------------------------------
# One page per template, made only of what Servera itself knows about it: what it is (written for
# the template), the services it creates and which become managed databases, the secrets generated
# for it, where its domain goes, how the first sign-in is protected (docs/guides/new-project.md),
# and that it is deployed and checked every night. Nothing is copied from the app's own site.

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
    """The guide's "Signing in" table, by template name, as HTML."""
    guide = (REPO / "docs/guides/new-project.md").read_text()
    section = guide[guide.index("### Signing in"):]
    rows = {}
    for name, text in re.findall(r"^\| ([^|]+?) \| (.+?) \|$", section, re.M):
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


RENDER_OG = "--og-templates" in sys.argv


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

PAGES = {"": changed("www/src", "templates"), "templates/": changed("templates", "docs/guides/new-project.md"),
         **{f"templates/{t['key']}/": max(t["changed"], changed("docs/guides/new-project.md")) for t in TEMPLATES},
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
(Apache 2.0). It runs apps from a Git repository, a folder, a Docker image or a Compose file,
managed databases, domains with TLS, previews of pull requests and {len(TEMPLATES)} templates, across
one or several servers.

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

# --- icons --------------------------------------------------------------------------------------

for name in ("favicon.svg", "apple-touch-icon.png", "icon-512.png"):
    shutil.copyfile(REPO / "web/public" / name, PUBLIC / name)

# --- the social previews -----------------------------------------------------------------------


def picture(page: str, out: pathlib.Path) -> None:
    """Renders a page of 1200 by 630 with headless Chrome."""
    chrome = os.environ.get("CHROME", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
    with tempfile.TemporaryDirectory() as work:
        source = pathlib.Path(work) / "page.html"
        source.write_text(page)
        subprocess.run([chrome, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
                        "--window-size=1200,630", f"--screenshot={out}", source.as_uri()], check=True, capture_output=True)


if "--og" in sys.argv:
    # The first screen itself, as it stands without its script.
    first = re.sub(r"<script.*?</script>", "", (PUBLIC / "index.html").read_text(), flags=re.S)
    picture(first.replace("</style>", "#nav,footer,main>:not(.first){display:none}.first{height:630px;padding-top:8px}</style>", 1), PUBLIC / "og.png")
    print("rendered", PUBLIC / "og.png")

if RENDER_OG:
    # One for each template: its mark, its name and what it is.
    (PUBLIC / "og/templates").mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as work:
        for t in TEMPLATES:
            png = pathlib.Path(work) / f"{t['key']}.png"
            picture(f"""<!doctype html><html><head><meta charset="utf-8"><style>{CSS}
body{{width:1200px;height:630px;overflow:hidden;display:flex;flex-direction:column;justify-content:center;padding:0 96px}}
.icon svg{{width:104px;height:104px}}
h1{{font-size:84px;line-height:1;font-weight:600;letter-spacing:-.035em;margin:44px 0 0}}
p{{margin-top:22px;font-size:28px;color:var(--muted);max-width:40ch;line-height:1.35}}
.u{{position:absolute;top:84px;right:96px;display:flex;align-items:center;gap:12px;font:600 26px var(--display);letter-spacing:-.03em}}
.u svg{{width:38px;height:38px}}</style></head>
<body><div class="icon" style="color:{t['color'] or 'var(--fg)'}">{t['icon']}</div><h1>{html.escape(t['name'])}</h1>
<p>{html.escape(t['description'])}</p><div class="u">{MARK}Servera</div></body></html>""", png)
            subprocess.run(["sips", "-s", "format", "jpeg", "-s", "formatOptions", "82", str(png), "--out",
                            str(PUBLIC / "og/templates" / f"{t['key']}.jpg")], check=True, capture_output=True)
    print("rendered", len(TEMPLATES), "template previews")

print("built", PUBLIC, f"({len(TEMPLATES)} templates, {VERSION})")
