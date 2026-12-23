# alm-preview plan

An alm plugin that runs one copy of a project's stack per worktree, branch or PR, gives each a readable address, and lets you switch, share and route between them from the CLI, MCP or a browser extension.

**Status (24 Dec 2026):** approved by Shivam. M1 and the experiments E1/E2 are next. No GitHub repo yet: ask before creating it.

Items marked **(proposed)** are details Claude filled in and Shivam has not specifically confirmed.

## 1. Goals

- Start an identical stack for any worktree in one command, without hand-picked ports, project names or image tags.
- Give every preview a stable address, and swap which preview a fixed address shows.
- Let previews share heavy or stateful services (Keycloak, databases) instead of running one each.
- Let one frontend talk to a backend from another preview.
- Manage all of it from the terminal, from any Claude session (MCP) and from the browser.
- Work for any project, not one codebase.

**Not goals:** Kubernetes, remote hosts, production, or replacing Docker Compose. Preview drives the project's own way of starting.

## 2. Where it sits

| Part | Owner | Notes |
|---|---|---|
| alm core: `serve`, `proxy` (ports 80/443, `.localhost` names, CA), MCP server, plugin manager | phuzle/alm | Preview uses it only by running `"$ALM_BIN" …` |
| `alm-preview`: commands, manifest, state, MCP tools, local API service | phuzle/alm-preview (this repo) | Go **(proposed)** |
| Browser extension | this repo, `extension/` | TypeScript, Chrome MV3 first **(proposed)** |

Rules from the plugin contract (alm `docs/plugins.md`):

- State lives in `$ALM_PLUGIN_HOME`. Never edit alm's files (`routes.json`, serve state); run alm's commands.
- Commands `preview` with alias `pv`. MCP tools appear as `alm_preview_<tool>`, each marked `read`, `write` or `run`.
- The extension's API is a plugin service. Services run on macOS (launchd) and Linux (systemd user service); not on Windows yet.
- What preview needs from alm core is asked of the alm session, not worked around (section 9).

## 3. Concepts

| Concept | Meaning |
|---|---|
| **Project** | A repo plus a manifest saying how to start it and what its services are. Named, e.g. `shop` |
| **Preview** | One running copy of a project from a folder (worktree, branch or PR checkout). ID `PROJECT/SLUG`, e.g. `shop/checkout` |
| **Service** | A named endpoint in a preview: `web`, `api`, `keycloak` |
| **Link** | A hostname pointing at a service, made with `alm proxy` |
| **Current** | The preview a project's fixed address (`shop.localhost`) shows. `pv use` changes it |
| **Shared service** (M2) | A service run by one preview and used by others |
| **Route rule** (M2) | A header, cookie or path rule that picks a target for one hostname. Lives in alm's proxy |

## 4. The manifest

Looked up in this order:

1. `.alm/preview.yml` in the checkout: for repos where the team agrees to keep it.
2. `$ALM_PLUGIN_HOME/projects/NAME.yml`, matched by git remote: for repos you don't own, or where the manifest shouldn't be committed.

`pv init` writes a first draft by reading the compose files: every `${VAR:-1234}` in a `ports:` entry becomes a service with `port_env` **(proposed)**.

```yaml
name: shop
match: [github.com/acme/shop]          # only for manifests kept in ALM_PLUGIN_HOME

start:
  compose: [docker-compose.yml]         # or: command: make up
  profiles: []
  env_file: .env                        # copied from the main checkout when missing
  ready: wait                           # compose --wait; or an HTTP check per service

isolate:                                # env vars that keep previews apart
  project: COMPOSE_PROJECT_NAME         # set to pv-shop-checkout
  image_tag: IMAGE_TAG                  # set to checkout

services:
  web:
    container_port: 8080
    port_env: WEB_PORT                  # set to 0: Docker picks a free host port
    public: true                        # gets the project's fixed address on `pv use`
  api:
    container_port: 8080
    port_env: API_PORT
  keycloak:
    container_port: 8080
    port_env: KEYCLOAK_PORT
    shareable: true                     # M2

env:                                    # extra env, with templates
  PUBLIC_URL: "{{url.web}}"             # https://checkout.shop.localhost
  OIDC_ISSUER: "{{url.keycloak}}/realms/shop"
```

Templates: `{{url.SERVICE}}`, `{{host.SERVICE}}`, `{{preview.slug}}`, `{{preview.id}}`, `{{project}}`. URLs come from hostnames, so they are known before anything starts.

**Why ports matter:** setting every `port_env` to 0 removes clashes, but apps that also put the port in a URL, CORS origin or redirect URI break. Those values must use `{{url.…}}` instead. `pv init` warns about `localhost:NNNN` strings it finds next to a `port_env` **(proposed)**.

### Trust

`start.command`, hooks (M2) and anything else that runs code come from the repo. Before the first run of a manifest, and whenever those entries change, preview shows them and asks. Approval is stored by manifest hash in `$ALM_PLUGIN_HOME/trust.json`. A PR from someone else is always asked about, even if an older version was approved. `--yes` skips the prompt only for an already-trusted hash.

## 5. Names and addresses

| Thing | Pattern | Example |
|---|---|---|
| Slug | worktree folder name, shortened and made DNS-safe; `--name` overrides | `checkout` |
| Compose project | `pv-PROJECT-SLUG` | `pv-shop-checkout` |
| Image tag | `SLUG` | `checkout` |
| Public service | `SLUG.PROJECT.localhost` | `https://checkout.shop.localhost` |
| Other services | `SERVICE.SLUG.PROJECT.localhost` | `https://api.checkout.shop.localhost` |
| Current | `PROJECT.localhost` | `https://shop.localhost` |

- **One hostname per preview is the default.** Each preview keeps its own cookies, logins, localStorage and service workers. Switching on one hostname (header routing, M2) is an option for shared-frontend cases, not the normal way.
- `pv use` points `PROJECT.localhost` at another preview. Because the hostname stays the same, logins on it carry over between previews. That's the tradeoff for a fixed address; the per-preview hostnames don't have it.
- Stable addresses, not stable ports. Links use `alm proxy --source=docker CONTAINER:PORT`, which finds the port again after a container is recreated.

## 6. M1: one preview per worktree

No alm changes needed.

### Commands

```
pv init                          # draft a manifest from the compose files
pv up [DIR] [--name S] [--no-build] [--profile P]
pv ls [--project P] [--json]     # id, folder, branch, commit, state, URLs, memory
pv status ID                     # services, health, links, ports
pv use ID                        # point PROJECT.localhost at ID
pv open ID [SERVICE]
pv logs ID [SERVICE] [-f]
pv stop ID | pv start ID         # keep containers and data
pv down ID [--volumes]           # remove containers, links; --volumes also data
pv gc                            # previews whose folder or branch is gone
pv doctor                        # docker reachable, alm proxy up, CA, manifest checks
```

### What `pv up` does

1. Find the checkout, project and manifest. Check trust (4).
2. Work out the slug, isolate vars, `port_env`s (all `0`) and templated env.
3. Copy `env_file` from the main checkout if this worktree has none.
4. Run the start: `docker compose -p pv-… up -d --wait` with the env, or the `command`.
5. Find each service's container, link its hostname with `alm proxy`, and record it all in state.
6. Print the URLs.

If any step fails, the links made so far are removed and the containers are left for `pv logs`.

### State

`$ALM_PLUGIN_HOME/state.json`: every preview it made, its folder, compose project, image tag, the links it created and the volumes it owns. **Preview only ever stops, removes or relinks what this file says it created.** Containers also get a label `alm.preview=ID` where the manifest allows an override file **(proposed)**.

### Deleting

`down --volumes` and `gc` first list exactly what goes (containers, volumes with sizes, links, images with the preview's tag) and ask. Nothing outside state is touched. Over MCP there is no prompt, so the tool needs a two-step call (below).

### MCP tools

| Tool | Access | Notes |
|---|---|---|
| `ls`, `status`, `logs` | read | |
| `use` | write | changes a proxy link |
| `up`, `stop`, `start` | run | runs the project's start; refused for an untrusted manifest |
| `down` | run | without volumes: removes containers and links. With volumes: first call returns the list and a token; a second call with that token deletes |
| `gc` | run | same two steps |

## 7. M2: shared services and routing

### Shared services

```
pv up --share keycloak=sso/main      # use sso/main's keycloak instead of starting one
pv share ls
```

- The provider's service joins a Docker network, `alm-pv-shared`, with an alias such as `keycloak.sso-main`.
- The consumer doesn't start its own copy, joins that network, and gets the `consume_env` the manifest declares.
- **Not starting its own copy is the hard part.** `depends_on: condition: service_healthy` fails when the service is scaled to 0. Options, to settle in experiment E2: a generated override that swaps the service for a small stub that reports healthy; compose profiles where the project uses them; or `docker compose up` with an explicit service list.
- **Backchannel instead of calling through the proxy.** Browsers reach the shared service at its public hostname, and containers reach it on `alm-pv-shared`. Keycloak supports this (`KC_HOSTNAME` for the issuer, `KC_HOSTNAME_BACKCHANNEL_DYNAMIC` for internal calls), so tokens name the public issuer while backends never leave the Docker network. This avoids the proxy's loopback-only rule.
- **Redirect URIs:** each consumer's hostname must be allowed by the provider. Hooks do it: `on_attach` / `on_detach` in the provider's manifest get the consumer's URLs as env and register or remove them (for Keycloak, through its admin API). A wildcard like `https://*.shop.localhost/*` is the simple fallback.

### Experiments before designing further

| | Prove | How |
|---|---|---|
| E1 | A browser signs in through a shared Keycloak, and a backend in another preview accepts the token | Two small compose apps, one Keycloak, Colima and Docker Desktop |
| E1a | Containers that must reach a `*.localhost` name can: resolution (some clients force `*.localhost` to loopback), reachability through the proxy, trust of `~/.config/alm/proxy/ca.pem` | Only if the backchannel isn't enough. If `.localhost` fails, try a `.test` ending |
| E2 | Skipping a service a consumer `depends_on` | The three options above |

### Route rules needed from alm's proxy

Sent to the alm session as a request; it designs them for alm core. They must be general, with nothing about previews in them.

| | Rule | Why |
|---|---|---|
| R1 | For hostname H, a request with header `NAME: VALUE` goes to target T; anything else goes to the default | Extension switches one tab's backend; a frontend's server-side proxy forwards the header |
| R2 | Same with a cookie `NAME=VALUE` | Clients that can't add headers; a choice that survives reloads |
| R3 | For hostname H, path prefix P goes to target T (prefix kept) | One frontend, two backends: `/api/notifications/*` from another preview |
| R4 | Add, replace and remove a group of links in one step, under a group name | A preview's links appear and go together; `pv use` swaps several at once |
| R5 | `alm proxy ls --json` shows rules and groups | So preview and the extension can display them |

Possibly later, only if E1a needs it: accepting connections from the Docker bridge for named hostnames.

### Wiring a frontend to another backend

```
pv wire shop/checkout web --api shop/payments            # restart with the other backend
pv route shop/checkout --path /api/pay --to shop/payments.api   # live, needs R3
```

`wire` sets the frontend's upstream env (declared in the manifest as `upstreams: {api: API_UPSTREAM}`) and recreates only that service. `route` needs no restart, but needs the frontend's traffic to go through the proxy, which is a manifest choice per project.

## 8. M3: browser extension

- **Local API:** a plugin service, `alm-preview serve-api`, on 127.0.0.1 at a random port, linked as `https://preview.localhost`. It wraps the same code as the CLI. Live updates over server-sent events.
- **Pairing:** `pv pair` prints a one-time code; the extension trades it for a token kept in extension storage. Every request needs the token, and the API checks `Origin` is the extension. Tokens can be listed and revoked with `pv pair ls|rm`.
- **Popup:** projects and previews with branch, commit, health and memory; start, stop, open, use, copy URL; last log lines.
- **Badge and banner:** the toolbar badge shows which preview the current tab is on, worked out from its hostname. An optional thin page banner shows `checkout · feat/checkout · a1b2c3`.
- **Per-tab backend (needs R1):** a `declarativeNetRequest` session rule scoped to the tab adds the routing header. Marked as for shared-frontend cases, with the cookie caveat from section 5.
- Destructive actions open a confirm in the popup with the same list as the CLI.
- Shipped as an unpacked extension first; Chrome Web Store later **(proposed)**. Firefox after Chrome.

## 9. M4: sleep, wake and data

- **Sleep:** previews idle for N hours (no proxied requests, judged from `alm proxy` logs or the API) are stopped. Default off **(proposed)**.
- **Wake without core changes:** a sleeping preview's hostnames are relinked to preview's own API service, which shows a "starting…" page, starts the preview, then relinks back.
- **Data seeding:** `pv up --data-from shop/main` copies the other preview's volumes before starting (`docker run --rm -v from:/from -v to:/to alpine cp -a`). Only volumes the manifest marks as copyable.
- **Snapshots** **(proposed, maybe later):** `pv snapshot` / `pv restore` for a preview's volumes.

## 10. Safety

- Only touch what state says preview created: containers, volumes, images, links.
- Show and ask before running repo code: `start.command`, hooks (4).
- List exactly what will be deleted, with sizes, and ask. Two-step over MCP.
- The local API: 127.0.0.1 only, pairing token, Origin check.
- Shared services: a consumer never gets another preview's secrets beyond the `consume_env` the provider declares.
- No details of any private codebase in this repo. Notes about real projects go in `notes/*.local.md`, which is ignored by git.

## 11. Platforms

macOS first (Colima, Docker Desktop, OrbStack), then Linux. Windows waits for alm services on Windows; the CLI may work there earlier. Uses the `docker` and `docker compose` CLIs rather than the Engine API **(proposed)**: simpler, and it matches how projects already start.

## 12. Repo and release

- `phuzle/alm-preview`, Go, GoReleaser with the archive names alm expects (`alm-preview_OS_ARCH.tar.gz` with `plugin.json`, plus `checksums.txt`).
- Public or private: Shivam decides (13).
- Tests: unit tests for manifest, templates, naming and state; an integration test that brings up a tiny two-service compose project, links it, swaps it and removes it, on macOS and Linux CI.

## 13. Decisions

Shivam approved the plan on 24 Dec 2026. Taken as approved with it:

- Go for the plugin, TypeScript for the extension.
- The manifest lives in the repo (`.alm/preview.yml`) by default; a local copy is the fallback.
- The hostname scheme in section 5, with `PROJECT.localhost` for the current preview.
- Sleep is off by default.

Still open:

1. Is `phuzle/alm-preview` public or private, and is it created now or once M1 works? Until then it is a local repo only.
2. When do R1–R5 go to the alm session as a request? Proposed: after E1, so the rules match what the experiment shows. The alm session has the draft for information and was asked not to start.

## 14. Order of work

1. Plan approved.
2. M1: manifest, `init`, `up`/`ls`/`status`/`use`/`open`/`logs`/`stop`/`start`/`down`/`gc`/`doctor`, MCP tools. Tried on a real project first (see `notes/`).
3. E1, E2 experiments, in parallel with M1 once its skeleton exists.
4. M2: shared services, hooks, `wire`; `route` once alm ships R1–R4.
5. M3: extension and local API.
6. M4: sleep, wake, data.
