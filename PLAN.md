# alm-preview plan

An alm plugin that runs one copy of a project's stack per worktree, branch or PR, gives each a readable address, and lets you switch, share and route between them from the CLI, MCP or a browser extension.

**Status (27 Dec 2026):** approved by Shivam. M1 is built and merged; experiments E1, E1a and E2 ran (results in `experiments/RESULTS.md`, folded into section 7). M2 is built and merged; what changed from this plan is under "M2 as built" in section 7. M3 (local API and Chrome extension) is built, tested in Chrome for Testing and merged; what changed, and the cache check (Chrome keeps the versions apart), are under "M3 as built" in section 8. M4 (seeding, sleep and wake) is built and merged; what changed is under "M4 as built" in section 9. Autosleep reads alm 0.13.0's per-link last use (R7) and was tested putting a preview to sleep by itself. Public at github.com/phuzle/alm-preview (MIT), released from tag v0.5.0. W1 (the dashboard at preview.localhost and the slim React popup, icon A) is built, merged and released as v0.7.0, on alm 0.14.0 (HTTP/2, R8); see the "as built" notes in section 15. What's left for later is in section 14.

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
- **A shared Keycloak (M2) shares the sign-in across all previews**, whatever their own hostnames: its session cookie lives on its one hostname. Usually that's wanted. Signing in as different users in two previews at once needs separate browser profiles.
- Stable addresses, not stable ports. Links use `alm proxy --source=docker CONTAINER:PORT`, which finds the port again after a container is recreated.

## 6. M1: one preview per worktree

**Built and merged (24 Dec 2026).** Beyond this section it also has `pv trust DIR`, a read-only `doctor` MCP tool, `--yes` on `down` and `gc`, a kept record after `down` without `--volumes`, manifest keys `compose_service`, `http_check`, `ready_timeout` and `labels`, and the nearest `.alm/preview.yml` above a folder wins. Known gaps: a manifest from someone else's PR isn't always asked about yet, trust doesn't cover the compose files' contents, and volume sizes take about 26 s to read.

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

**Built (24 Dec 2026)** on branch `claude/m2-1b1b6c`, needing alm 0.11.0; see "M2 as built" at the end of this section for what differs from the text below.

### Shared services

```
pv up --share keycloak=sso/main      # use sso/main's keycloak instead of starting one
pv share ls
```

- The provider's service joins a Docker network, `alm-pv-shared`, with an alias such as `keycloak.sso-main`.
- The consumer doesn't start its own copy, joins that network, and gets the `consume_env` the manifest declares.
- **Not starting its own copy: a generated override that replaces the service** (E2). Compose profiles fail ("depends on undefined service"), and an explicit service list still starts dependencies.
  - Default: a **forwarder stub** with the original service's name, healthy when the shared one is reachable, so the project's own `keycloak:8080` keeps working.
  - Option: an **inert healthy stub**, with every reference re-pointed through `consume_env`. Breaks config files that hard-code the service.
  - The override must `!reset` the replaced service's ports, volumes and environment, which needs Compose 2.24 or later. `pv doctor` checks the version.
- **Backchannel instead of calling through the proxy** (E1). Browsers reach the shared service at its public hostname, and containers reach it on `alm-pv-shared`. For Keycloak the provider needs all three of `KC_HOSTNAME` (the public issuer), `KC_HOSTNAME_BACKCHANNEL_DYNAMIC=true` (internal endpoints for internal callers) and `KC_PROXY_HEADERS=xforwarded`. Without the last, the public discovery lists `http://` endpoints, because the hop from alm's proxy is plain HTTP.
- **Consumers that only take an issuer URL** (E1a). Many OIDC libraries fetch discovery from the issuer itself. A manifest option, `public_names: true` per consuming service, makes the override add `extra_hosts: HOST:host-gateway` for the shared hostnames and mount alm's CA (`~/.config/alm/proxy/ca.pem`). Trust is runtime-specific, so the project names it with `ca_env` (e.g. `NODE_EXTRA_CA_CERTS`) or a bundle path. Without `extra_hosts`, Docker resolves `*.localhost` to the container itself.
- **Redirect URIs: hooks are the way.** `on_attach` / `on_detach` in the provider's manifest get the consumer's URLs as env and register or remove them (for Keycloak, through its admin API; E1 proved both). There is no safe wildcard: Keycloak only matches a wildcard at the end of a URI, so `https://*.shop.localhost/*` never matches. `https://*` works but allows any host; it is an explicit opt-in for a local Keycloak only, with a warning.
- **Re-attach on restart.** A provider recreated without a volume loses its registrations. State records every attachment, and preview re-runs `on_attach` for each consumer still attached whenever the provider is started or recreated. `pv down` of a consumer runs `on_detach`.
- Sharing is worth it: Keycloak took 5–6.5 minutes to become healthy and used about 520 MiB in E1.

### Experiments (done)

Ran 24 Dec 2026 on Colima only; details in `experiments/RESULTS.md`.

| | Proved | Result |
|---|---|---|
| E1 | Shared Keycloak: a browser signs in through one preview and another preview's backend accepts the token | Works with no alm change, over the backchannel |
| E1a | A container uses the public name `sso.localhost` itself | Works with `extra_hosts` to `host-gateway` and alm's CA. Colima's traffic reaches the proxy as loopback, so its loopback-only rule doesn't block it |
| E2 | Skipping a service a consumer `depends_on` | Only a replacing override works (above) |

Still to do: repeat E1a on Docker Desktop and OrbStack before deciding whether alm's proxy must accept connections from the Docker bridge; try curl and Go clients inside containers.

### Route rules needed from alm's proxy

Sent to the alm session as a request; it designs them for alm core. They must be general, with nothing about previews in them.

| | Rule | Why |
|---|---|---|
| R1 | For hostname H, a request with header `NAME: VALUE` goes to target T; anything else goes to the default | Extension switches one tab's backend; a frontend's server-side proxy forwards the header |
| R2 | Same with a cookie `NAME=VALUE` | Clients that can't add headers; a choice that survives reloads |
| R3 | For hostname H, path prefix P goes to target T (prefix kept) | One frontend, two backends: `/api/notifications/*` from another preview |
| R4 | Add, replace and remove a group of links in one step, under a group name | A preview's links appear and go together; `pv use` swaps several at once |
| R5 | `alm proxy ls --json` shows rules and groups | So preview and the extension can display them |

Also asked for, from the experiments:

| | Ask | Why |
|---|---|---|
| R6 | Document the forwarded headers the proxy sends (`X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-For`, the original `Host`) and keep them stable | Keycloak and most OIDC servers depend on them |
| R7 | An access log or a last-request time per link | M4's sleep needs to know when a preview was last used; `proxy.log` has errors only today. **Shipped in alm 0.13.0** as `lastRequest`, `openConnections` and `trackedSince` per link and rule; no access log |

None of these is needed for shared services: E1 used one hostname per preview. R1–R3 serve the shared-frontend and per-tab cases; R4 matters already, since a preview makes several links one at a time and a failure halfway leaves some behind.

Possibly later: accepting connections from the Docker bridge for named hostnames. Not needed on Colima; decide after testing Docker Desktop and OrbStack.

### Wiring a frontend to another backend

```
pv wire shop/checkout web --api shop/payments            # restart with the other backend
pv route shop/checkout --path /api/pay --to shop/payments.api   # live, needs R3
```

`wire` sets the frontend's upstream env (declared in the manifest as `upstreams: {api: API_UPSTREAM}`) and recreates only that service. `route` needs no restart, but needs the frontend's traffic to go through the proxy, which is a manifest choice per project.

### M2 as built

Tested on Colima with Compose 5.8.1 and alm 0.12.0: unit tests for the override, groups, shares, hooks and state; integration tests for a shared Keycloak with two consumer previews signing in (including re-attach after the provider is recreated, and `on_detach`), header/cookie/path rules with a WebSocket, `use` as one apply, taking over pre-group links, and `wire`. Keycloak became healthy in 11 s this time, on a quieter VM than E1's.

Changes from the text above, and why:

| | Plan said | Built | Why |
|---|---|---|---|
| 1 | `consume_env` "the manifest declares" (unclear which) | On the **consumer's** service, with templates `{{shared.url}}`, `{{shared.host}}`, `{{shared.alias}}`, `{{shared.port}}`, `{{shared.internal}}`, `{{shared.id}}` | Env var names are the consumer's; the provider hands over only addresses, which keeps "no secrets beyond what's declared" (section 10) |
| 2 | `--share keycloak=sso/main` | Also `SERVICE=ID.OTHER` for a provider service of another name; shares are remembered across `up`s; `--unshare SERVICE` | A plain `pv up` shouldn't silently go back to starting its own Keycloak |
| 3 | Forwarder or inert stub | Per consumer service `stub: forwarder\|inert`, plus `skip_with: [...]` for services only the replaced one needs (its database), which get inert stubs | Otherwise a shared Keycloak's own Postgres would still start |
| 4 | Forwarder stub | nginx stream proxy that resolves the alias through Docker's DNS on each connection | A fixed `proxy_pass` keeps the old address after the provider is recreated (E2 hadn't tried that); the test recreates it |
| 5 | — | A shared service's `{{url.SERVICE}}` names the provider; the consumer links no hostname of its own for it | So `OIDC_ISSUER: "{{url.keycloak}}/realms/x"` works unchanged whether shared or not |
| 6 | — | `alm-pv-shared` is created when missing, labelled, recorded, and removed when nothing uses it, only if preview created it | Cleanup rule |
| 7 | `public_names: true` per consuming service | As planned; `ca_env` is top-level; the CA is mounted at `/etc/alm-preview/ca.pem` | Covered by unit tests only, not yet by an integration test |
| 8 | Hooks in the provider's manifest | Top-level `hooks: {on_attach, on_detach}`, shell commands run on the host in the provider's checkout, 2-minute limit; env `PV_*` names the consumer, its URLs, the shared service and alm's CA. A failure is a warning recorded on the attachment (`share ls`). `pv start` of a provider waits for health before re-attaching | Hooks call the admin API on the public URL; a provider that's still starting would fail them |
| 9 | `wire` sets the upstream env | The target joins `alm-pv-shared` at once with `docker network connect` (no restart) and stays on it at its next `up`; the upstream becomes `http://ALIAS:PORT`; wires are remembered; `--api -` resets | Recreating the target as well would be slower and needlessly disruptive |
| 10 | `route --path … --to …` | Also `--header`, `--cookie`, `--service`, `--current` (the fixed address); `route ls`, `route rm RULE\|ID`. Rules live in the project's group `pv-PROJECT-current` even on a preview's own hostname (alm allows a group's rules on another group's link). A rule whose target or hostname is down waits in state; `down` removes rules on or to that preview | One place for every rule of a project, re-applied with `use` |
| 11 | — | The slug `current` is reserved | It's the project group's name |
| 12 | MCP tools for share, wire, route | `share_ls`, `routes` (read), `route`, `unroute` (write), `wire` (run), and `up` takes `share`/`unshare` (run) | Access matches what each changes |

alm was used only through its commands; nothing was missing from it for M2. Known gaps: `public_names` isn't covered by an integration test; E1a on Docker Desktop and OrbStack is still to do; a provider taken down leaves its consumers attached (their forwarders turn unhealthy until it's back, then they re-attach); `wire` always gives `http://ALIAS:PORT`, with no path or scheme option; a provider's hooks are shared by all its shareable services (the env says which one).

## 8. M3: browser extension

- **Local API:** a plugin service, `alm-preview serve-api`, on 127.0.0.1 at a random port, linked as `https://preview.localhost`. It wraps the same code as the CLI. Live updates over server-sent events.
- **Pairing:** `pv pair` prints a one-time code; the extension trades it for a token kept in extension storage. Every request needs the token, and the API checks `Origin` is the extension. Tokens can be listed and revoked with `pv pair ls|rm`.
- **Popup:** projects and previews with branch, commit, health and memory; start, stop, open, use, copy URL; last log lines.
- **Badge and banner:** the toolbar badge shows which preview the current tab is on, worked out from its hostname. An optional thin page banner shows `checkout · feat/checkout · a1b2c3`.
- **Per-tab backend (needs R1):** a `declarativeNetRequest` session rule scoped to the tab adds the routing header. Marked as for shared-frontend cases, with the cookie caveat from section 5.
- **Check early:** load the same URL in two tabs with different header values and confirm neither gets the other's cached files. The proxy sends `Vary`, but whether Chrome's cache honours a header added by `declarativeNetRequest` is untested. Report the result to the alm session.
- Destructive actions open a confirm in the popup with the same list as the CLI.
- Shipped as an unpacked extension first; Chrome Web Store later **(proposed)**. Firefox after Chrome.

### M3 as built

Tested with Go unit tests (pairing; the API's Host and Origin checks, preflight, tokens, pairing, actions, two-step remove, event stream; `down` with `TwoStep`) and extension unit tests (state, badge, rule building and reconcile, SSE parsing, the API client). Against the running service through `https://preview.localhost`, with two `examples/hello` previews and a header rule: the Origin check, listing with memory, logs, the first step of a remove (exact list, nothing deleted) and the event stream through alm's proxy.

In a browser: Chrome for Testing 156 (Playwright's build, `--headless=new`, a fresh profile) with `extension/dist` loaded, driven by Playwright. It paired through the popup with a code from `alm pv pair`; the popup listed both previews with memory; the badge showed `a` and `b` per tab; the banner appeared; Logs, Stop, Start, Use and Copy URL worked; Remove listed exactly what `pv down` would (containers, links, the rule on it, and with the box ticked its volume), hid its button while it re-listed, and then removed hello/b and its volume; Unpair revoked the token. alm's CA was trusted without any certificate flags.

**Cache check (25 Dec 2026): Chrome keeps the versions apart.** `examples/hello` serves `/cache-check.html` (`no-store`), which loads `/cache-check.js` (`public, max-age=600`); each says which preview served it. A route rule on `a.hello.localhost` sends `X-Preview: b` to hello/b, and the proxy answers with `Vary: X-Preview`. Tab B's header came from the extension's session rule. Plain tab first: A fetched a's script; B, once its header was set, got b's script (refetched, per b's access log); A then refetched a's, not b's copy, and its next load came from cache as a. Header tab first, with the cache cleared: B fetched b, A fetched a, B again got b. No tab ever got the other backend's file, so `Vary` works for a header added by `declarativeNetRequest`, and alm needs no change. The cost: Chrome keeps one entry per URL, so switching backends causes refetches. Sent to the alm session.

Changes from the text above, and why:

| | Plan said | Built | Why |
|---|---|---|---|
| 1 | "checks `Origin` is the extension" | The extension's ID is fixed by a public key in its manifest (`ocibkcmekoflmdfahcmmldnhlhpbpejn`); the API allows that origin plus any in `ALM_PREVIEW_ORIGINS`. Requests also need `Host: preview.localhost` (or loopback on its own port) | An unpacked extension otherwise gets a different ID per folder; the Host check stops DNS rebinding |
| 2 | Token kept in extension storage | Stored at rest only as a sha256 hash, bound to the origin it paired from; codes are `XXXX-XXXX`, work once, for five minutes, and five wrong codes void all waiting codes | A leaked `pairing.json` gives nothing usable; guessing a code is not practical |
| 3 | Every request needs the token | Except `GET /api/health` (Origin still needed) and `POST /api/pair` | The popup has to tell "not running" from "not paired" before it has a token |
| 4 | Destructive actions confirm with the same list | Remove is always two-step in the API, even without volumes (`DownOptions.TwoStep`): the first call returns the list and a token, the second deletes exactly that | A click in a popup is easier to make by mistake than typing `down` |
| 5 | Per-tab header from `route` rules | The popup also adds a rule: "Add" creates `X-Preview: SLUG` on the tab's host through the API, then sets the tab's header | Otherwise the switch would be empty until someone ran `pv route` |
| 6 | Server-sent events | Read with `fetch` streaming, not `EventSource`; memory is left out of live updates (fetched on open and Refresh) | `EventSource` can't send the `Authorization` header; `docker stats` every few seconds is too heavy |
| 7 | — | No MCP tool for pairing | Pairing grants a browser full control; it should need someone at the terminal |
| 8 | Linked as `preview.localhost` | In its own alm group `preview-api`, removed when the service stops, with `api.json` (port, pid) in the plugin's home | Same group rules as previews; nothing stale after a stop |
| 9 | — | A project named `preview` would collide with `preview.localhost` | Not enforced yet; noted for M4 |
| 10 | — | `version` reads `dev` unless built with ldflags (GoReleaser sets it) | `make link` doesn't set it |
| 11 | Every request needs the extension's `Origin` | A GET with no `Origin` and `Sec-Fetch-Site: none` is let through too (still needing a token, except health); for it, a token of any paired origin counts | Found in the browser test: Chrome sends no `Origin` on an extension's GETs to hosts in its `host_permissions` (POSTs have it). A page's fetch always has an `Origin` or a `same-site`/`cross-site` `Sec-Fetch-Site`, and a page's plain GETs can't set `Authorization` |

alm was used only through its commands (`plugin.json` `services`, `alm proxy apply`/`rm --group`); nothing was missing from it for M3.

## 9. M4: sleep, wake and data

- **Sleep:** previews idle for N hours (no proxied requests, judged from alm proxy's per-link last-request time, R7, or the API) are stopped. Default off **(proposed)**.
- **Wake without core changes:** a sleeping preview's hostnames are relinked to preview's own API service, which shows a "starting…" page, starts the preview, then relinks back.
- **Data seeding:** `pv up --data-from shop/main` copies the other preview's volumes before starting (`docker run --rm -v from:/from -v to:/to alpine cp -a`). Only volumes the manifest marks as copyable.
- **Snapshots** **(proposed, maybe later):** `pv snapshot` / `pv restore` for a preview's volumes.

### M4 as built

**Built (25 Dec 2026)** on branch `claude/m4-e0e224`, with alm 0.12.0 (still needing only 0.11.0). Tested with unit tests (copyable volumes and their trust hash; sleeping previews' entries in both groups; which preview a request on a hostname wakes, rules included; idle verdicts; the config; the starting page, one wake per preview, a failure and its retry, the sleep and wake actions) and an integration test on `examples/hello` against Docker and alm's real proxy, with its own API service on a scratch home: seeding refused while the source runs, then `--stop-source` (the source back up, the copy independent of it), refused into existing data; sleep refused with no API; sleep, the starting page on the preview's own hostname, the preview answering and its links back on its containers; the API restarted on another port and both groups moved to it; waking through the project's fixed address; autosleep off by default and "unknown" with a setting. `make extension` passes.

Changes from the text above, and why:

| | Plan said | Built | Why |
|---|---|---|---|
| 1 | "volumes the manifest marks as copyable" | Top-level `volumes: {KEY: {copy: true}}`, by the compose volume key; validated; part of the trust hash only when one is copyable | Leaves room for other per-volume options (snapshots); keeps older approvals valid |
| 2 | Copy "before starting" | `docker compose up --no-start` creates the containers and volumes, then the copy (`alpine:3`, `cp -a`, source read-only, `--network none`), then the normal `up` | Compose names and labels the volumes itself, so nothing pretends to be compose's; refused for `start.command` |
| 3 | — | Only into volumes this `up` creates, only within one project; a missing source volume starts empty with a note | Never overwrites or merges data; another project's keys mean something else |
| 4 | — | A running source is refused unless `--stop-source` (stop for the copy, start again) or `--live-copy`; the result says which and whether the copy is consistent | A database copied while writing may not open; the caller decides between an outage and a risk |
| 5 | Seeding over MCP and the API | MCP `up` takes `data_from`, `stop_source`, `live_copy`; not in the local API | The API has no `up` |
| 6 | Relink to the API | A new status, `sleeping`. The preview's group, and the project's fixed address and rules whose target sleeps, point at the API's port (`source: port`); the API matches a request to a preview by hostname, then by rule as alm does (longest path, header, cookie) | Rules and the fixed address lead to a sleeping preview too |
| 7 | "starting…" page | 503 with `Retry-After` and a two-second refresh (plain text for non-HTML requests), shown until the preview's containers are healthy and its ports take connections, then both groups re-applied; a failure is shown for 30 s, then retried; one wake per preview at a time | The reload after relinking reaches the app, not a half-started one |
| 8 | — | `pv sleep`, `pv wake` (and `start` wakes), CLI, MCP and API actions; the popup has Sleep and Wake and a blue dot | Same reach as stop/start |
| 9 | — | Sleep is refused when the API isn't running, and for providers with consumers or wire targets | Nothing would wake them: those requests don't pass their hostnames |
| 10 | — | The API re-points sleeping previews at its new port when it starts | Its port is random each run |
| 11 | Idle from R7 "or the API" | An `Activity` interface (last request per hostname); unknown is never idle; until R7 the only implementation knows nothing, so autosleep never acts. Idle counts the preview's hostnames, the fixed address while current and rule hostnames leading to it, from its last start or wake at the earliest | R7 isn't in alm yet; the API only sees sleeping previews' traffic |
| 12 | "Default off", per project or globally | `$ALM_PLUGIN_HOME/config.json`, set with `pv autosleep [--project P] AFTER\|off\|default`; a minute at least; checked every minute; MCP `autosleep` only reads | It's the user's preference, not the repository's, so not in the manifest |
| 13 | Snapshots, maybe | Not built | Optional; left for later |

alm was used only through its commands; nothing new was needed from it except R7. R7 shipped in alm 0.13.0 (25 Dec 2026): `ProxyActivity` reads `lastRequest`, `openConnections` and `trackedSince` per link and rule from `alm proxy ls --json` and reports, per hostname, the latest of max(`lastRequest`, `trackedSince`), or now while `openConnections` > 0; it's the default, and `"alm"` in `plugin.json` is 0.13.0. The integration test now sets autosleep to a minute (the API's check every 5 s via `ALM_PREVIEW_SLEEP_EVERY`, for tests) and waits for the preview to sleep by itself, its links to move to the API, and a request to wake it. Known gaps: Both of the ALM session's design rules already hold: a provider stays awake while any consumer exists (stricter than "while any consumer is awake", so a waking consumer never finds its provider asleep), and waking checks containers and ports, never a hostname; anyone who can reach a sleeping preview's address can wake it (as they could use it awake); a request that reaches the API while the preview is up but its link hasn't moved back yet gets the page for up to a minute after waking; the popup's Sleep and Wake weren't clicked in a browser (unit-tested and built only); a project named `preview` still collides with `preview.localhost` (M3 note 9).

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

1. ~~Public or private?~~ Public, MIT, at github.com/phuzle/alm-preview (25 Dec 2026), after checking that no commit names a company or private codebase. Keep it that way: notes about real projects stay in `notes/*.local.md`.
2. ~~When do the proxy asks go to the alm session?~~ R1–R6 shipped in alm 0.11.0 (24 Dec 2026): `--if-header`, `--if-cookie`, `host/path` rules, `alm proxy apply GROUP` with per-name `--take=HOST`, `alm proxy ls --group NAME --json`, and the documented forwarded headers. Set `"alm": "0.11.0"` in plugin.json when first using them. R7 goes with M4.

## 14. Order of work

1. Plan approved.
2. ~~M1~~: built and merged. Next for it: try it on a real project (see `notes/`).
3. ~~E1, E1a, E2~~: done on Colima. E1a on Docker Desktop and OrbStack still to do.
4. ~~M2~~: built and merged (shared services with the replacing override, backchannel, `public_names`, hooks with re-attach, `wire`, `route`, links in alm groups).
5. ~~M3~~: local API, pairing and the Chrome extension, built, tested and merged (cache check done: no mixing).
6. ~~M4~~: sleep, wake and seeding built and merged; autosleep on alm 0.13.0's last-use times (R7).
7. ~~Release~~: public repo, CI (Linux gates pull requests; macOS runs on main and releases), GoReleaser release with the extension zip, plugin installed from the release.
8. ~~Extension install~~ (v0.6.0): unlisted Chrome Web Store item `ljcdbmhjjdimgnpdkfaaehmmomlnkdee` (first version uploaded by hand), `alm pv extension install` into a chosen profile of Chrome, Chromium, Brave or Edge, `--unpacked` into a folder the plugin refreshes on updates (`__setup`), and the extension reloading itself when that folder is newer. Releases carry `alm-preview-webstore.zip`.
9. ~~W1~~ (v0.7.0): the dashboard at `https://preview.localhost` (signed in with `alm pv dashboard`): previews, the preview page with live logs, remove (data kept by default), shared services, Activity (long actions run in the service), Settings (Light / Dark / System, banner, autosleep default, shortcuts, paired browsers); the slim popup in React with dashboard-tab reuse; icon A. Requires alm 0.14.0.

Left for later, on purpose:

- **Snapshots** (`pv snapshot` / `pv restore`): not built.
- **Docker Desktop and OrbStack:** only Colima was tested (E1a and the integration tests).
- **The first real-project run:** everything was tested on `examples/`; trying a real project's stack is next (private notes in `notes/`).
- **Linux:** built and unit-tested in CI; the integration tests and the services ran on macOS only.
- **Self-update of the unpacked build, in regular Chrome:** the version check is unit-tested and `__setup` refreshes the folder, but in Chrome for Testing an extension loaded by `--load-extension` or `Extensions.loadUnpacked` disappears on `chrome.runtime.reload()` (even with no change on disk), so the reload itself is unchecked. Load unpacked in regular Chrome treats it as the Reload button; confirm on the first update after v0.6.0.
- **Publishing to the store from releases:** the release workflow's `webstore` job is ready but skipped until the `CWS_*` variables and secrets are set.

## 15. W1: web app at preview.localhost and the slim popup

Mockups (approved): https://claude.ai/artifact/1QWBfxi3Z2BsxB27FT92di, the "v2" row. Icon: direction A, stacked previews.

**Split.** The popup keeps what belongs to the tab: which preview answers it, its backend switch (with each backend's state, and "wakes it, about N s"), one line when the tab's preview fails, a short list (this tab's project first, failing first) with one Sleep/Wake button, and "Open dashboard". Everything you read, compare or confirm moves to the web app: detail, logs, services, restart, stop, remove, shared services, activity, settings.

**Pages.** Previews (home), one preview with tabs Overview / Logs / Settings, Shared services (who uses each, what breaks if it sleeps), Activity (long actions run in the service and show here), Settings (theme Light / Dark / System, banner, autosleep default, shortcuts on/off, paired browsers). Every page, tab, log service and filter has an address (`/p/shop/checkout/logs?svc=api&q=…&errors=1`), so the popup, banner and CLI link straight to it. The popup reuses an open dashboard tab (`chrome.tabs.query`, then `tabs.update` and `windows.update`) unless a dialog is open or something is typed there.

**Stack** (as ferrybox, generated fresh: ferrybox is AGPL, this repo is MIT, so no code is copied without the owner's OK): bun, Vite, React 19, TypeScript, Tailwind 4 (theme in CSS), shadcn (`radix-nova`, neutral, CSS variables), lucide-react, sonner, Geist from fontsource (in the build, works offline and under the CSP), TanStack Query keyed by API path, a small router, pages loaded lazily, eslint with `react-refresh/only-export-components` on and contexts in their own files, prettier. Logic tested with `bun test`; pages checked in a browser against a mock API with the rare states (failing, asleep, API gone, Docker unknown) from day one. API types generated from the Go structs.

- `web/` workspace with two Vite entries: the app and the extension popup (React too, sharing the API client, types, theme and components). The page banner stays plain DOM in a shadow root with its own small CSS. The popup can't read the app's localStorage, so the theme choice is kept in the API's settings and both read it.
- Built into `web/dist/app` (git-ignored), embedded with `go:embed`; a committed `web/dist/README.md` keeps it compiling without a build, and the server then shows how to build it. A test, required in CI and release, fails when the embed is empty.
- Serving: `assets/*` immutable for a year, `index.html` no-cache, extension-less unknown paths get `index.html`, a missing asset is a real 404. CSP: everything `'self'`, no inline scripts (theme set by a small `/theme.js` in `<head>`, so no flash), `frame-ancestors 'none'`, inline styles allowed for Radix.
- Dev: Vite proxies `/api` to the service.

**Live status.** One `EventSource` for the app; events only say what is out of date (kind → API paths), the page refetches; a ping every 25 s, and after a reconnect everything on screen is refetched. When Docker or the API doesn't answer, states read "not known"; a coloured dot always has a word next to it (except running). Logs: one `fetch` stream per open page, all services of a preview in one stream with coloured names (optionally the backend this tab uses), follow that pauses on scroll-up with "jump to newest", search, errors only (guessed from words, not from stderr; "0 errors" isn't one), last 500 lines first and at most 2,000 kept, reconnect from the last line's time with a visible note where lines were skipped, streaming only while the page is visible.

**Security.** Previews are on `.localhost` too, so any previewed app is a page that can call this API.
- Host and Origin matched exactly (already so in `guard`); the app's own origin `https://preview.localhost` is added.
- The app signs in with a session cookie: `alm pv open` (or `alm pv dashboard`) prints and opens a one-time link that sets a host-only `HttpOnly; Secure; SameSite=Strict` cookie, no `Domain`. Every route that changes something needs the session (or the extension's bearer token) and a matching Origin.
- Pairing the extension: the code is shown in the app (or by `alm pv pair`) and typed in the popup.
- Log lines, branch, container and service names are untrusted text: rendered as text, never as HTML.

**Needs from alm (R8), shipped in 0.14.0.** `alm proxy` 0.13.0 answered over HTTP/1.1 only, and browsers allow about 6 HTTP/1.1 connections per address across all tabs, so the event stream plus a few log streams would have used them up. alm 0.14.0 speaks HTTP/2 to the browser (`nextHopProtocol` for `https://preview.localhost` is `h2`) and passes streams through unbuffered; `plugin.json` requires it. Still: close streams while the tab is hidden (an open one counts as an open connection, holds back alm's switch to a new version and reads as "in use"), and never set `Content-Length` on a streamed answer (alm buffers those).

**Order.** W1a preview page with logs (plus the shell: sidebar, theme, session, mock API, embed); W1b slim popup linking to it, with dashboard-tab reuse; W1c remove (list of exactly what goes; "also delete its data" off by default; the button says what it does) and shared services; W1d Activity and Settings; then icons (A) at 16/32/48/128 and the store image.

**W1a as built (27 Dec 2026).**
- `web/`: bun, Vite 8, React 19, TypeScript 6 (typescript-eslint doesn't support 7 yet), Tailwind 4, shadcn `radix-nova` neutral with the mockup's dark colours in `src/index.css`, Geist and Geist Mono from fontsource, TanStack Query keyed by API path, a small own router (`src/lib/routes.ts`, `components/app/router.tsx`), pages loaded lazily. One Vite input (`index.html`) in `vite.config.ts`; W1b adds the popup as a second input and reuses `src/lib` (API client `api.ts`, generated `api-types.ts`, `states.ts`, `theme-context.ts`, `query.ts`) and `src/components`. Contexts and hooks are in `src/lib`, components in `src/components`, so `react-refresh/only-export-components` holds. Logic is tested with `bun test src` (log buffer, error guess, grouping, states, routes).
- Types: `go generate ./internal/api` runs `internal/api/tsgen`, which writes `web/src/lib/api-types.ts` from the Go structs by reflection; a test fails while it's out of date.
- Embed: `web/embed.go` embeds `web/dist` (`web/dist/README.md` committed, `web/dist/app` ignored). `ALM_PREVIEW_REQUIRE_WEB=1` makes `web`'s test fail without a build; CI, `scripts/web-build.sh` and goreleaser's hooks build it first. `make build` builds it when bun is installed. A program without it answers pages with how to build it (503); the API works either way.
- Serving (`internal/api/app.go`): everything outside `/api/` is the app, Host checked as before. `assets/*` `public, max-age=31536000, immutable`; other files and `index.html` `no-cache`; an unknown path with no extension gets `index.html`; a missing file or asset is a 404. CSP as planned plus `base-uri 'none'`, `object-src 'none'`, `form-action 'self'`; also `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, COOP. `/theme.js` is made by the server from `settings.json`, so the theme is set before the first paint without inline script.
- Sign-in: `alm pv open` already opens a preview's service, so the command is `alm pv dashboard [PAGE]` (alias `ui`); `alm pv open /PAGE` (an argument starting with `/`) does the same. It writes a one-time secret (2 min) to `sessions.json` (hashes only, like pairing) and opens `https://preview.localhost/login?t=…&next=PAGE`. `/login` trades it for a session (30 days from last use), sets `pv_session` (host-only, `Path=/`, HttpOnly, Secure, SameSite=Strict) and redirects (303) to `next`, which must be a path on this site. An old link in a signed-in browser just goes on. `authed` takes the bearer token as before, or the cookie: reads need `Sec-Fetch-Site: same-origin` (the guard now lets same-origin GETs with no Origin through), changes need `Origin: https://preview.localhost` exactly; the cookie with an extension's Origin is refused, and an extension token with the app's Origin too. `GET /api/session`, `POST /api/logout` (app Origin only). The page itself loads without a session and shows "run `alm pv dashboard`" when `/api/session` is 401: Strict cookies may not come with a navigation from the popup, but always with the page's own fetches.
- New API: `GET/PUT /api/settings` (`{"theme"}`), `GET /api/app/events` (the hub's new app subscribers get `event: stale` with `{kind, paths}` computed by diffing snapshots: the list, each changed preview's path, `/api/routes`; `kind: error` once when a read fails; settings changes too; `event: ping` every 25 s; `retry: 3000`), `GET /api/previews/{p}/{s}/logs/stream?tail=&since=&follow=` (NDJSON lines `{s, t, m}` from `docker compose logs --timestamps -f`, service names mapped to the manifest's; `{k:"ping"}` every 25 s, `{k:"end"}` when every container stopped, `{k:"error"}`; tail 500 by default, at most 2,000).
- Pages: Previews (grouped by project, failing first, filter chips `?f=`, search `?q=` focused with `/`, "Not known" on every card plus a banner when Docker or the API doesn't answer), preview page `/p/{project}/{slug}[/logs|/settings]` with Open, Sleep/Wake, Stop/Start (toasts; Remove is W1c). Logs as planned: `?svc=a,b&q=&errors=1`, follow pauses on scroll-up, "Jump to newest", Space pauses, Download, notes on reconnect and after the tab was hidden; a stopped preview's stream retries with back-off and adds no note. The app's EventSource and the log stream close while the tab is hidden. Shared services, Activity and Settings are placeholders (Settings has the theme); the sidebar's memory and disk meters read "not measured".
- Mock: `bun run dev:mock` (`web/mock/server.ts`, a Vite plugin, never built): failing, unhealthy, asleep, waking, stopped and failed-start previews; `/__mock?s=docker-unknown|api-gone|signed-out|normal`. `bun run dev` proxies `/api`, `/login` and `/theme.js` to `https://preview.localhost` (or `ALM_PREVIEW_API`) and rewrites Origin.
- Checked in the built-in browser against the mock (all scenarios, light and dark) and against this build's API on a scratch home with `examples/hello` running: sign-in link, embedded app, merged live logs, stale events after `pv stop`/`start`, session kept across an API restart.
- Notes for W1b–W1d: the popup reads the theme from `/api/settings` with its token (settings PUT works with a token too, and sends `stale` to the app); the stale paths are API paths, so the popup can key its queries the same way; `node_modules` of `web/` holds a Go package (flatted), which `go vet ./...` and `go test ./...` visit harmlessly.

**W1b as built (27 Dec 2026).**
- The popup is a React page of `web/`: `web/popup.html` and `src/popup/`, built by `web/vite.popup.config.ts` (`bun run build:popup`) straight into `extension/dist` (relative paths, `popup-assets/`, no inline script: the last known theme is set before the first paint by `popup-public/popup-theme.js` from the popup's own localStorage). `extension/build.mjs` bundles the service worker and banner with esbuild and runs the popup's build (bun); `make extension`, `scripts/extension-zip.sh` and CI install `web/` first. The banner stays plain DOM in a shadow root. Version 0.7.0 (manifest, package, plugin.json); the manifest gains `scripting` (no new warning: the host permissions already cover `*.localhost`).
- Shared code: the popup uses `src/lib` (API client, generated types, `states.ts`, `query.ts`, `applyTheme`) and `components/app/state.tsx`, `components/ui/button.tsx`. `api.ts` gained `apiOptions` (`base`, `token`): the app leaves it alone (same origin, cookie); the popup sets `https://preview.localhost` and its bearer token. Live updates come from `/api/events` (a snapshot per change, read with fetch) into the `/api/previews` query; the theme from `/api/settings`, falling back to the system.
- Contents as planned: header with icon A and Live / Connecting / Service not answering / Not paired; "This tab" (host, which preview answers, the backend switch: own preview first, then previews with a header rule, then the project's others, working ones first; a segmented control up to 3, a list with search from the 4th; each with its state; a sleeping one says "wakes it, about N s", N being how long it took last time this browser woke it, or the median of others); one line with Wake or View logs when the answering preview is asleep or failing; a short list of 6 grouped by project (this tab's project first, then projects with a failing preview), failing first inside, one Sleep / Wake / Start button, a word for every state but running; "All N previews"; "Open dashboard" (to the tab's preview page when it is one). A ⋯ menu keeps the page-banner switch and Unpair. Pairing: the code is typed in the popup (formatted as XXXX-XXXX as you type), from `alm pv pair` or the dashboard.
- Dashboard links: the popup asks the service worker (`open-dashboard`), which queries `https://preview.localhost/*` tabs, checks each with `chrome.scripting` (`extension/src/lib/dashboard.ts` `pageBusy`: an open `[role=dialog]`/`[role=alertdialog]`/`dialog[open]`, any `[data-unsaved]`, or text in a field that its URL doesn't keep), reuses the focused window's, else the last used one (`tabs.update` + `windows.update({focused})`), else opens a new tab. No app change was needed; a page can opt in with `data-unsaved`.
- Logic tested: `web/src/popup/logic.test.ts` (backend choice and order, segmented vs list, search, wake note, short-list order and words, the problem line, code format) and `extension/test/dashboard.test.ts` (tab reuse, exact addresses). W1a's mock gained `/api/events`, `/api/pair`, `/api/health` and `POST /api/routes`; the popup can be pointed at it with `chrome.storage.local.apiBase` (testing only).
- Checked in Chrome for Testing (Playwright, `--headless=new`, unpacked) against the mock: pairing by typing, list on a non-preview tab, segmented and searchable switches, picking a failing backend (rule added, header set, View logs), dashboard-tab reuse at the exact address, a tab with a dialog or typed text left alone, dark theme from settings. Against the installed service (0.6.0, no previews): pairing with a real `alm pv pair` code, live list, unpair.
- Left: the dashboard's Settings doesn't show a pairing code yet (W1d; `alm pv pair` does); the store screenshots (`scripts/store-shots.cjs`) are still the old popup's until they are taken again with the store image.

**W1c as built (27 Dec 2026).**
- Remove, in the web app only: `Remove…` on the preview page (and in its Settings tab) opens `/p/{project}/{slug}/remove`, laid out as the mockup's card. It lists exactly what goes: containers, addresses, route rules, hooks it runs (`on_detach`), and with "Also delete its data" (off by default) its volumes and images with Docker's sizes; without it they show as "kept" with their sizes. What else it affects (previews using its shared services, wires to it) shows as a warning. The button says what it does ("Remove 3 containers, keep data", "Remove 3 containers and delete 2.0 GB"; "delete 2 volumes" when Docker gave no sizes, never a wrong total).
- API: `GET /api/previews/{p}/{s}/remove?data=1` is the dry run (`preview.PlanRemove`, built on `planDown`, the code `pv down` runs) with `items`, `kept`, `bytes`, `warnings` and `hash` (`Digest`, sizes left out). `POST …/remove {data, hash}` checks the list at once (`CheckRemove`; 409 when anything listed changed, so nothing runs) and then runs it as a long action (202 `{action}`); the run (`RunRemove` → `Down` with the new `DownOptions.Digest`) checks again, so the list and the removal can't drift. Worktree and code are never touched. Both need the web app's session: the extension's token is refused (403), and the run needs `Origin: https://preview.localhost` like every change.
- Long actions: `LongRunner` in `internal/api/long.go` (`Run(kind, target, title, fn) id`, `Server.Long`). **Until W1d's activity log is merged** it is a small in-memory runner (`memRunner`, last 50) read at `GET /api/long/{id}`; the web app follows an action with `src/lib/use-long.ts`. At the merge: make W1d's log implement `LongRunner`, set `s.Long` in `New`, delete `memRunner` and the `/api/long/{id}` route, and point `use-long.ts` at the log's entry. Kinds: `remove`, `shared-sleep`, `shared-wake`, `shared-restart`.
- Shared services page `/shared`: each shareable service (`preview.SharedServices`, M2's shares) with its state, the provider preview's state, the previews using it (with their state, stub and a failed `on_attach`), previews wired to its provider, what breaks if it sleeps or stops (one line per running user), and why it can't sleep (M4's `whyAwake`). A service a preview takes from another isn't listed as one it offers. Actions as long actions, each behind a confirm that names the previews affected: Restart (`RestartShared`: `docker compose restart SERVICE`, wait for health, re-run `on_attach` for its users), Sleep and Wake (of the whole provider preview, said so in the confirm; a refused sleep is a 409 at once and the button is disabled with the reason written next to it). `GET /api/shared`, `POST /api/shared/{p}/{s}/{service}/{sleep|wake|restart}`, web app session only. The sidebar's count is now `/api/shared`'s length; the shell reads it again whenever `/api/previews` is refetched (the event stream names no `/api/shared`).
- States always have a word: "not known" (from the Go side when Docker doesn't answer, and `classify("not known")`), untrusted text (hook errors, names, API errors) rendered as text. Mock: shared services with a failed `on_attach`, a removed user, an unhealthy and an asleep provider; `/__mock?s=plan-changed` (409) and `remove-fails` (the long action fails); `docker-unknown` makes every shared state "not known" and the plan unknown.
- Tests: Go, with a fake `docker` and `alm` on PATH (`internal/preview/remove_test.go`): the run removes exactly the planned list, data kept by default (no `--volumes`, no `volume rm`, record kept as "down"), with data the volume and image go, a keep-data hash can't delete data, a changed container list is refused before anything runs, shared services' breaks and "not known". API (`internal/api/remove_test.go`): plan and run need the session, the app's Origin, refuse the extension's token and previews' pages, 400 without a hash, 409 on a changed list, 202 and the action done; shared list, restart, refused sleep (409). `bun test`: the button's words, sizes, grouping, kept line, shared states, actions and confirm text.
- Checked in the built-in browser against the mock (every scenario above, light and dark) and against this build's API on a scratch home with two throwaway `examples/hello` previews, one sharing the other's `api`: the shared page (which found the "taken service listed as offered" bug, fixed), a real restart of only the shared container, the confirm naming the user, a real removal with data of the user (containers, link, volume gone, `on_detach` run, worktree and commit untouched), a real 409 after a container appeared between list and click, and a removal with data kept ("down (data kept)"). Then both were removed with `pv down --volumes`.
- shadcn's `checkbox` from the registry styled `data-checked:`, which radix-ui doesn't set (it sets `data-state`); changed to `data-[state=checked]:`. Its CLI also wrote `import { cn } from "cn"` (and added an npm package `cn`); fixed to `@/lib/utils` and the package removed.
- Known gaps: `planDown` lists every container carrying the compose project label, but `compose down` removes only those compose knows, so a container added by hand with the label is listed and stays (found with the 409 check above; it predates W1c and the CLI shares it). `SharedPage` in `pages/placeholders.tsx` is unused now (left so W1d's edits there merge cleanly; delete at the merge). `api.TestAppEvents` fails under `-race` on W1a's base already.

**W1d as built (27 Dec 2026).**
- Activity log (`internal/api/activity.go`), in memory for the service's life, the last `MaxActivity` (200) entries; running ones are never dropped. An entry (`Activity`): `id`, `kind` (`start`, `stop`, `restart`, `sleep`, `wake`, `use`, `remove`, `shared`, `shared-sleep`, `shared-wake`, `shared-restart`, or another short word), `title` (optional), `target` (a preview's ID or a shared service's name), `who` (`app` with the session cookie, `extension` with a token, `cli`, `service` for autosleep and a request waking a preview), `started`, `finished`, `outcome` (`running`, `ok`, `failed`), `progress` (the latest line while running), `message`, `error` (first line, at most 300 characters). Every start, progress line (at most every 0.5 s) and finish sends the app `stale` `{kind: "activity", paths: ["/api/activity", "/api/activity/{id}"]}`.
- The Go API for other code (W1c's remove, shared-service actions):
  - `e := s.Activity.Start(kind, target, who)`, then `e.Progress(text)` any number of times and `e.Finish(msg, err)` once (later calls are ignored); `e.ID()` goes in the answer. `s.Activity.Record(...)` adds one that already ended; `s.Activity.Busy(target)` finds a running one.
  - From a handler, `s.runAction(w, r, kind, target, func(ctx, e) (string, error))` does it all: refuses a busy target (409 with `{error, activity}`), runs the function in the service with `ActionTimeout` and a context that has nothing to do with the request, answers when it ends (`ActionResult{activity, message}`, or the error with `activity`) unless the client sent `?wait=0` (202 `{activity, running: true}` at once), and pokes the snapshot poller at start and end. A closed connection doesn't stop the function.
  - `s.Activity.Run(kind, target, title, fn func(ctx) (string, error)) string` starts fn in the service and returns the ID at once: the shape of W1c's `LongRunner`, so the merge sets `s.Long = s.Activity` and drops W1c's stand-in runner and `GET /api/long/{id}` (`GET /api/activity/{id}` answers instead: `outcome` running/ok/failed for its state running/done/failed, `finished` for `ended`, plus `title`). Who is `app`. Kinds `shared-sleep`, `shared-wake`, `shared-restart` have words in the app and link to Shared services; a kind it doesn't know shows its `title`.
  - Progress from commands: the context carries a progress function (`WithProgress`); `ProgressWriter(ctx)` is a writer whose lines feed it. `Envs` passes it as the `Env`'s `Out` for start, stop, use, sleep and wake, so `docker compose`'s own lines ("Container pv-…-web-1 Starting") become the progress text.
- Endpoints: `POST /api/previews/{p}/{s}/{start|stop|restart|use|sleep|wake}` now run through `runAction` (restart is stop then start); `down` is unchanged (two calls, answers when done) for W1c to move onto the log. `GET /api/activity` (`ActivityList`: running first, oldest first, then the rest, the latest started first; `running` count), `GET /api/activity/{id}`.
- Settings: `GET/PUT /api/settings` is `{theme, banner, shortcuts, sleep_after}`. Theme, banner (default off) and shortcuts (default on) are in `settings.json`; `sleep_after` is `config.json`'s global value (as `alm pv autosleep AFTER`; `off` or a duration of a minute or more). PUT changes only the fields given and answers the new settings; a bad value is 400. Changes need the session cookie with `Origin: https://preview.localhost` exactly, or a paired extension's token from its own origin (as before for the theme).
- Paired browsers: `GET /api/pairing` (`{browsers: [{id, name, origin, store, created, last_used, this}], pending}`, no hashes; `this` marks the asking extension), `POST /api/pairing/code` (`{code, expires}`) and `DELETE /api/pairing/{id}`: those two are dashboard-only (`appOnly`: the cookie, its exact Origin; a token gets 403), so a paired extension can't mint codes or unpair others (it unpairs itself with `DELETE /api/pair`). Making a code, redeeming one and removing a browser send `stale` `{kind: "pairing", paths: ["/api/pairing"]}`, so the dashboard's "Pair another" dialog says "Paired: NAME" as soon as the popup takes the code.
- App: `/activity` (running first with the progress line and a live timer, then history: what, outcome word, target linking to its preview, who, when and how long, the error or message as text; `#a-ID` highlights one), the top bar's pill ("Waking payments… 4 s", "+N" for more) linking there, the sidebar's "N running". `/settings` as in the mockup: theme buttons, banner and shortcuts switches, autosleep select (a value set from the CLI is offered as its own choice), paired browsers with Remove and "Pair another" (code, countdown, "Paired"), Shared services link. Shortcuts (`src/lib/shortcuts.ts`): `/` search, `N` a "New preview" dialog (the `alm pv up` command to copy, as the CLI makes previews), `?` the list; off in Settings turns all three off and hides their key hints; none fire while typing, with a modifier, or with a dialog open. A "New preview" button in the top bar (its label from 1280 px). New UI pieces: `components/ui/dialog.tsx`, `switch.tsx` (radix). Logic tests: `activity.test.ts`, `settings.test.ts`, `shortcuts.test.ts`.
- Mock: settings with every field, paired browsers (one named with HTML), a code that a pretend browser redeems after 8 s, actions that run as activity with progress lines for a few seconds (starting `shop/legacy-cart` fails; a second action on a busy preview gets 409), `/__mock?activity=busy|empty|sample`.
- Checked in the built-in browser against the mock (both pages, light and dark, dialogs, shortcuts on and off) and against this build's service on a scratch home with `examples/hello`: settings written to `settings.json` and `config.json` (`alm pv autosleep` shows the new default), a code from the dashboard redeemed as the extension would (the dialog turned to "Paired"), stop and start from the preview page with compose's lines as live progress and both in the history.
- Not done here: the extension reading `banner` from `/api/settings` (W1b owns `extension/`; today it keeps its own switch in `chrome.storage`); a Restart button on the preview page (the API has it); CLI commands still run in their own process and don't appear in the log (`who: cli` is reserved for when they go through the service).

