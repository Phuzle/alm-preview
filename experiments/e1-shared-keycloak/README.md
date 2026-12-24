# E1: one Keycloak shared by two previews

**Result: works.** A browser signs in through app A; app B's backend accepts A's token. Tokens name the public issuer `https://sso.localhost/realms/demo`, and both backends fetch discovery, exchange codes and fetch keys over the Docker network only (`http://keycloak.sso-main:8080`). No alm change is needed for this.

Run on 24 Dec 2026: Colima (aarch64, 16 GiB VM), Docker Compose 5.8.1, Keycloak 26.4 (`start-dev`), alm 0.10.0. Docker Desktop and OrbStack were not tried.

## Layout

| Part | What it is |
|---|---|
| `sso/compose.yml` | The provider: Keycloak with `KC_HOSTNAME=https://sso.localhost`, `KC_HOSTNAME_BACKCHANNEL_DYNAMIC=true`, `KC_PROXY_HEADERS=xforwarded`. On the external network `pvexp-shared` with alias `keycloak.sso-main` |
| `sso/realm-demo.json` | Realm `demo`, test user `alice`/`alice`, client `demo-app` (no redirect URIs at first) and `demo-wild` (a host wildcard) |
| `app/server.mjs` | A Node app with no dependencies: code flow with PKCE at `/login`, `/callback`; token check at `/api/whoami` (RS256 signature, `iss`, `exp`, `azp`); `/debug` shows request headers and discovery |
| `app/compose.yml` | The consumer, started twice as `pvexp-app-a` and `pvexp-app-b` (two previews of one project). No Keycloak of its own |
| `scripts/up.sh` | Network, Keycloak, both apps, and `alm proxy` links `sso.localhost`, `a.demo.localhost`, `b.demo.localhost` |
| `scripts/attach.sh` | The `on_attach` / `on_detach` hook idea: adds or removes `URL/*` and the origin on a client through the admin API |
| `scripts/down.sh` | Removes containers, the network and the proxy links |

```bash
./scripts/up.sh
./scripts/attach.sh add https://a.demo.localhost
./scripts/attach.sh add https://b.demo.localhost
open https://a.demo.localhost      # sign in as alice / alice, then "Call peer API"
./scripts/down.sh
```

## What was checked

| Check | Result |
|---|---|
| Discovery fetched by a backend over the backchannel | `issuer` and `authorization_endpoint` public (`https://sso.localhost/...`); `token_endpoint`, `jwks_uri` internal (`http://keycloak.sso-main:8080/...`) |
| Sign-in before the redirect URI is registered | Keycloak: "Invalid parameter: redirect_uri" (400), as expected |
| `attach.sh add` for a and b, then sign in at A in the browser | Signed in; A exchanged the code over the backchannel (200) and verified the token |
| A's page calls B's API with the token (browser, CORS) | B: 200, `accepted: true`, `iss` public, keys fetched from the internal `jwks_uri` |
| The reverse (B's page → A's API) | 200, accepted |
| Second preview reuses the Keycloak session | Opening B's `/login` signed in without a form: SSO across previews comes free because `sso.localhost` is one hostname |
| A token got through the internal token endpoint (password grant inside a container) | Its `iss` is still the public issuer; B accepts it |
| Tampered signature | B rejects: "bad signature" |
| `attach.sh remove https://b.demo.localhost` | B's sign-in is refused again (400); A's still works |
| Keycloak recreated (no volume) | The proxy link followed the new host port on its own. The realm re-imported with new keys: B, holding old keys, refetched on the unknown `kid` and accepted. **Registered redirect URIs were lost** (both apps 400 until re-attached) |

### Redirect URI wildcards

| `redirectUris` | a | b | other host (`evil.example`) |
|---|---|---|---|
| `https://*.demo.localhost/*` (the plan's fallback) | 400 | 400 | — |
| `https://a.demo.localhost/*` | 200 | 400 | — |
| `https://*` | 200 | 200 | **200** |
| `*` | 200 | 200 | 200 |

Keycloak only matches a wildcard at the **end** of a redirect URI, so a wildcard in the host never matches. The only wildcard that covers every preview is `https://*` (or `*`), which allows any host. That is tolerable for a local-only dev Keycloak, not for anything else.

### Proxy headers

alm's proxy sends `X-Forwarded-For`, `X-Forwarded-Host` and `X-Forwarded-Proto: https`, and keeps the original `Host`. Without `KC_PROXY_HEADERS=xforwarded`, Keycloak with `KC_HOSTNAME_BACKCHANNEL_DYNAMIC` advertised `http://sso.localhost/...` for `token_endpoint` and `jwks_uri` in the **public** discovery, because it saw the plain-HTTP hop from the proxy. Browser-side clients (SPAs) that use discovery would then call plain HTTP. With the setting, public discovery is all `https://`, and backchannel discovery is unchanged.

### Costs seen

Keycloak took 4 min 45 s to become healthy on first start and 6 min 28 s on recreate, on a VM with ~3.7 GiB free and many other stacks running; it used ~520 MiB (heap capped at 384 MiB, container at 900 MiB). Each app used ~18 MiB. That start time is the strongest argument for sharing it.

## Notes

- The built-in browser pane trusts alm's CA, so `https://*.localhost` loaded without warnings.
- The backchannel works when the app lets you give an internal URL for discovery or for the token and key endpoints separately from the issuer. Many OIDC libraries only take the issuer and fetch `ISSUER/.well-known/openid-configuration` from it; those need E1a.
