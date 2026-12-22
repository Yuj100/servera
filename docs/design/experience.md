# Servera experience design

This document is the source of truth for how Servera looks, reads and behaves, in the dashboard, the
Mac app and the iPhone app. Every screen, control and sentence should be explainable from it. When
the code and this document disagree, one of them is wrong.

What each app does in its own way (menus, sheets, gestures) is in the apps' repository:
`docs/mac-design.md` and `docs/iphone-design.md`. Everything not named there is the same.

## What Servera is to the person using it

A place where their software lives. They come here to do one of four things:

1. **Ship**: put something new online (an app, a database, a bucket).
2. **Check**: see that everything is fine, quickly, and move on.
3. **Fix**: understand what broke and make it work again.
4. **Change**: adjust a setting, a variable, a domain, a server.

Most visits are *check*. A person who opens Servera and sees "All fine" can close it within three
seconds, sure that it is true.

It should be the simplest tool of its kind, usable by someone who has never run a server and reads
no guide, and the best equipped one. Both hold only if each thing is where one would look for it,
and nothing else is in the way.

## Principles

**Clarity.** The state of everything is readable at a glance, in words, not only colours. Numbers
come with their unit and their meaning ("18 objects", "deployed 2 hr ago").

**Deference.** The person's apps are the content; Servera's interface is the frame. The palette is
black and white, so the only colour on screen means something. Nothing is decorative.

**Depth.** Each place shows the most important thing first and the rest on request.

**Direct feedback.** Every action answers at once, where it was made. Nothing happens silently,
nothing needs a refresh.

**Forgiveness.** What can be undone is done at once and offered back; what cannot says exactly what
it destroys and what survives. Errors say what happened and what to do next.

**One place for each thing.** A setting lives in one place. The same action has the same name
everywhere.

**Truth.** A screen never says more than was measured. "All fine" is said when it was checked, a
chart is empty where nothing was recorded, and what cannot be read says so.

### Adding something

Every page, button and sentence costs everyone who does not need it. Before one is added it answers:

1. Which of the four things does it help with, and for whom?
2. Which place does it belong to? If to none, it is probably not a page.
3. What does it take away or replace?
4. Can it appear only when it is needed, by a fixed rule, never by guessing?

There is no inbox. Something that needs a person is a condition in the one list; something that
happened is a line in Activity. A third kind does not exist.

## The places

([ADR 0102](../adr/0102-three-places.md))

```
Home       Projects · Servers · Settings
Project    Services · Health · Logs · Settings
App        Overview · Deployments · Logs · Variables · Settings      (a function: Code after Overview)
Database   Overview · Data · Backups · Logs · Settings
Bucket     Overview · Files · Settings
Volume     Usage · Settings
```

Two bars, one at home and one in a project, with the same ends:

```
Home       logo | workspace                                     Search  ● All fine  account
           Projects  Servers  Settings
Project    logo | project ▾ / environment ▾            Activity  Search  Add  ● All fine
```

- **The left end says where you are.** The logo leads to all projects. The workspace's name is a
  menu once there is a second workspace or another person; the environment shows once there is a
  second one.
- **The state control ends the bar on every page**, so that it is always in the same corner. At home
  the account stands after it; in a project the account is at the foot of the rail.
- **Search** (⌘K) finds every project, service, page and setting, folded or not, and does what can
  be done to them. It is called Search everywhere, never Find or Command Palette.
- **Tabs move between places and never hold actions.** At home they are underlined words under the
  bar; in a project they are the rail: an icon with its word under it.

### The state control

A dot and a few words: **All fine**, **2 need you**, **Cannot check** ([ADR
0101](../adr/0101-one-state-one-list.md)). It replaces every other sign of attention: there is no
bell, no triangle, no dot on a tab, no banner and no checklist.

It opens the one list. A row has a dot, one sentence ("api is down"), a quiet line (why, which
project, since when) and one button that leads to where it is fixed. Rows stand under **Broken
now**, **Waiting for you** and **Worth doing**; only the first two are counted. **Not Now** puts a
suggestion aside for 30 days. Without rows it shows the facts that make "All fine" true, each with a
check: "All 14 services online", "All 6 addresses answer", "Newest backup 2 hr ago; last test
restore passed on Sunday". A fact that is too old loses its check and says when it was last seen.

The list is the same on every page: it is about everything the person keeps, and each row names its
project. In a project its own rows come first.

A dot is green, red (something is broken now), amber (something waits) or grey (nobody can say).

### Projects

Each project is a card that shows its **map**: the canvas seen from afar, on the canvas's dots, with
the services where they stand there and the lines between them. A project is recognised by its shape
before its name is read. Under the map: the name, how it is in words with the one dot that carries
colour ("5/5 online", or what is wrong: "api is down"), and when it last changed. On the map only
trouble has a colour: a failed service is outlined in red, one that deploys in amber; a stopped one
is faint. A card too small for a name shows the service's mark alone. Hovering a service names it
and its state; clicking it opens that service in its project. A project's own logo shows beside its
name; without one there is none, since the same mark on every card says nothing.

Opening a project comes closer to its map: the map grows into the canvas, its services staying where
they are, and going back returns it to the card (`travel`, View Transitions; none with Reduced
Motion or where the browser has none). Choosing a service is the same step once more.

**New Project** stands at the right of the first row. From nine projects that row also holds a
filter field (`/`; project, description and service names), the sort (Recent Activity, Name, Date
Created) and a grid / list switch, both remembered. The list shows the same facts as rows. Starred
projects stand first, under **Favorites**. A line at the foot says how many things were deleted in
the last week and opens **Recently Deleted**.

### Add

One list starts everything, on `/new` for a new project and in a dialog (**Add**, ⇧⌘K) in an open
one. A field on top takes anything: a repository's link, an image's name, a Compose file, a sentence
for a template ("wordpress"). Under it, always in this order:

Git Repository · Database · Template · Container Image · Function · Cron Job · Bucket · Compose File
· Move from Railway · Empty Service (at home: Empty Project) · Copy a Prompt for Your Agent

A folder dropped anywhere on the window does what the field would. Each choice asks only for what it
cannot work out, creates the thing, deploys it, and opens it on its deployment. The first screen of
a new installation is this page.

### Services

The project's canvas: services as cards, arranged freely, on the dot grid. A project is one picture,
seen from near and far, and a deploy is the one thing that comes alive on it.

- **A card** shows the icon, the name, the address, the state and its **pulse**; everything else is
  in the panel. The pulse is a line of the last hour and what the service does now: requests a
  minute where it answers any ("284/min"), else its CPU ("0.04 vCPU"). It shows what is measured and
  nothing else: a service without samples has none, and a line between services does not move for
  traffic nobody counted. A healthy state is written in quiet grey beside its green dot. A
  database's volume hangs under its card as a strip with the volume's name. Healthy cards have one
  height, 120 px.
- **Distance.** From three quarters of full size a card shows all of the above. Smaller, it keeps
  the logo, the name at a size that stays readable (13 px on the screen) and the dot, with a red or
  amber edge and its word when there is something to say. Smaller still, only the logo, ringed for
  trouble or work. The steps cross-fade and have some slack, so that nothing flickers at the edge.
- **Connections**: a dashed, right-angled line joins a service to every service it uses, derived
  from its variables: a reference (`${{Postgres.DATABASE_URL}}`, directly or through a shared
  variable) or a private hostname (`postgres.servera.internal`). It leaves and enters on the sides
  that face each other, ends in an arrowhead on the service used, and re-routes as cards are
  dragged. Hovering or choosing a service lights its connections and sets their dashes flowing.
- **Choosing a service** opens its panel. The card grows a little (1.03) and moves to the middle of
  the space the panel leaves; the others shrink a little (.97) and turn grey (opacity .40, no
  colour). Closing the panel brings the canvas back to where it was, unless it was moved meanwhile.
- **Changes** that wait for a deploy turn a card blue, with "2 changes" beside its state. A bar over
  the canvas names them all: **Review**, **Deploy**.

### The panel

What is chosen on the canvas opens in a panel over its right side (radius 18, inset 12 px). Its head
has the name, the state in words, and the actions; under it one row of underlined tabs. The first
tab always answers "is it OK?".

**Overview** answers four questions in order, without repeating what the head and the other tabs
show:

1. **Is it OK?** One state word and one line of facts: how long it has been live, its replicas and
   server, restarts, disk used. While something newer is on its way, the word is what that is doing,
   and the line says what still serves ("v1.27 stays online until it is ready"). A failure turns
   this into the failure card: what happened, in words a person can act on, the lines of the log
   that show it, and the button to the very thing that mends it.
2. **How do I reach it?** Addresses (a database: **Connect**, with its connection string and
   variables), each with Copy.
3. **How much does it use?** **Usage**: requests, errors and response time where it has a domain,
   CPU and memory, each a figure with its line. One range drives them all.
4. **What changed?** The last three deployments, and **All Deployments**.

**Deployments** leads with the live one (green dot, Live, its commit, how long it has been live),
work in flight above it in amber with its running time, and the rest below as a quieter list. Every
deployment has the same menu: Redeploy, Put This One Back, Cancel, Stop. Opening one slides its
sheet over the panel, leaving the panel's edge in view: a bar only for a failure, what was deployed
once, and its steps with clock time and duration; **Build Logs** and **Deploy Logs** beside it. It
opens on the tab that matters.

**Logs** is a table: time, message, and a red bar at the left of an error. The level comes from the
line itself, never from the stream it was written to. `/` focuses the field. Apps with a domain
switch between **Output** and **Requests**.

**Variables**: values are masked; a click shows one. References are chips. Each row has Copy and a
menu.

**Settings** is one page of sections with a row of chips on top that follows the scroll, at every
width. Each setting is a title, at most one line saying what it does, and its control. Settings most
services leave alone are folded under **Advanced** at the end of their section; one that differs
from its default always shows. Danger Zone is last, with an ordinary label and a red icon. A field
that was changed raises one bar: **Discard · Save for Later · Deploy**.

**Terminal** opens over the panel from the service's menu and from ⌘K.

### Health

How the environment does over time: requests, errors, response time, CPU, memory, disk, and the
newest errors. It draws itself from what runs there. **Edit** adds, moves and removes blocks; a
chart can be added from a sheet with a live preview. One range drives everything, refreshing while
Live is on ([guide](../guides/observability.md)).

Charts draw one line per service in a fixed colour slot (the series palette in `index.css`,
validated for colour-blind separation), one y axis, a legend, and a crosshair listing every value.
**Points stand at their time**, straight lines between them, and a span nobody measured stays empty.
Axes step by round numbers (20, 40, 60 MB; decimals follow the step), clock labels are round and the
last stands at the right end. A line has 1.5 px; the others fade while one is pointed at.

### Logs

One stream for the environment over any range the store keeps: a search field with a small query
language and suggestions, a histogram by level, a line's detail beside the list, live tail and
export ([guide](../guides/logs.md)). Ordinary lines are grey, never blue.

### Servers

With one server, Servers opens that server. With more: one line for the servers as a whole, the
problem that matters most or that all are well ("home is offline", "hel1-b is almost full", "All 3
servers online"), then **Add Server** beside the title and a row per server: its state when it is
not simply online, "runs Servera", its address, and CPU, memory and disk as meters. Meters are
neutral and turn red only past 90 %, with the figure red too. Problems come first. A server waiting
to join is not a problem.

A server's page has the same form: its state, its details, usage as one chart, the services on it,
the volumes kept there, its disks, and what can be done with it.

### Settings

Seven panes in a side list, in this order. The first is open.

| Pane | Holds |
|---|---|
| **You** | Name, picture, email, password, second step, passkeys, where you are signed in; **API Tokens** › and **Agents** › |
| **Notifications** | The channels, and what each hears about |
| **Backups** | The copy elsewhere, Servera's own backup, the recovery kit |
| **Domains** | The installation's domain, addresses for new services, Cloudflare |
| **Sources** | Git accounts and servers, container registries |
| **People** | Members and invitations, the workspace's name and picture; **Sign-In** › and **Activity Log** › |
| **Updates** | The version, what is new, when it may update itself |

A person without administrator rights sees the panes they can use. A project's settings have the
same form: **General** (name, picture, description, Danger Zone), **Variables** (shared ones, with
their own environment switch), **Environments** (with previews), **Access** (who may do what, and
the project's tokens), **Webhooks**.

Every pane is built from the same few parts (`web/src/components/Pane.tsx`), and so are Servers and
Agents:

- **A status line** where the pane answers a question (are backups kept elsewhere, does anyone hear
  about problems, is this version current): a dot, a sentence, a line of detail, and the one action
  that fits.
- **Sections**: a title (with a count and an (i) for what it is), an action of 28 px beside it.
- **Setting rows**: a title and a line on what it does on the left, its control on the right,
  hairlines between.
- **Lists**: rows divided by hairlines, the state in words after its dot, the most important first;
  a long list shows its first few and "Show 9 More".

Nothing sits in a card inside a card. Adding or changing something happens in a dialog; forms open
filled with what is stored (write-only secrets stay empty, with a hint that empty keeps them).

### Phones and tablets

The same dashboard on every screen ([ADR 0049](../adr/0049-phones-and-tablets.md)), in three layouts
by width: a phone (below 640 px), a tablet (from 640 px: an unfolded phone such as the iPhone Duo,
an iPad mini, a phone turned) and the laptop (from 1024 px). The layout follows the width as it
changes, so opening or turning a folding phone moves nothing sideways, and the canvas fits the
project to the new screen. Nothing zooms in when a field takes focus, and nothing scrolls sideways.

On a phone the project's rail is a tab bar at the bottom, the panel takes the whole screen, sections
of settings are a row that scrolls sideways, a setting's control goes under what it sets, tables
keep their name and status columns and say the rest in a line, and dialogs sit near the top, as wide
as the screen. On a tablet the laptop's structure stays, with the panel over the canvas. Without a
mouse, what a row shows on hover is always shown, and keyboard hints are not.

## Flows

### First run

The installer prints a link that carries its token. It opens **Create Your Account**: name, email,
password (with Show). Then the first screen is Add: "Put your first app online". Nothing asks for
something the person cannot answer yet. What an installation should have (a copy of the backups
elsewhere, a channel, the recovery kit) comes as rows of the one list, once there is something to
lose.

### Ship

Add, one choice, and it deploys. The panel opens on the deployment, where the build streams. The
amber light around the card is the sign of a deploy wherever the service appears, with the running
time beside it. When it is live the ring closes in green and the check draws; when it fails it stops
where it is and turns red with the reason. The words are the same in the card, the toast, a
notification and the phone's Live Activity: "api is deploying", "api is live · 1 min 12 s", "api
failed: it ran out of memory".

### Fix

The one list, the card and the panel name the same cause in the same words. The failure card leads
with **what happened** (the reason up to its first full stop on the card, all of it in the panel),
shows the lines that prove it, and offers the button to where it is mended, then View Logs and
Redeploy.

### Change

A change is applied by **Deploy**. **Save for Later** keeps it: the service turns blue everywhere it
appears until it is deployed. Review lists every change by service, with its running and its saved
value, who made it and when, and **Put Back** for each. A value edited and put back is no change.
Deploy makes them one change set ([ADR 0056](../adr/0056-change-sets.md)), listed in Activity with
its note. **Discard** restores the running deployment's variables and settings and redeploys
nothing; shared variables are not discarded from one service, since every service uses them ([ADR
0018](../adr/0018-deployment-variable-snapshots.md)).

### Domains

A domain says whether it really works, in words, from a real DNS lookup and HTTPS check: **Live**
(with the certificate's end date), **Waiting for certificate**, **Points to Railway**, **Behind
Cloudflare proxy**, **No DNS record**. Anything short of Live is amber (red only when the check
itself failed): the domain is not broken, only not here yet. **Set Up** opens, in place, what was
found, the exact record to create (copyable), the Cloudflare note when it applies, and **Check
Again**. The service Overview shows the same words beside each address, and **Open** prefers an
address that works. ([guide](../guides/domains.md))

When no Cloudflare token is configured, a domain whose nameservers are Cloudflare's says so ("Its
DNS is on Cloudflare. Connect Cloudflare and Servera sets the record up for you"); any other custom
domain asks the question instead.

### Database

A database's **Data** tab is where its data is: a segmented control switches **Browse**, **Query**
and **Health**, and the panel widens while the tab is open (the canvas stays in view on the left).
Browse is a list on the left (tables by schema, or a key pattern for Redis) and a grid on the right:
column names with their types, values in mono, NULL as a small italic word, numbers right-aligned. A
row or key opens in a sheet inside the tab, reading first; **Edit** turns values into fields. Edits
follow the change colour: the grid shows staged values in blue under a blue "N changes to apply" bar
with **Discard** and **Apply**, as the canvas does for undeployed changes. Query is read-only until
**Allow Writes**, which outlines the editor in blue. Health leads with findings in words (amber to
act, red when something failed, a green check when all is well), each with its button, and the
numbers come after. Binary values are described, never dumped. ([guide](../guides/databases.md))

Settings → Database lists a Postgres's **Extensions**: the installed ones first, then the rest under
category chips and a search. One that loads at start says so in small grey text; until it is
deployed it reads "Waiting for a deploy" in the change blue, and the service shows the change on the
canvas and in the changes bar ("Extensions loaded at start"), like any other setting. Versions are
not a setting: **Add** offers the newest PostgreSQL, and typing a version ("postgres 16") shows the
earlier majors, each saying what it is for.

**Version** sits above Extensions: four quiet lines (version, image, sorting, size with the free
space) and **Rebuild…** beside the title. The dialog has the same shape as the switch: choice cards
(version, then sorting, only when there is a choice), a numbered "What happens" list and the space
it needs. While it runs, the four steps tick by in place; once switched, a blue card (the change
colour: it is not settled until finished) says what was verified, with **Put Back** and **Finish**.
A failed rebuild is one red line that ends with "The database runs as before."

### Moving from Railway

An imported project carries its move until the person finishes it: **Moving from Railway**, a
floating sheet at the canvas's top left (under the changes bar), for the environment in view. It
folds into a pill ("Moving from Railway · 3 of 5"), remembered per project. Its steps are a vertical
line of marks (done green with a check, the current one ringed, work in progress amber and pulsing,
a failure red) and each is read from the real state, never ticked by hand: Services and settings,
Copy the data (each database with what its copy verified, "12 tables, 3,401 rows, the same as on
Railway"), Check the services, Switch traffic (each domain with its state; without a custom domain
"Stop Railway and copy a last time", and left out when there is no data either), Remove the project
on Railway (a link to Railway and **Finish**).

**Switch…** opens one confirmation that shows everything before anything happens: the choice for
Railway's apps (*Pause them*, recommended, or *Keep them running*, each saying what it costs), the
steps in order, and every domain with its exact DNS change, or the record to create by hand. While
it runs, the panel lists its steps live; a failure says what happened and that everything was put
back. After the switch, **Move Back** sits next to the result. The import's review step shows the
same domain table before anything is created: where each domain points now, and how it will be
switched. ([guide](../guides/import-from-railway.md#moving-from-railway-the-panel))

### Delete

What can be put back is deleted after one plain question, which says what goes and that it is kept
for a week. The toast has **Put Back**, and Recently Deleted keeps it ([ADR
0100](../adr/0100-deleted-things-can-be-put-back.md)). What cannot be put back (Delete for Good, an
installation that keeps nothing) says so and asks for the name.

## Language

`internal/words/words.json` holds the words for states and the way numbers are written, once for the
server, the CLI, the dashboard and the apps. A test in each fails when its copy, or what its
formatters write, differs.

### One word for each thing

| It is called | Not |
|---|---|
| **Online** (a service or a server that is well; "5/5 online") | Running, Healthy, Active, Operational |
| **Live** (the deployment that serves; a domain that works) | Active, Successful |
| **Healthy** (a disk, a backup) | OK, Good |
| **Down** (a service that should serve and does not), **Failed** (a deployment, a run, a backup) | Failing, Error, Unhealthy |
| **Stopped** (a service), **Removed** (an older deployment) | Offline (only servers are), Inactive |
| **Not deployed**, **Asleep**, **Idle**, **Scheduled** | No deploys, Sleeping |
| **Cannot reach** (a service whose server is away), **Cannot check** (the state as a whole) | Unknown, N/A |
| **Waiting for Checks** | Waiting for CI |
| **Deployments**; the verb is **Deploy** | Deploys, Releases, Ship |
| **Server** | Node, machine, host |
| **Usage** (CPU, memory, requests over time) | Metrics, Activity |
| **Activity** (what happened in a project), **Activity Log** (in the workspace) | Feed, Audit log |
| **Search** | Find, Command Palette |
| **Put Back** (a deleted thing, a change, an older deployment); **Restore** (a backup) | Undo, Undelete, Roll Back |
| **Sign In**, **Sign Out** | Log in, Unpair |
| **Switch** (moving a domain to here), **Move Back** | Cutover |
| **Access** (what a token or person may do) | Permissions, Scopes |
| **Panel** (beside the canvas), **sheet**, **dialog** | Inspector, drawer, modal |

### Writing

- **Title Case** for buttons, menu items, tabs, names of places, and titles of pages and dialogs.
  **Sentence case** for sentences, headings inside a page, labels and placeholders. No articles in
  buttons ("Add Domain").
- **An ellipsis** on what asks for more before it acts ("Delete Service…"). The button in the dialog
  has the bare verb ("Delete").
- **A line of facts** goes: what, then when, with a middle dot. "Deployed from main · 2 hr ago".
- **A question** names the thing and says what follows: "Stop api?" "It goes offline until it is
  deployed again." **Stop**.
- **Errors** say what happened, then what to do, and wrap instead of being cut. Never only "Error".
- **Empty**: what this place is for, and the first action. An empty list inside a page is one quiet
  line ("No registries").
- **Few words.** No paragraph explains a screen. What really needs an explanation has it behind an
  (i), in the dialog, or in a guide.
- Say "address", not "upstream"; "email", not "e-mail".

### Numbers and times

English words, the day before the month, a 24-hour clock, in every language of the browser. One
function per kind (`web/src/lib/format.ts`, `internal/words`, the apps' `Format.swift`), tested
against the cases in `words.json`.

| Kind | How |
|---|---|
| Ago | Rounded down: just now, 48 min ago, 3 hr ago, yesterday, 5 days ago, then the date (4 Mar 2026). The full time on hover |
| Clock | 14:02, with seconds only in logs. The date once, as the day's line |
| Duration | 0.4 s, 12 s, 2 min 5 s, 1 hr 3 min, 85 days |
| Size | Steps of 1024: 512 B, 3.5 MB, 65 MB. One decimal below ten, none above, never ".0" |
| Share | <0.1%, 3.4%, 12% |
| Response time | 240 ms, 1.3 s |
| Count | 14,310; where there is little room 6.3k |
| Range | 1 hr · 6 hr · 24 hr · 7 days; in a menu "Last hour", "Last 7 days" |
| Missing | — |

Figures that change have digits of equal width; where a figure is the point, only its changed digits
roll.

## Visual language

### Colour

Black and white. The accent is the opposite of the background: **black in light mode, white in dark
mode**. Primary buttons, selection and focus use it; everything else is greys. The values are the
tokens at the top of `web/src/index.css`; `scripts/sync-design-tokens.py` in the apps' repository
copies them.

| Colour | Means | Never |
|---|---|---|
| Green | It is well: a dot, a check, the ring that closes | A state word, a button |
| Amber | Work is under way (it moves) or a person is waited for (it stands still) | Decoration |
| Red | Broken, or this deletes something | A warning that can wait |
| Blue | Saved, not deployed yet | Information, links, log levels |
| Violet to cyan | Work handed to AI agents, as a thin line or a mark | A state, a fill |

Secondary and tertiary text pass WCAG AA (4.5:1) on every surface they sit on. Hierarchy comes from
size, weight and those two greys; text that has to be read is not faded further.

Logos of technologies keep their official colours (Devicon, MIT, `web/src/assets/logos`), a little
larger than line icons; dark ones are brightened in the dark. The agents have their own marks. A
star is filled in the text's colour.

### Surfaces, corners, shadows

- **What floats is opaque** (`surface`): dialogs, the panel, the palette, popovers with content.
  Glass is for bars and menus, nothing else.
- **One box at most.** A list is one container with hairlines; a chart, a figure or a form stands on
  the page. Icons stand bare: no tile, no tinted circle.
- **The chosen row** is darker than its ground in light mode and lighter in dark mode.
- **Corners**: 6 (chip), 10 (control), 14 (card, menu), 18 (panel), 24 (dialog). Something inside a
  rounded thing has its corner minus the gap.
- **Shadows**: `raised` (a control on its ground), `float` (menus, popovers, toasts), `sheet`
  (dialogs, the panel, the palette). Nothing else has one.

### Type

The system font (SF Pro on Apple platforms, Inter elsewhere), SF Mono for code and values. Sizes are
the `--text-*` steps: 11, 12, 13 (body), 14, 15 (a heading inside a page, semibold), 18 (dialog
title), 22 (a page's or the panel's title), 28, 40. No other size.

### Icons

Lucide, 1.75 px strokes, drawn bare at 16 (beside text), 20 (alone, or leading a row) and 28 px (an
empty state); 20, 24 and 28 on the iPhone. The same thing has the same icon in all three apps.

### Sizes

| | Web and Mac | iPhone |
|---|---|---|
| A field, a button beside a field, a dialog's footer | 36, corner 10 | 44, corner 10 |
| A button beside a title or in a row | 28, corner 8 | 36 seen, 44 to touch |
| Close (a bare X) | 20 in 36 | 20 in 44 |
| A row of a list | 44 and more | 52 and more |

- **One primary button per view**, filled with the accent. Secondary is raised grey, plain is text.
  Red text on a hairline deletes; filled red only in the last question.
- **A main button that cannot be pressed** is `surface-3` with `fg-subtle` text, not a faded black
  slab.
- **Underlined tabs** for the parts of one thing, with one marker that travels. **A segmented
  control** for ranges and for views of the same data. **Chips** only for the sections of one long
  page.

### Motion

Things move from where they come from, and leave the same way. Exits are faster than entrances.

| Name | Time | For |
|---|---|---|
| `press` | 160 ms | A press, a hover, a menu from its button |
| `surface` | 220 ms, out 140 | Dialogs, popovers, a tab's marker, a cross-fade |
| `panel` | 280 ms, out 200 | The panel and sheets over it (32 px) |
| `travel` | 440 ms | Coming closer: card to canvas, canvas to service, and back |
| `settle` | 420 ms, a little past its end | One thing that is done: the check, the ring |

Everything uses one curve in (`.22, 1, .36, 1`) and one out (`.4, 0, 1, 1`). Reduced Motion makes
each an instant change; the words still change. The amber light of work moves only while there is
work.

**Waiting**: nothing for the first 200 ms. Then a page or the canvas shows the mark opening and
closing its road ([brand guide](../brand.md)); a list on the web and the iPhone shows the shapes of
its own rows, as many as last time. The Mac shows the mark everywhere. Bars, titles and tabs never
wait.

## Feedback

- **Buttons answer in place.** A save, test or backup button turns for about a second and a half
  into a drawn check and what happened ("Saved", "Backed Up"), then returns.
- **New rows mark their place** once (1.8 s); **removed rows leave in place** (160 ms) and the rest
  close up.
- **Results stay on their object**: a channel's test shows on its row ("Delivered in 120 ms" or the
  error).
- **Toasts** are for what happens away from where you are, and for Put Back. Bottom right, on the
  phone at the bottom; red only for an error, which stays until it is read.
- On the iPhone what is done gives one light tap, what failed one heavier.

## Accessibility

Every state has a word, not only a colour. Every control has a label. Focus is always visible (a
ring in the accent colour). Contrast meets WCAG AA in both modes. Everything works from the
keyboard: ⌘K to search, ? for shortcuts, Esc to close, 1–5 for the panel's tabs, ⌘1–⌘4 for the
project's places in the Mac app. Text can be enlarged without anything being cut off.

## How a change is checked

Looked at in the running product, not only in code: light and dark; a phone, a tablet, a laptop and
a wide screen; empty, one, many, forty; loading, failed, offline; long names; keyboard only; Reduced
Motion. Moving things are recorded and looked at frame by frame. The same screen of all three apps
is laid side by side.
