# alm-preview

An [alm](https://github.com/phuzle/alm) plugin that runs one copy of a
project's Docker Compose stack per worktree, each with its own readable
`.localhost` addresses. See [PLAN.md](PLAN.md) for the design; this is
milestone M1 (one preview per worktree).

```sh
cd ~/src/shop-checkout        # a worktree of a repo with .alm/preview.yml
alm pv up                     # https://checkout.shop.localhost
alm pv ls
alm pv use shop/checkout      # https://shop.localhost shows this preview
alm pv down --volumes
```

## Install

From a release (once there is one): `alm plugins install github.com/phuzle/alm-preview`.

From this folder, so edits count after each build:

```sh
make link        # go build -o alm-preview . && alm plugins install ./ --link
```

Needs alm 0.10.0 or later with its proxy set up (`alm proxy setup`), Docker
and `docker compose`.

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
`{{url.SERVICE}}`, `{{host.SERVICE}}`, `{{preview.slug}}`, `{{preview.id}}`,
`{{project}}`. Other keys: `start.profiles`, `start.ready_timeout` (seconds),
`start.labels: false` (skip the override file that labels containers
`alm.preview=ID`), and per service `compose_service` (when the compose name
differs) and `http_check` (a path polled until it answers below 500).

**Trust.** The first `up` of a manifest, and any `up` after its `start`,
`isolate`, `env` or `hooks` change, shows those parts and asks. Approvals are
kept by hash in `$ALM_PLUGIN_HOME/trust.json`. Without a terminal (MCP) an
untrusted manifest is refused; `alm pv trust DIR` approves it from a terminal.

## Names

| | Pattern |
|---|---|
| Preview ID | `PROJECT/SLUG`; the slug is the checkout's folder name (`--name` overrides) |
| Compose project | `pv-PROJECT-SLUG` |
| Public service | `https://SLUG.PROJECT.localhost` |
| Other services | `https://SERVICE.SLUG.PROJECT.localhost` |
| Current (`pv use`) | `https://PROJECT.localhost` |

## Commands

```
init [DIR] [--local] [--name N] [--compose F] [--force]
up [DIR] [--name S] [--no-build] [--profile P]
ls [--project P] [--json] [--no-memory]
status [ID] [--json]
use ID
open [ID [SERVICE]] [--print]
logs [ID [SERVICE]] [-f] [--tail N]
stop [ID] | start [ID]
down [ID] [--volumes] [--yes]
gc [--yes]
doctor [DIR] [--json]
trust [DIR]
```

An ID left out means the preview of the current folder. `down` keeps volumes
and images (and a record of them) unless `--volumes`; `down --volumes` and
`gc` list exactly what goes, with sizes, and ask.

## What it touches

State is `$ALM_PLUGIN_HOME/state.json`. Preview only stops, removes or relinks
what that file says it created: containers of its `pv-…` compose projects, the
volumes and images recorded for them, and the hostnames it linked. It never
edits alm's files; links are made with `alm proxy` and removed with
`alm proxy rm`. A hostname alm already links that preview didn't make is
refused, not taken over.

## MCP tools

alm serves them as `alm_preview_TOOL`:

| Tool | Access |
|---|---|
| `ls`, `status`, `logs`, `doctor` | read |
| `use` | write |
| `up`, `stop`, `start` | run (refused for an untrusted manifest) |
| `down`, `gc` | run. With data: the first call deletes nothing and returns the list and a token; a second call with that token deletes exactly that list |

## Development

```sh
make test          # unit tests
make integration   # brings up examples/hello twice in Docker, links, swaps, removes
```

The integration test needs Docker, alm's proxy and `nginx:alpine`. It works
under `.test-tmp/` in the repository because Docker VMs such as Colima share
only the home folder. [examples/hello](examples/hello) is a two-service stack
to try by hand.

Releases use GoReleaser (`.goreleaser.yaml`): `alm-preview_OS_ARCH.tar.gz`
with the program and `plugin.json`, plus `checksums.txt`.
