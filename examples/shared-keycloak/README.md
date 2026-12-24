# Shared Keycloak

One Keycloak (`sso`) shared by previews of another project (`app`). The
integration test `TestIntegrationSharedKeycloak` runs exactly this.

| Folder | What it is |
|---|---|
| `sso/` | The provider: Keycloak with `KC_HOSTNAME` from `{{url.keycloak}}`, `KC_HOSTNAME_BACKCHANNEL_DYNAMIC=true` and `KC_PROXY_HEADERS=xforwarded`; `shareable: true`; realm `demo` with user `alice`/`alice` and client `demo-app` (no redirect URIs) |
| `sso/hooks/keycloak-redirects.sh` | The `on_attach` / `on_detach` hook: adds or removes `PV_CONSUMER_URL/*` and its origin on `demo-app` through the admin API (curl and jq) |
| `app/` | A consumer that brings its own Keycloak, as a real project would; `web` is a small Node app doing the code flow, with every server-side call to Keycloak going to `http://keycloak:8080` |

Each folder needs to be a git checkout of its own (`git init`, commit) for
`alm pv up` to name it.

```bash
cd sso && alm pv up --name main             # https://main.sso.localhost
cd ../app && alm pv up --name main --share keycloak=sso/main
git worktree add ../app-b -b b && cd ../app-b && alm pv up --share keycloak=sso/main
alm pv share ls
open https://main.app.localhost             # sign in as alice / alice; b is then signed in too
```

With the share, `app`'s own Keycloak isn't started: a forwarder named
`keycloak` takes its place on the project's network and passes connections to
`keycloak.sso-main:8080` on `alm-pv-shared`. Keycloak hands the backend
backchannel URLs for the host it was called on (`keycloak:8080`), which go
through the same forwarder, while tokens carry the public issuer
`https://main.sso.localhost/realms/demo`. `{{url.keycloak}}` in `app`'s
manifest names the shared Keycloak, so `OIDC_ISSUER` needs no change.

Without `--share`, `app` runs its own Keycloak at
`https://keycloak.main.app.localhost`; register its redirect URI by hand then.
