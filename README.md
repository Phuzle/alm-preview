# alm-preview

An [alm](https://github.com/phuzle/alm) plugin that runs one copy of a
project's Docker Compose stack per worktree, each with its own readable
`.localhost` addresses. Previews can share heavy services (one Keycloak for
all of them), and a frontend can be wired or routed to another preview's
backend. A new preview can start with a copy of another's data, and previews
can sleep and wake on the first request. See [PLAN.md](PLAN.md) for the
design; this is milestone M4.

```sh
cd ~/src/shop-checkout        # a worktree of a repo with .alm/preview.yml
alm pv up                     # https://checkout.shop.localhost
alm pv ls
alm pv use shop/checkout      # https://shop.localhost shows this preview
alm pv up --share keycloak=sso/main          # use sso/main's Keycloak instead of its own
alm pv route shop/checkout --header 'X-Preview: b' --to shop/b   # live, no restart
alm pv wire shop/checkout web --api shop/payments                # restart web with another api
alm pv up --data-from shop/main --stop-source  # start with a copy of main's database
alm pv sleep shop/checkout    # stopped; opening its address starts it again
alm pv down --volumes
```

## Install

From the latest release:

```sh
alm plugins install github.com/phuzle/alm-preview
```

Or from a clone, so edits count after each build:

```sh
make link        # go build -o alm-preview . && alm plugins install ./ --link
```

Needs alm 0.14.0 or later with its proxy set up (`alm proxy setup`), Docker
and `docker compose`. Shared services need Compose 2.24 or later
(`alm pv doctor` checks).

## The manifest

`.alm/preview.yml` in the repository (the nearest one above the folder you
run from), or `$ALM_PLUGIN_HOME/projects/NAME.yml` matched by git remote for
repositories you don't own. `alm pv init` drafts one from the compose files;
`alm pv init --local` writes the second kind.

```yaml
name: shop
start:
  compose: [docker-compose.yml]   # or: command: make up (uses $COMPOSE_PROJECT_NAME)
  env_file: .env                  # copied from the main checkout when a worktree has none
  ready: wait                     # docker compose up --wait; or none
isolate:
  project: COMPOSE_PROJECT_NAME   # set to pv-shop-checkout
  image_tag: IMAGE_TAG            # set to checkout
services:
  web: {container_port: 8080, port_env: WEB_PORT, public: true}
  api: {container_port: 8080, port_env: API_PORT}
env:
  PUBLIC_URL: "{{url.web}}"       # https://checkout.shop.localhost
```

Every `port_env` is set to `0`, so Docker picks free host ports and previews
never clash; alm's proxy finds the port again each time. Anything that names a
URL (CORS origins, redirect URIs) should use `{{url.SERVICE}}`. Templates:
`{{url.SERVICE}}`, `{{host.SERVICE}}`, `{{preview.slug}}`, `{{preview.key}}`
(the slug with `_` for `-`, for database names), `{{preview.id}}`,
`{{project}}`. Other keys: `start.profiles`, `start.ready_timeout` (seconds),
`start.labels: false` (skip the override file that labels containers
`alm.preview=ID`), and per service `compose_service` (when the compose name
differs) and `http_check` (a path polled until it answers below 500).

Keys for M2 are in [Shared services](#shared-services) and
[Wiring and routing](#wiring-and-routing); `volumes:` is in
[Seeding data](#seeding-data).

**Fixed addresses.** `host: NAME` on a service gives it
`https://NAME.PROJECT.localhost` in whichever preview runs it, for a project's
shared infrastructure (`keycloak: {container_port: 8080, host: keycloak}` is
`https://keycloak.shop.localhost`). One preview at a time holds it: `up` of
another is refused until the first is down.

**Overrides beside a local manifest.** A manifest kept in
`$ALM_PLUGIN_HOME/projects/` may list `start.overrides`: compose files next to
it (paths relative to its folder), given after `start.compose`. Every checkout
of the project gets them with no files of its own, so a new worktree needs
nothing copied in. Their content is part of trust.

**Lifecycle hooks.** `on_create` runs in the preview's checkout after its first
`up` that works; `on_purge` runs when `down --volumes` deletes its data. They
are for data a preview keeps outside its own volumes, such as its database on
a shared server. A failed `on_create` is a warning and runs again on the next
`up`; a plain `down` forgets that it ran, so keep it idempotent. Both get
`PV_ID`, `PV_PROJECT`, `PV_SLUG`, `PV_KEY` (the slug with `_` for `-`, for
database names), `PV_COMPOSE_PROJECT`, `PV_URL` (the public service),
`PV_URL_SERVICE` per service (upper case, `_` for `-`) and `PV_URLS`.

**Trust.** The first `up` of a manifest, and any `up` after its `start`
(override files included), `isolate`, `env`, `hooks` or copyable volumes
change, shows those parts and asks. Approvals are
kept by hash in `$ALM_PLUGIN_HOME/trust.json`. Without a terminal (MCP) an
untrusted manifest is refused; `alm pv trust DIR` approves it from a terminal.

## Names

| | Pattern |
|---|---|
| Preview ID | `PROJECT/SLUG`; the slug is the checkout's folder name (`--name` overrides) |
| Compose project | `pv-PROJECT-SLUG` |
| Public service | `https://SLUG.PROJECT.localhost` |
| Other services | `https://SERVICE.SLUG.PROJECT.localhost` |
| A service with `host: NAME` | `https://NAME.PROJECT.localhost` |
| Current (`pv use`) | `https://PROJECT.localhost` |

The slug `current` is reserved: `pv-PROJECT-current` is the project's proxy
group.

## Shared services

One preview provides a service; previews of any project use it instead of
starting their own copy. [examples/shared-keycloak](examples/shared-keycloak)
is a working pair.

```yaml
# provider (.alm/preview.yml of sso)
services:
  keycloak: {container_port: 8080, public: true, shareable: true}
env:
  KC_HOSTNAME: "{{url.keycloak}}"
hooks:
  on_attach: sh hooks/keycloak-redirects.sh add      # run on the host, in this checkout
  on_detach: sh hooks/keycloak-redirects.sh remove
```

```yaml
# consumer (.alm/preview.yml of shop)
ca_env: NODE_EXTRA_CA_CERTS          # how this runtime trusts an extra CA (for public_names)
services:
  keycloak:
    container_port: 8080
    stub: forwarder                  # default; or inert
    skip_with: [keycloak-db]         # services only it needs: inert stubs too
    consume_env:                     # extra env for compose while shared
      OIDC_INTERNAL: "{{shared.internal}}"
  pg:
    container_port: 5432
    data:                            # what it keeps in the shared one (Data page)
      - {kind: postgres, name: "shop_{{preview.key}}"}
  api: {container_port: 9000, public_names: true}
env:
  OIDC_ISSUER: "{{url.keycloak}}/realms/shop"   # the shared one's URL while shared
```

```sh
cd ~/src/sso && alm pv up                         # the provider, once
cd ~/src/shop-checkout && alm pv up --share keycloak=sso/main
alm pv share ls
alm pv up --unshare keycloak                      # its own copy again
```

- A shareable service joins the Docker network `alm-pv-shared` with the alias
  `SERVICE.PROJECT-SLUG` (`keycloak.sso-main`). Preview creates the network
  when it's missing and removes it, if it created it, when nothing uses it.
- The consumer gets a generated compose override (in
  `$ALM_PLUGIN_HOME/overrides/`, never in the checkout) that replaces its own
  service. The default **forwarder** is an `nginx:alpine` TCP forwarder with
  the service's name, healthy when the shared one answers, so the project's
  `keycloak:8080` and its `depends_on` keep working. It looks the shared
  service up again on each connection, so a recreated provider is found. An
  **inert** stub (`busybox`) only stays healthy; then every service of the
  consumer joins the network and must reach the shared one through
  `consume_env`. The override `!reset`s the replaced service's ports, volumes,
  env, build and so on, which needs Compose 2.24 or later.
- `{{url.SERVICE}}` and `{{host.SERVICE}}` of a shared service name the
  provider's address. `consume_env` adds `{{shared.url}}`, `{{shared.host}}`,
  `{{shared.alias}}`, `{{shared.port}}`, `{{shared.internal}}`
  (`http://ALIAS:PORT`) and `{{shared.id}}`. A consumer gets nothing else from
  the provider.
- `public_names: true` on a consumer's service is for clients that only take
  an issuer URL and fetch it themselves: the container gets `extra_hosts`
  entries pointing the shared hostnames at `host-gateway`, and alm's CA
  mounted at `/etc/alm-preview/ca.pem`, named by `ca_env` when set. Otherwise
  Docker resolves `*.localhost` to the container itself.
- Shares are remembered: a later `up` keeps them until `--unshare`.
- `data:` on a consumer's service names what it keeps inside the shared one,
  for the dashboard's Data page: a list of `{kind, name}`, where kind is
  `postgres`, `mysql`, `mongo`, `clickhouse`, `redis` or `vault` and name is a
  template like `consume_env`'s (`shop_{{preview.key}}`,
  `secret/shop/{{preview.slug}}`). Without it, `up` guesses from database URLs
  in `consume_env` (`postgres://…/shop_a` is the database `shop_a`), and the
  page says it guessed. Each `up` records what it finds; the record stays
  until the preview is removed with its data, when its `on_purge` runs. It
  names no code, so it isn't part of trust, and `alm pv init` doesn't draft it.
- **Hooks** belong to the provider and are covered by trust. `on_attach` runs
  after a consumer's `up`, and again for every attached consumer whenever the
  provider is brought up or started, since a recreated provider may have lost
  what they registered. `on_detach` runs on the consumer's `down` and on
  `--unshare`. They get `PV_HOOK`, `PV_PROVIDER_ID`, `PV_PROVIDER_SERVICE`,
  `PV_SHARED_URL`, `PV_SHARED_HOST`, `PV_SHARED_ALIAS`, `PV_SHARED_PORT`,
  `PV_CONSUMER_ID`, `PV_CONSUMER_PROJECT`, `PV_CONSUMER_SLUG`,
  `PV_CONSUMER_SERVICE`, `PV_CONSUMER_URL` (its public URL), `PV_CONSUMER_URLS`
  and `PV_ALM_CA`. Hooks must be safe to run twice. A failing hook is a
  warning; `share ls` shows it. If the provider's manifest changed and isn't
  approved again, its hooks don't run.
- **Keycloak** as a provider needs `KC_HOSTNAME` (the public issuer),
  `KC_HOSTNAME_BACKCHANNEL_DYNAMIC=true` and `KC_PROXY_HEADERS=xforwarded`.
  Redirect URIs can't be a host wildcard in Keycloak, so register each
  consumer from `on_attach`. Signing in once signs in every preview, since
  Keycloak's cookie is on its one hostname.

## Wiring and routing

**`wire`** restarts one service with an upstream pointed at another preview:

```yaml
services:
  web: {container_port: 8080, public: true, upstreams: {api: API_UPSTREAM}}
```

```sh
alm pv wire shop/checkout web --api shop/payments        # or api=shop/payments.backend
alm pv wire shop/checkout web --api -                    # back to its own
```

The target joins `alm-pv-shared` at once (no restart) and stays on it at its
next `up`; the frontend gets `API_UPSTREAM=http://api.shop-payments:PORT` and
only its container is recreated. Compose must read the variable, e.g.
`API_UPSTREAM: ${API_UPSTREAM:-http://api:8080}`. Wires are remembered.

**`route`** adds live rules in alm's proxy, with no restart:

```sh
alm pv route shop/checkout --header 'X-Preview: b' --to shop/b       # on checkout's own hostname
alm pv route shop/checkout --cookie preview=b --to shop/b
alm pv route shop/checkout --path /api/pay --to shop/payments.api    # prefix kept
alm pv route shop/checkout --current --path /api --to shop/b.api     # on https://shop.localhost
alm pv route ls
alm pv route rm r1a2b3c       # or a preview ID: every rule on or to it
```

Conditions combine; a rule matching the same way replaces the old one.
WebSockets follow the rules. Rules on one hostname share its cookies and
storage, whichever preview answers. Taking a preview down removes rules on or
to it.

## Seeding data

`up --data-from ID` starts a new preview with a copy of another preview's
data. Only volumes the manifest marks copyable are copied, by their key under
the compose file's top-level `volumes:`:

```yaml
volumes:
  pgdata: {copy: true}
```

```sh
alm pv up --data-from shop/main                  # refused if shop/main is running
alm pv up --data-from main --stop-source         # stop it for the copy, start it again
alm pv up --data-from main --live-copy           # copy while it runs
```

- Preview runs `docker compose up --no-start`, so compose creates the new
  volumes itself, copies each one with a throwaway container (`alpine:3`,
  `cp -a`, the source mounted read-only, no network), then starts as usual.
- Only into volumes this `up` creates: if the preview already has one of them
  (a later `up`, or a `down` that kept data) it's refused; `down --volumes`
  first. Only between previews of the same project, and only with
  `start.compose` (not `start.command`).
- **A running source is refused** unless you choose: copying a database's
  files while it writes can give a copy it can't read. `--stop-source` stops
  the source's containers for the copy and starts them again (consistent, a
  short outage); `--live-copy` copies anyway (no outage, maybe inconsistent).
  A stopped or sleeping source needs neither. The output says which it was.
- A copyable volume the source doesn't have starts empty, with a note.
- Over MCP: `up` with `data_from` and `stop_source` or `live_copy`. The local
  API has no `up`, so not there.

## Sleep and wake

```sh
alm pv sleep [ID]              # stop it; its addresses now wake it
alm pv wake [ID]               # or just open one of its addresses
alm pv autosleep 4h            # previews idle for four hours sleep (off by default)
alm pv autosleep --project shop 30m | off | default
alm pv autosleep               # the settings and each preview's verdict
```

A sleeping preview's containers are stopped and its hostnames point at
preview's own API service (the plugin's service, below), and so do the
project's fixed address and `route` rules that lead to it. A request there
gets a "starting…" page (503, `Retry-After`, reloading every two seconds;
plain text for requests that don't ask for HTML) while the API starts the
preview, waits until its containers are healthy and its ports take
connections, and points the links back; the page's next reload reaches the
preview. Each is one `alm proxy apply` of the preview's and project's groups.
`pv ls`, the API and the extension show `sleeping`.

- Sleep needs the API service running, or nothing would wake the preview; use
  `stop` then. It's refused for a preview whose shared services others use,
  or that others are wired to: their traffic goes over Docker's network and
  would never wake it.
- `start` of a sleeping preview wakes it; `stop` of one leaves it stopped and
  points its links back at its containers; `up` and `down` work as usual.
- The API's port changes when it restarts, so on start it points sleeping
  previews' links at its new port.
- Waking runs no repo code, but it's refused for a manifest that changed
  since it was approved, like `start`. Anyone who can open the preview's
  address can wake it, as they could use it awake.
- **Autosleep** is off unless set, globally or per project, in
  `$ALM_PLUGIN_HOME/config.json` (via `pv autosleep`). The API service checks
  every minute. Idle means no request on any of the preview's hostnames (and
  the fixed address while it's current, and hostnames of rules leading to it)
  for that long, counted from its last start or wake at the earliest. The
  times come from alm's proxy (`alm proxy ls --json`, alm 0.13.0): an open
  connection, such as a dev server's live-reload WebSocket, keeps a preview
  busy, and a preview nobody opened counts from when its link was made. A
  time alm doesn't know yet (a link made in the last ~10 seconds, or an older
  proxy) is never idle. Health checks go to containers, not hostnames, so
  they don't count as use.
  Providers with consumers and wire targets are kept awake.

## Proxy groups

Links are made through alm's groups (alm 0.11.0), so each change is one
`alm proxy apply` that either happens whole or not at all:

| Group | Holds |
|---|---|
| `pv-PROJECT-SLUG` | the preview's own hostnames |
| `pv-PROJECT-current` | `PROJECT.localhost` and every `route` rule of the project |

`pv use` is one apply of the project's group. Links made by M1, before
groups, are moved into a group with `--take` the first time, and only those
that `state.json` says preview created. `pv status` reads both groups with
`alm proxy ls --group NAME --json` and lists anything state expects that alm
no longer has (a rule removed by hand); `up` or `use` puts it back.

## Commands

```
init [DIR] [--local] [--name N] [--compose F] [--force]
up [DIR] [--name S] [--no-build] [--profile P] [--share SERVICE=ID[.SERVICE]] [--unshare SERVICE]
   [--data-from ID [--stop-source | --live-copy]]
ls [-a|-d] [-f KEY=VALUE] [--format F] [--json] [-q] [-l] [-t] [-r] [-h] [--no-trunc]
   [--project P] [--no-memory]
status [ID] [--json]
use ID
open [ID [SERVICE]] [--print]                 # open /p/shop/checkout/logs: a page of the dashboard
dashboard [PAGE] [--print]                    # alias ui
logs [ID [SERVICE]] [-f] [-n LINES]
stop [ID] | start [ID]
sleep [ID] | wake [ID]
autosleep [--project P] [AFTER|off|default] [--json]
down [ID] [--volumes] [-y]                   # also rm, remove, delete
gc [-y]
doctor [DIR] [--json]
trust [DIR] [-y]
share ls [--project P] [--json]
wire ID SERVICE --UPSTREAM ID[.SERVICE]
route ID --to ID[.SERVICE] [--path P] [--header 'N: V'] [--cookie N=V] [--service S | --current]
route ls [PROJECT] [--json] | route rm RULE|ID…
pair [--name N] | pair ls [--json] | pair rm ID…|--all
extension [status] | profiles | install [--browser B] [--profile P] [--unpacked] | update
serve-api [--no-link] [--addr HOST:PORT]     # run by alm as the plugin's service
```

An ID left out means the preview of the current folder. `down` keeps volumes
and images (and a record of them) unless `--volumes`; `down --volumes` and
`gc` list exactly what goes, with sizes, and ask.

Options work as in alm's own commands:

- `--name VALUE` and `--name=VALUE` are the same, short options combine
  (`-ltr`, `-qy`), `--` ends the options, and an option a command doesn't
  have is an error.
- Every command that changes something takes `-q`, `--quiet` (print only
  errors, and what a question needs) and `-y`, `--yes` (answer yes). `-y`
  never trusts a new or changed manifest: that takes `alm pv trust`, where
  `-y` approves it after showing it.
- `logs` takes `-f` (follow) and `-n LINES`.
- `list` and `ps` are other words for `ls`, `log` for `logs`, and `rm`,
  `remove` and `delete` for `down`.

### Listing

`alm pv ls` shows only active previews and says how many it left out; `-a`
shows them all. Active means running, starting, sleeping, failing or
unhealthy: a request or a look is due. Stopped previews, ones taken down with
their data kept, and ones without containers are the rest (`-d` lists only
those).

| Flag | Does |
| --- | --- |
| `-a`, `--all` | every preview |
| `-d`, `--inactive` | only stopped, down and no containers |
| `-f`, `--filter key=value` | `id`, `project`, `state`, `branch`, `commit`, `url` or `folder`; a word alone matches the ID |
| `--project P` | only this project |
| `--format` | `table`, `json` (one object a line), or a Go template |
| `--json` | one JSON array, with every detail |
| `-q`, `-1` | IDs only |
| `-l`, `--long` | also the project and the last change |
| `-t` / `-r` | newest first (last up, stop, sleep or wake) / reverse the order |
| `-h` | times as `3d ago` |
| `--no-trunc` | don't shorten long branches and folders |
| `--no-memory` | skip docker's memory figures (faster) |

Filters match substrings, or globs with `*`, `?` or `[`, ignoring case. Repeat
a key for any of its values; different keys must all match. A `state` filter
looks at every preview, as if with `-a`. `alm pv ls --help` lists the fields.

```sh
alm pv ls -f project=shop -f 'branch=feat*'
alm pv ls -d -q | xargs -n1 alm pv down -y        # remove every stopped one, keeping data
alm pv ls --format 'table {{.ID}}\t{{.URL}}'
alm pv ls -a --json | jq -r '.[].id'               # scripts: -a for every preview
```

The dashboard, the extension and the MCP `ls` tool list every preview, as
before.

## What it touches

State is `$ALM_PLUGIN_HOME/state.json`. Preview only stops, removes or relinks
what that file says it created: containers of its `pv-…` compose projects, the
volumes and images recorded for them, the hostnames and rules in its proxy
groups, and the `alm-pv-shared` network if it created it. It never edits alm's
files; it runs `alm proxy apply` and `alm proxy rm --group`. A hostname alm
already links that preview didn't make, or that another group holds, is
refused, not taken over.

## MCP tools

alm serves them as `alm_preview_TOOL`:

| Tool | Access |
|---|---|
| `ls`, `status`, `logs`, `doctor`, `share_ls`, `routes`, `autosleep` | read |
| `use`, `route`, `unroute` | write (proxy changes only) |
| `up` (with `share`, `unshare`, `data_from`), `stop`, `start`, `sleep`, `wake`, `wire` | run (refused for an untrusted manifest) |
| `down`, `gc` | run. With data: the first call deletes nothing and returns the list and a token; a second call with that token deletes exactly that list |

## Dashboard

The plugin's service also serves a web app at `https://preview.localhost`:
every preview grouped by project (failing first), and a page per preview with
its services, its settings and all its services' logs in one stream. Every
page, tab and log filter has its own address, such as
`/p/shop/checkout/logs?svc=api&q=timeout&errors=1`.

```sh
alm pv dashboard                         # prints a sign-in link and opens it
alm pv dashboard /p/shop/checkout/logs   # lands on that page (also: alm pv open /p/…)
alm pv dashboard --print                 # only print the link
```

The link works once, for two minutes. Opening it sets a session cookie for
`preview.localhost` alone (HttpOnly, Secure, SameSite=Strict) that lasts 30
days from its last use. Without one, the dashboard says to run
`alm pv dashboard`. Previews live on other `.localhost` names, so they count
as the same site; the API therefore takes the cookie only on requests from
the dashboard itself (`Sec-Fetch-Site: same-origin` for reads, an exact
`Origin: https://preview.localhost` for every change). Sessions are kept as
hashes in `sessions.json` in the plugin's home.

On a preview's Services tab each service has a menu: its logs, Restart and
Stop while it runs, Start once it's stopped, and Remove container for a
stopped one (a leftover, say). Remove asks first, names the container and
removes only it (`docker rm`, never its volumes); if the service is still in
the compose files, the next `up` makes it again. A service another preview
provides offers that preview's page instead, and the menu does nothing while
the preview is asleep or down. Start and Restart need the manifest approved,
as `up` does.

The same menu switches a service to another preview's shared one ("Use a
shared one…", which lists the shareable services that are up, the same name
first) and a shared one back ("Run its own…"). Both are an `up --share` or
`up --unshare` in the preview's folder, without a build: the confirm says the
preview comes up again and which hooks run, and shows the command. Profiles
given to an earlier `up` with `--profile` aren't remembered; the manifest's
own `start.profiles` are used.

Settings (`/settings`) holds the theme (Light, Dark or System), the page
banner on or off (the extension reads it), the autosleep default (the same
value as `alm pv autosleep AFTER`, kept in `config.json`), single-key
shortcuts on or off (`/` search, `N` new preview, `?` the list of shortcuts),
the paired browsers and a link to Shared services. Theme, banner and
shortcuts are kept by the API in `settings.json`, so the extension's popup
shares them.

Data (`/data`) lists every place previews keep data: their volumes, the
volumes left by previews that are gone, and what they keep in shared services
(from `data:`, or guessed from `consume_env`), with sizes and what removing
the owner with its data does to each (deleted, `on_purge` runs, or kept). It
groups them by preview, or by where they live (`/data?view=place`); each has
a page (`/data/ID`). Sizes come from `docker system df -v`, which is slow,
so the service reads it in the background at most every five minutes and
after an action; until the first read the page shows no sizes. Shared
services' databases have no size.

A volume nobody owns, or one of a preview that is stopped or removed with its
data kept, can be deleted there (on its row or its page), and from Doctor's
"Data nobody owns". The confirm names each volume and its size and says it
can't be undone. A running or sleeping preview's volume can't be (the button
says why), nor one a container still mounts, nor one no preview made: the
API (`DELETE /api/data/{id}`) refuses those with the reason. Areas inside a
shared service aren't deleted from here; their page shows whose they are and
the statement to drop them in that service.

Overview (`/overview`, first in the top bar) answers whether anything needs
you: a card per object that does (a preview, data a removed preview left, a
tool on this Mac), worst first, each with its fix as a button: Restart, Start
again, Run hook again, Review and approve…, Remove…, Delete 1.6 GB…, Remove 2
containers…, with the same confirms as on Doctor. A preview with two
findings shows once, with "+1 on Doctor". Under it, a line per project (its
previews' states, the shared services it provides, its memory) and the last
few actions. Its count is the one the top bar's Doctor dot, Doctor's header
and the extension's badge show.

Doctor (`/doctor`) shows this Mac's checks (Docker, Compose, alm's proxy and
certificate, as `alm pv doctor` makes them) and what needs a look across
every preview, grouped by cause, each with its fix and the previews it
touches: a hook that failed on its last run, a port already in use, an up
that failed, a folder or branch that is gone, volumes nobody owns, and a
manifest changed since it was approved. By preview is the other grouping
(`/doctor?view=preview`). Fixes the API can do have a button (Start, Remove,
Open Data); the others give the command to copy. The service works the
report out in the background, at most once a minute and after an action;
Check again waits for a new one. The top bar's Doctor has a dot while
anything needs a look (anything the Overview lists).

Long actions (start, stop, restart, sleep, wake, use) run in the service, not
in the request: closing the dashboard or the popup doesn't stop one. Each is
an entry on the Activity page (`/activity`) with the latest line of its
output while it runs, then how it ended; the top bar shows a running one as
a pill. Autosleep and a request waking a sleeping preview show there too.
The list lives in the service's memory (the last 200 entries) and starts
empty when the service restarts.

Logs come from
`docker compose logs --timestamps`: the last 500 lines first, at most 2,000
kept, following new ones while the tab is visible; after a reconnect the
stream goes on from the last line's time and says so. Errors are guessed from
words such as error, fatal or panic.

The page is built into the program. From a clone, `make web` (bun 1.5)
checks and builds `web/dist/app`, and `make build` includes it when bun is
installed; a program built without it shows how to build it at
`https://preview.localhost`. To work on it:

```sh
cd web
bun install
bun run dev:mock   # http://localhost:5173 against a mock API with rare states
bun run dev        # against the real service at https://preview.localhost
```

With the mock, `/__mock?s=docker-unknown` (or `api-gone`, `signed-out`,
`normal`) switches what it answers, and `/__mock?activity=busy` starts a
long wake (`empty` and `sample` reset the activity list). With `bun run dev`, sign in with
`alm pv dashboard --print` and open the link with `http://localhost:5173` in
place of `https://preview.localhost`. `bun test src` runs the logic's tests,
and `go generate ./internal/api` rewrites `web/src/lib/api-types.ts` from the
Go structs (a test fails while it's out of date).

## Browser extension

The plugin has a service, `alm-preview serve-api`, which alm runs under
launchd once the plugin is installed. It listens on 127.0.0.1 only, at a free
port, and links itself as `https://preview.localhost` in the alm group
`preview-api` (removed again when it stops). It also answers sleeping
previews' hostnames with the starting page and runs autosleep. Its log is
`~/.config/alm/plugins/preview/logs/api.log`.

The Chrome extension in [extension/](extension) talks to it. Install it into
the browser profile you choose:

```sh
alm pv extension install                       # asks which Chrome profile
alm pv extension install --profile Work        # by name, email or folder ("Profile 2")
alm pv extension install --browser brave       # chrome, beta, chromium, brave, edge
alm pv extension install --unpacked            # without the Web Store
alm pv extension                               # what's installed, and paired browsers
```

- **From the Chrome Web Store** (the default): it opens the extension's
  unlisted [store page](https://chromewebstore.google.com/detail/ljcdbmhjjdimgnpdkfaaehmmomlnkdee)
  in that profile; click Add to Chrome. Chrome keeps it up to date. Its ID is
  `ljcdbmhjjdimgnpdkfaaehmmomlnkdee`.
- **Unpacked** (`--unpacked`): it copies the build that comes with the plugin
  to `~/.config/alm/plugins/preview/data/extension` (the plugin's home) and
  opens the profile's `chrome://extensions`: turn on Developer mode, click
  Load unpacked and choose that folder, once. Every `alm plugins update`
  refreshes the folder, and the extension reloads itself within a few minutes
  of its next use. Its ID is always `ocibkcmekoflmdfahcmmldnhlhpbpejn` (fixed
  by the key in the manifest).

A browser's profiles come from its `Local State` file. If macOS won't let the
terminal read it, name the profile's folder with `--profile` (`Default`,
`Profile 1`, …; `chrome://version` shows it as Profile Path).

From a clone, `make extension` builds `extension/dist` (npm install,
typecheck, tests, build; the popup is a React page of the `web/` workspace,
so it needs bun too), and `--unpacked` uses that.

The API accepts requests only from those two extension IDs. To allow another
one, such as a build with a different key, set `ALM_PREVIEW_ORIGINS`
(comma-separated `chrome-extension://ID` values) in the service's environment.

To pair it, click **Pair another** under Paired browsers in the dashboard's
Settings (or run `alm pv pair`) and type the code it shows into the popup.
The dialog says when the browser has paired. A code works once, for five
minutes; five wrong codes void every code waiting. The same list removes a
paired browser, as do `alm pv pair ls` and `alm pv pair rm ID` (or `--all`). Tokens are stored only as hashes. Pairing and every change need the
extension's `Origin`; Chrome leaves `Origin` off an extension's GETs, so
those are let through on `Sec-Fetch-Site: none` with a token. Codes come
only from the terminal or from the signed-in dashboard (its session cookie
and exact `Origin`); a paired extension can't make codes or unpair other
browsers, and there is no MCP tool for pairing.

What it does:

- **Popup** (slim; everything you read or confirm is in the dashboard):
  a "N to fix" badge, the same count as the Overview, that opens Doctor;
  the preview answering the current tab with its state, its one fix (Wake,
  Start or Restart), a broken one's reason with Logs, and its backend
  switch (below); up to four other previews (this tab's project first,
  broken first), each opening its page in the dashboard, with one button:
  Restart a broken one, Wake, Start or Sleep; "All N" and "Open
  dashboard". Links go to exact pages (`/p/PROJECT/SLUG/logs`) and reuse an
  open dashboard tab, unless a dialog is open or something is typed there.
  The theme follows the dashboard's setting (Light, Dark or System). To
  look at it without the extension: `cd web && MOCK=1 bunx vite`, then
  `/mock/popup.html?url=https://checkout.shop.localhost/`.
- **Badge:** the toolbar shows which preview the current tab is on, from its
  hostname; purple when the tab has a backend override.
- **Page banner:** an optional thin bar, `slug · branch · commit`, turned on
  in the popup's ⋯ menu and hidden per tab with its ×.
- **Per-tab backend:** for a shared frontend (`PROJECT.localhost` or a
  preview's own address), the popup's "This tab" picks a backend for that
  tab alone: buttons for up to three, a menu from the fourth, each with
  its state; picking a preview without a rule adds a
  `route --header` rule, and picking a sleeping one says it wakes it (about
  as long as it took last time). A `declarativeNetRequest` session
  rule scoped to the tab adds the header (`X-Preview: SLUG` for rules the
  popup adds); closing the tab drops it. Cookies are shared by every tab on
  the same hostname, so a sign-in from one backend can show up in another.

## Development

```sh
make test          # unit tests
make integration   # examples/hello and testdata/route in Docker: links, groups, use, route, wire, seeding, sleep and wake
make extension     # the extension's typecheck, unit tests and build
make web           # the dashboard's typecheck, lint, tests and build (bun)
ALM_PREVIEW_KEYCLOAK=1 make integration   # also examples/shared-keycloak (about five minutes)
```

The integration tests need Docker, alm's proxy, `nginx:alpine`, `alpine:3` and
`node:22-alpine` (and `quay.io/keycloak/keycloak:26.4`, `curl` and `jq` for
the Keycloak one). It works
under `.test-tmp/` in the repository because Docker VMs such as Colima share
only the home folder. [examples/hello](examples/hello) is a two-service stack
to try by hand.

Releases use GoReleaser (`.goreleaser.yaml`): `alm-preview_OS_ARCH.tar.gz`
with the program and `plugin.json`, plus `checksums.txt`. The release and CI
build the dashboard first and run the tests with `ALM_PREVIEW_REQUIRE_WEB=1`,
which fails when the program would ship without it.
