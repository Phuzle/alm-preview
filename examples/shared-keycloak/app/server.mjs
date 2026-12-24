// A tiny OIDC app with no dependencies: signs a browser in (code flow + PKCE)
// and offers an API that validates bearer tokens. Every server-side call to
// Keycloak goes over the backchannel (OIDC_INTERNAL_BASE); only the browser
// uses the public issuer URL.
import http from "node:http";
import crypto from "node:crypto";

const env = process.env;
const SLUG = env.SLUG || "x";
const PUBLIC_URL = env.PUBLIC_URL;                       // https://a.demo.localhost
const ISSUER = env.OIDC_ISSUER;                          // https://sso.localhost/realms/demo
const INTERNAL = env.OIDC_INTERNAL_BASE;                 // http://keycloak.sso-main:8080
const REALM_PATH = new URL(ISSUER).pathname;             // /realms/demo
const CLIENTS = JSON.parse(env.OIDC_CLIENTS || "{}");    // {clientId: secret}
const ACCEPT_AZP = (env.ACCEPT_AZP || Object.keys(CLIENTS).join(",")).split(",");
const CORS_ORIGINS = (env.CORS_ORIGINS || "").split(",").filter(Boolean);
const PEER_API = env.PEER_API || "";                     // https://b.demo.localhost/api/whoami

const log = (...a) => console.log(new Date().toISOString(), `[${SLUG}]`, ...a);
const b64u = (b) => Buffer.from(b).toString("base64url");

let discovery = null;
async function getDiscovery() {
  if (discovery) return discovery;
  const url = `${INTERNAL}${REALM_PATH}/.well-known/openid-configuration`;
  const r = await fetch(url);
  if (!r.ok) throw new Error(`discovery ${url}: ${r.status}`);
  discovery = await r.json();
  log("discovery via", url, "issuer=", discovery.issuer,
      "auth=", discovery.authorization_endpoint, "token=", discovery.token_endpoint,
      "jwks=", discovery.jwks_uri);
  return discovery;
}

let jwks = null;
async function getKey(kid) {
  const d = await getDiscovery();
  if (!jwks || !jwks.keys.find((k) => k.kid === kid)) {
    const r = await fetch(d.jwks_uri);
    jwks = await r.json();
    log("fetched jwks from", d.jwks_uri, "keys:", jwks.keys.length);
  }
  const jwk = jwks.keys.find((k) => k.kid === kid);
  if (!jwk) throw new Error("unknown kid " + kid);
  return crypto.createPublicKey({ key: jwk, format: "jwk" });
}

async function verify(token) {
  const [h, p, s] = token.split(".");
  const header = JSON.parse(Buffer.from(h, "base64url"));
  const claims = JSON.parse(Buffer.from(p, "base64url"));
  if (header.alg !== "RS256") throw new Error("alg " + header.alg);
  const key = await getKey(header.kid);
  const ok = crypto.verify("RSA-SHA256", Buffer.from(`${h}.${p}`), key, Buffer.from(s, "base64url"));
  if (!ok) throw new Error("bad signature");
  if (claims.iss !== ISSUER) throw new Error(`issuer ${claims.iss} != ${ISSUER}`);
  if (claims.exp * 1000 < Date.now()) throw new Error("expired");
  if (!ACCEPT_AZP.includes(claims.azp)) throw new Error("azp " + claims.azp);
  return claims;
}

const pending = new Map();   // state -> {verifier, client}
const sessions = new Map();  // sid -> {access_token, claims, client}

function cookies(req) {
  return Object.fromEntries((req.headers.cookie || "").split(/;\s*/).filter(Boolean).map((c) => c.split("=")));
}
function send(res, code, body, headers = {}) {
  const isObj = typeof body === "object";
  res.writeHead(code, { "content-type": isObj ? "application/json" : "text/html; charset=utf-8", ...headers });
  res.end(isObj ? JSON.stringify(body, null, 2) : body);
}
function cors(req) {
  const o = req.headers.origin;
  return o && CORS_ORIGINS.includes(o)
    ? { "access-control-allow-origin": o, "access-control-allow-headers": "authorization", vary: "origin" }
    : {};
}

const page = (s) => `<!doctype html><meta charset=utf-8><title>preview ${SLUG}</title>
<body style="font-family:system-ui;max-width:52rem;margin:2rem auto">
<h1>preview <code>${SLUG}</code></h1>
${s ? `<p id=user>signed in as <b>${s.claims.preferred_username}</b> via client <code>${s.client}</code>;
  issuer <code>${s.claims.iss}</code></p>
  <button id=call onclick="callPeer()">Call peer API with this token</button>
  <pre id=out></pre>
  <script>
  const token = ${JSON.stringify(s.access_token)};
  async function callPeer() {
    const out = document.getElementById('out');
    try {
      const r = await fetch(${JSON.stringify(PEER_API)}, { headers: { authorization: 'Bearer ' + token } });
      out.textContent = r.status + ' ' + await r.text();
    } catch (e) { out.textContent = 'error ' + e; }
  }
  </script>`
  : `<p><a id=login href="/login">Sign in (demo-app)</a> · <a id=loginwild href="/login?client=demo-wild">Sign in (demo-wild)</a></p>`}
</body>`;

http.createServer(async (req, res) => {
  const url = new URL(req.url, PUBLIC_URL);
  try {
    if (req.method === "OPTIONS") return send(res, 204, "", { ...cors(req), "access-control-allow-methods": "GET" });

    if (url.pathname === "/healthz") return send(res, 200, { ok: true });

    if (url.pathname === "/debug") {
      return send(res, 200, { headers: req.headers, discovery: await getDiscovery() });
    }

    if (url.pathname === "/") {
      const s = sessions.get(cookies(req).sid);
      return send(res, 200, page(s));
    }

    if (url.pathname === "/login") {
      const client = url.searchParams.get("client") || Object.keys(CLIENTS)[0];
      const d = await getDiscovery();
      const verifier = b64u(crypto.randomBytes(32));
      const state = b64u(crypto.randomBytes(12));
      pending.set(state, { verifier, client });
      const q = new URLSearchParams({
        client_id: client, response_type: "code", scope: "openid",
        redirect_uri: `${PUBLIC_URL}/callback`, state,
        code_challenge: b64u(crypto.createHash("sha256").update(verifier).digest()),
        code_challenge_method: "S256",
      });
      return send(res, 302, "", { location: `${d.authorization_endpoint}?${q}` });
    }

    if (url.pathname === "/callback") {
      const p = pending.get(url.searchParams.get("state"));
      if (!p) return send(res, 400, { error: "unknown state", query: Object.fromEntries(url.searchParams) });
      pending.delete(url.searchParams.get("state"));
      const d = await getDiscovery();
      const r = await fetch(d.token_endpoint, {
        method: "POST",
        headers: { "content-type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({
          grant_type: "authorization_code", code: url.searchParams.get("code"),
          redirect_uri: `${PUBLIC_URL}/callback`, code_verifier: p.verifier,
          client_id: p.client, client_secret: CLIENTS[p.client],
        }),
      });
      const tok = await r.json();
      log("token exchange at", d.token_endpoint, "->", r.status, tok.error || "ok");
      if (!r.ok) return send(res, 502, tok);
      const claims = await verify(tok.access_token);
      const sid = b64u(crypto.randomBytes(16));
      sessions.set(sid, { access_token: tok.access_token, claims, client: p.client });
      return send(res, 302, "", { location: "/", "set-cookie": `sid=${sid}; Path=/; HttpOnly; Secure; SameSite=Lax` });
    }

    if (url.pathname === "/api/whoami") {
      const h = req.headers.authorization || "";
      if (!h.startsWith("Bearer ")) return send(res, 401, { error: "no bearer" }, cors(req));
      try {
        const c = await verify(h.slice(7));
        log("accepted token for", c.preferred_username, "iss", c.iss);
        return send(res, 200, {
          preview: SLUG, accepted: true, user: c.preferred_username, iss: c.iss, azp: c.azp,
          jwks_uri_used: (await getDiscovery()).jwks_uri,
        }, cors(req));
      } catch (e) {
        log("rejected token:", e.message);
        return send(res, 401, { preview: SLUG, accepted: false, error: e.message }, cors(req));
      }
    }
    send(res, 404, { error: "not found" });
  } catch (e) {
    log("error", e.stack);
    send(res, 500, { error: e.message });
  }
}).listen(8080, () => log("listening on 8080 as", PUBLIC_URL));
