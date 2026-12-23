# E1a: a container reaching a `*.localhost` name through alm's proxy

**Why it was run:** E1's backchannel covers apps that accept an internal discovery or key URL. Apps whose OIDC library only takes the issuer URL fetch `https://sso.localhost/realms/demo/.well-known/openid-configuration` from inside the container, so the issuer's name has to work there too. The check needed no extra stack (throwaway `alpine`, `node:22-alpine`, `python:3.12-slim` containers), so it was run alongside E1.

**Result: works on Colima, with two additions per container:** an `extra_hosts` entry pointing the name at the host gateway, and alm's CA in the container's trust store. The proxy's loopback-only rule did not get in the way. `.test` was not needed.

Colima (Lima, aarch64), alm 0.10.0, 24 Dec 2026. Docker Desktop and OrbStack not tried.

## Findings

| Question | Result |
|---|---|
| Name resolution with no help | Docker's DNS returns `127.0.0.1` / `::1` for `sso.localhost` (busybox `nslookup`, glibc `getaddrinfo`). That is the container itself: "connection refused" |
| `extra_hosts: ["sso.localhost:host-gateway"]` | `host-gateway` is `192.168.5.2` on Colima. musl (alpine/busybox `wget`, Node) and glibc (Python) all use the `/etc/hosts` entry |
| Reaching the proxy | Yes. The proxy listens on `*:443`, and under Colima the connection arrives as **127.0.0.1** (the upstream saw `X-Forwarded-For: 127.0.0.1`): Lima's user-mode network forwards the gateway address to the Mac's loopback. So the loopback-only rule lets it in |
| TLS without the CA | Fails (`certificate verify failed`, Node `SELF_SIGNED_CERT_IN_CHAIN`) |
| Trusting `~/.config/alm/proxy/ca.pem` | Mounted read-only and either appended to `/etc/ssl/certs/ca-certificates.crt` (alpine `wget`) or given as `NODE_EXTRA_CA_CERTS` (Node): works |
| End to end against Keycloak | A Node container fetched discovery at the public issuer URL (`issuer` = `https://sso.localhost/realms/demo`) and then the JWKS through it: 2 keys |

Not tested: curl inside a container (the alpine image could not install packages here). Recent curl versions resolve `*.localhost` to loopback themselves and may ignore `/etc/hosts`; Go's resolver is also worth checking. Such clients would need `--resolve` or a non-`.localhost` name such as `.test`.

## What this means

- Containers can use public names, but every consumer container needs the `extra_hosts` entry and the CA mounted in a way that suits its runtime (system bundle, `NODE_EXTRA_CA_CERTS`, `REQUESTS_CA_BUNDLE`, `SSL_CERT_FILE`, a Java truststore…). Preview can generate the `extra_hosts` and the mount in its override; the trust variable depends on the app's language and is a manifest setting.
- The traffic hairpins through the Mac and the proxy, while the backchannel stays inside the VM. Prefer the backchannel; use this only for clients that insist on the issuer URL.
- Whether connections from containers arrive as loopback depends on the VM's networking. On Docker Desktop or OrbStack they may arrive from another address, and then alm's proxy would refuse them. That is where "accept connections from the Docker bridge for named hostnames" (plan section 7) would come in. Test there before asking for it.

## Commands used

```bash
CA=$HOME/.config/alm/proxy/ca.pem
# reachability and trust (alpine wget)
docker run --rm --add-host a.demo.localhost:host-gateway -v "$CA":/ca.pem:ro alpine:3 \
  sh -c 'cat /ca.pem >> /etc/ssl/certs/ca-certificates.crt; wget -qO- https://a.demo.localhost/healthz'
# Node: discovery at the public issuer, then JWKS
docker run --rm --add-host sso.localhost:host-gateway -e NODE_EXTRA_CA_CERTS=/ca.pem -v "$CA":/ca.pem:ro \
  node:22-alpine node -e 'fetch("https://sso.localhost/realms/demo/.well-known/openid-configuration").then(r=>r.json()).then(d=>console.log(d.issuer))'
# what Docker's DNS does with *.localhost
docker run --rm python:3.12-slim python -c 'import socket;print({a[4][0] for a in socket.getaddrinfo("a.demo.localhost",443)})'
```
