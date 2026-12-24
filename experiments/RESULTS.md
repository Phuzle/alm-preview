# Experiment results: E1, E1a, E2

Run on 24 Dec 2026 on Colima (aarch64, 16 GiB VM), Docker Compose 5.8.1, Keycloak 26.4, alm 0.10.0. Docker Desktop and OrbStack were **not** tried. Details, commands and raw output are in each folder's `README.md`.

## Summary

| | Question | Answer |
|---|---|---|
| E1 | Can previews share one Keycloak, with browsers on its public name and backends on the Docker network? | **Yes**, with no alm change. Tokens carry the public issuer; backends fetch discovery, exchange codes and get keys over `http://keycloak.sso-main:8080` |
| E1 | Can `on_attach` register each preview's redirect URI through the admin API? | **Yes**, add and remove both work at once. But registrations are **lost when the provider is recreated** without a volume |
| E1 | Does the wildcard fallback `https://*.demo.localhost/*` work? | **No.** Keycloak only matches a wildcard at the end of the URI. The only catch-all is `https://*`, which also allows any other host |
| E1a | Can a container use the public name `sso.localhost` itself? | **Yes on Colima**, with `extra_hosts: sso.localhost:host-gateway` and alm's CA trusted in the container. The loopback-only rule did not block it: Colima's traffic reaches the proxy as `127.0.0.1` |
| E2 | How to skip a service the consumer `depends_on: service_healthy`? | **A generated override that replaces the service**: best as a TCP forwarder to the shared one (the project's `keycloak:8080` keeps working), or an inert healthy stub plus re-pointed env. Profiles fail; an explicit service list alone still starts it |

## E1: shared Keycloak

Worked:

- Browser sign-in through app A (`https://a.demo.localhost`) on `https://sso.localhost`; app A's page called app B's API with the token; B verified signature, issuer, expiry and `azp` and accepted it. The reverse worked too.
- Discovery fetched over the backchannel gives a public `issuer` and `authorization_endpoint`, and internal `token_endpoint` and `jwks_uri`, exactly as `KC_HOSTNAME_BACKCHANNEL_DYNAMIC` promises. Tokens got over the internal endpoint also carry the public issuer.
- A second preview signs in silently: the Keycloak session cookie is on `sso.localhost`, shared by all previews.
- After Keycloak was recreated on a new host port, the `alm proxy --source=docker` link followed on its own, and apps refetched the new signing keys on the unknown `kid`.

Failed or needed a fix:

- **`KC_PROXY_HEADERS=xforwarded` is required.** Without it, the public discovery advertised `http://sso.localhost/...` for the token and key endpoints, since Keycloak saw the plain-HTTP hop from alm's proxy. alm already sends `X-Forwarded-Proto: https` and `X-Forwarded-Host`.
- **Host wildcards in redirect URIs don't work** (400 for every preview).
- **Recreating the provider wiped registered redirect URIs** (realm re-imported from file, no volume). Hooks must be re-run.
- Keycloak took 4 min 45 s to start and 6 min 28 s to recreate on this loaded VM, using ~520 MiB. Sharing it is well worth it.

## E1a: containers using the public name

Run because the backchannel only helps apps that accept an internal discovery or key URL; many OIDC libraries take only the issuer URL and fetch discovery from it.

- Docker's DNS answers `127.0.0.1`/`::1` for `*.localhost`: wrong inside a container.
- `extra_hosts: NAME:host-gateway` (`192.168.5.2` on Colima) is honoured by musl and glibc clients. The proxy, listening on `*:443`, sees these connections as `127.0.0.1`, so they are accepted.
- TLS needs `~/.config/alm/proxy/ca.pem`, trusted the way each runtime wants (system bundle, `NODE_EXTRA_CA_CERTS`, …).
- A Node container fetched discovery and keys from `https://sso.localhost` and got the same issuer as the browser.
- Not tried: curl and Go inside containers (curl may force `*.localhost` to loopback), Docker Desktop, OrbStack. `.test` was not needed.

## E2: skipping a depended-on service

| Option | Works? | Catch |
|---|---|---|
| Override, forwarder stub (A2) | yes | A tiny extra container (nginx stream proxy). Needs `!reset` of the service's ports/volumes/env, so Compose ≥ 2.24. Not tried with a real Keycloak behind it |
| Override, inert stub (A1) | yes | Every reference to the skipped service must be re-pointed through env; config files that hard-code it break |
| Compose profiles | no | Compose rejects the project: "service api depends on undefined service keycloak". Works only if the dependency is also dropped |
| Explicit service list | no | Dependencies are started anyway. With `--no-deps` the service is skipped, but preview must list every other service, and env still points at it |
| `--scale keycloak=0` / dropping `depends_on` | yes on 5.8.1 | Compose 5.8.1 silently ignores the 0-scaled healthy dependency; untested on older versions. The skipped service's volumes are still created |

Start order among the services that do run (`api` after `db` is healthy) was kept in every working case.

## What alm's proxy needs

None of these experiments needs a change in alm's proxy. What they show about R1–R5 and the rest:

| | Status after the experiments |
|---|---|
| R1 header rule, R2 cookie rule, R3 path rule | Not exercised: E1 used one hostname per preview and needed no routing. Still needed for the M2/M3 cases they were written for; nothing here changes their shape |
| R4 link groups | Supported by experience: one preview made three links one at a time (`sso`, `a`, `b`), and a failure in between would leave a partial set. Worth asking for as written |
| R5 `ls --json` | Still needed; today the scripts grep the table |
| Bridge access (accept connections from the Docker bridge for named hostnames) | **Not needed on Colima**: container traffic already arrives as loopback. Keep it as "possibly later" until Docker Desktop and OrbStack are tested |
| **New: keep the forwarded headers as a documented contract** | `X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-For` and the original `Host` are what make Keycloak (and most OIDC servers) work behind the proxy. Ask alm to document and keep them |
| **New (M4): an access log or per-link last-request time** | `proxy.log` has errors only. Sleep in M4 plans to judge idleness "from `alm proxy` logs"; that needs one of these. Not urgent |
| `.test` endings | Not needed; `.localhost` worked everywhere it was tried |

Recommendation for the request to the alm session (plan section 13, open item 2): send R1–R5 as drafted, plus the forwarded-headers contract; leave bridge access out for now.

## Proposed changes to PLAN.md

Not edited here; for Shivam to take or leave.

1. **Section 7, Redirect URIs:** drop the wildcard fallback `https://*.shop.localhost/*`; Keycloak cannot match it. Make `on_attach`/`on_detach` the way. Allow `https://*` only as an explicit opt-in for a local Keycloak, with a warning that it accepts any host.
2. **Section 7, hooks:** re-run `on_attach` for every consumer still attached whenever the provider is (re)started, since a recreated provider loses its registrations. State must record attachments for this. `on_detach` on `pv down` of a consumer.
3. **Section 7, backchannel:** add `KC_PROXY_HEADERS=xforwarded` next to `KC_HOSTNAME` and `KC_HOSTNAME_BACKCHANNEL_DYNAMIC` in the provider's guidance.
4. **Section 7, consumers that only take an issuer URL:** add a manifest option (e.g. `public_names: true` per service) that makes preview's override add `extra_hosts: HOST:host-gateway` for the shared hostnames and mount alm's CA, plus a per-project `ca_env` (e.g. `NODE_EXTRA_CA_CERTS`) since trust is runtime-specific.
5. **Section 7, not starting its own copy:** settle on a generated override that replaces the service. Default: a forwarder stub named like the original service, healthy when the shared one is reachable. Option: an inert stub plus `consume_env`. Drop the profiles option. The override must `!reset` the replaced service's ports, volumes and environment. `pv doctor` checks Compose ≥ 2.24.
6. **Section 5 or 7, logins:** note that a shared Keycloak shares the sign-in across all previews (one `sso.localhost` cookie), whatever their own hostnames. Usually wanted; signing in as different users in two previews at once needs separate browser profiles.
7. **Section 7, experiments table:** record that E1/E1a/E2 ran on Colima only; repeat E1a on Docker Desktop and OrbStack before deciding on bridge access.

## Cleanup

All containers, volumes and networks named `pvexp-*` and the proxy links `sso.localhost`, `a.demo.localhost`, `b.demo.localhost` were removed at the end (checked with `docker ps -a`, `docker volume ls`, `docker network ls`, `alm proxy ls`). Nothing else was touched.
