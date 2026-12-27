// A mock of the API for `bun run dev:mock` (dev only, never built into the
// app). It answers like internal/api, with the rare states on purpose:
// a failing preview, one asleep, one waking, and scenarios where Docker or
// the whole API doesn't answer, or the browser isn't signed in.
//
// Switch scenario from the browser or a script:
//   /__mock?s=normal | docker-unknown | api-gone | signed-out
//             | plan-changed (a remove is refused: the list changed)
//             | remove-fails (the remove runs and fails)
import type { IncomingMessage, ServerResponse } from "node:http"
import type { Plugin } from "vite"

type Scenario = "normal" | "docker-unknown" | "api-gone" | "signed-out" | "plan-changed" | "remove-fails"

interface Svc {
  name: string
  state: string
  health?: string
  public?: boolean
  internal?: boolean
}
interface Pv {
  id: string
  branch: string
  commit: string
  state: string
  current?: boolean
  memory?: string
  error?: string
  services: Svc[]
}

const home = "/Users/dev/code"
const previews: Pv[] = [
  {
    id: "shop/checkout",
    branch: "feat/checkout",
    commit: "a1b2c3d",
    state: "running",
    current: true,
    memory: "398MiB",
    services: [
      { name: "web", state: "running", public: true },
      { name: "api", state: "running", health: "healthy" },
      { name: "db", state: "running", health: "healthy", internal: true },
    ],
  },
  {
    id: "shop/search-v2",
    branch: "feat/search-v2",
    commit: "0a1b2c3",
    state: "unhealthy (1)",
    memory: "220MiB",
    services: [
      { name: "web", state: "running", public: true },
      { name: "api", state: "running", health: "unhealthy" },
      { name: "db", state: "running", health: "healthy", internal: true },
    ],
  },
  {
    id: "shop/main",
    branch: "main",
    commit: "9f8e7d6",
    state: "running",
    memory: "412MiB",
    services: [
      { name: "web", state: "running", public: true },
      { name: "api", state: "running" },
    ],
  },
  {
    id: "shop/payments",
    branch: "feat/payments",
    commit: "4c5d6e7",
    state: "sleeping",
    services: [
      { name: "web", state: "exited", public: true },
      { name: "api", state: "exited" },
    ],
  },
  {
    id: "shop/legacy-cart",
    branch: "fix/legacy-cart",
    commit: "5e6f7a8",
    state: "failed",
    error: "docker compose up failed: Error response from daemon: driver failed programming external connectivity: port is already allocated",
    services: [{ name: "web", state: "missing", public: true }],
  },
  { id: "docs-site/main", branch: "main", commit: "31c2d4e", state: "running", memory: "96MiB", services: [{ name: "web", state: "running", public: true }] },
  {
    id: "docs-site/new-nav",
    branch: "feat/new-nav-with-a-rather-long-branch-name",
    commit: "8b9c0d1",
    state: "sleeping (waking)",
    services: [{ name: "web", state: "running", public: true }],
  },
  { id: "docs-site/old", branch: "old", commit: "77aa881", state: "stopped", services: [{ name: "web", state: "exited", public: true }] },
  {
    id: "sso/main",
    branch: "main",
    commit: "c0ffee1",
    state: "running",
    memory: "540MiB",
    services: [
      { name: "keycloak", state: "running", health: "healthy", public: true },
      { name: "db", state: "running", health: "healthy", internal: true },
    ],
  },
  {
    id: "mail/main",
    branch: "main",
    commit: "abad1de",
    state: "sleeping",
    services: [{ name: "mailpit", state: "exited", public: true }],
  },
]

// Shared services (W1c): provider, service, its users. States follow the
// providers above; the rare ones are on purpose (a failed on_attach, a user
// that was removed, one asleep, one unhealthy).
interface Sh {
  provider: string
  service: string
  users: { id: string; service: string; stub: string; hook_error?: string }[]
  wired?: string[]
}
const shares: Sh[] = [
  {
    provider: "sso/main",
    service: "keycloak",
    users: [
      { id: "shop/checkout", service: "keycloak", stub: "forwarder" },
      {
        id: "shop/search-v2",
        service: "keycloak",
        stub: "forwarder",
        hook_error: "on_attach: exit status 22: curl: (22) The requested URL returned error: 401 <b>Unauthorized</b>",
      },
      { id: "docs-site/old", service: "auth", stub: "inert" },
    ],
  },
  { provider: "shop/main", service: "api", users: [{ id: "shop/checkout", service: "api", stub: "forwarder" }], wired: ["docs-site/main"] },
  { provider: "shop/search-v2", service: "api", users: [] },
  { provider: "mail/main", service: "mailpit", users: [] },
]
interface LongA {
  id: string
  kind: string
  target: string
  title: string
  state: string
  message: string
  error: string
  started: string
  ended?: string
}
const actions = new Map<string, LongA>()
let actionN = 0

let scenario: Scenario = (process.env.MOCK_SCENARIO as Scenario) || "normal"
let theme = "system"
const streams = new Set<ServerResponse>()
// The extension popup's stream (/api/events): a whole snapshot per change.
const snapStreams = new Set<ServerResponse>()
const routes: Record<string, unknown>[] = []

const slug = (p: Pv) => p.id.split("/")[1]
const project = (p: Pv) => p.id.split("/")[0]
const host = (p: Pv, s: Svc) => (s.public ? `${slug(p)}.${project(p)}.localhost` : `${s.name}.${slug(p)}.${project(p)}.localhost`)

function row(p: Pv) {
  const urls: Record<string, string> = {}
  for (const s of p.services) if (!s.internal) urls[s.name] = `https://${host(p, s)}`
  return {
    id: p.id,
    project: project(p),
    dir: `${home}/${project(p)}-${slug(p)}`,
    branch: p.branch,
    commit: p.commit,
    state: p.state,
    current: !!p.current,
    urls,
    memory: p.memory,
  }
}

function status(p: Pv) {
  return {
    id: p.id,
    dir: `${home}/${project(p)}-${slug(p)}`,
    branch: p.branch,
    commit: p.commit,
    compose_project: `pv-${project(p)}-${slug(p)}`,
    state: p.state,
    error: p.error,
    current: !!p.current,
    current_url: p.current ? `https://${project(p)}.localhost` : undefined,
    services: p.services.map((s) => ({
      name: s.name,
      container: s.state === "missing" ? undefined : `pv-${project(p)}-${slug(p)}-${s.name}-1`,
      state: s.state,
      health: s.health,
      host_port: s.state === "running" ? String(52000 + s.name.length * 7) : undefined,
      url: s.internal ? "" : `https://${host(p, s)}`,
      link: s.internal ? "missing" : p.state.startsWith("sleeping") ? "down" : "up",
      public: s.public,
    })),
    volumes: [`pv-${project(p)}-${slug(p)}_data`],
    updated: new Date(Date.now() - 3600_000).toISOString(),
    consumers:
      p.id === "shop/main"
        ? [
            {
              consumer: "shop/checkout",
              service: "api",
              provider: "shop/main",
              provider_service: "api",
              alias: "api",
              port: 8080,
              host: "api.main.shop.localhost",
              stub: "forwarder",
            },
          ]
        : undefined,
  }
}

function json(res: ServerResponse, code: number, v: unknown) {
  res.statusCode = code
  res.setHeader("Content-Type", "application/json")
  res.setHeader("Cache-Control", "no-store")
  res.end(JSON.stringify(v))
}

function stale(kind: string, paths: string[]) {
  const msg = `event: stale\ndata: ${JSON.stringify({ kind, paths })}\n\n`
  for (const s of streams) s.write(msg)
  if (kind === "previews") for (const s of snapStreams) s.write(`event: snapshot\ndata: ${JSON.stringify(snapshot())}\n\n`)
}

function snapshot() {
  const hosts = previews.flatMap((p) =>
    p.services.filter((s) => !s.internal).map((s) => ({ host: host(p, s), id: p.id, project: project(p), slug: slug(p), service: s.name, public: s.public })),
  )
  hosts.push({ host: "api.main.shop.localhost", id: "shop/main", project: "shop", slug: "main", service: "api", public: undefined, shared: true } as never)
  return { previews: previews.map(row), hosts, routes }
}

function readBody(req: IncomingMessage): Promise<string> {
  return new Promise((ok) => {
    let b = ""
    req.on("data", (c) => (b += c))
    req.on("end", () => ok(b))
  })
}

const sample = {
  web: ["GET /checkout 200 18ms", "GET /checkout/confirm 200 9ms", "GET /assets/app.js 304 1ms", "hot update: src/cart.tsx"],
  api: [
    "GET /api/cart 200 12ms",
    "POST /api/checkout 201 140ms",
    "WARN payments slow to answer: 1.8s",
    "ERROR upstream payments: connect refused",
    "<script>alert('log lines are text')</script>",
    "retrying after 0 errors",
  ],
  db: ["checkpoint complete: wrote 42 buffers", 'autovacuum: table "orders" done', 'FATAL: password authentication failed for user "app"'],
}

function line(p: Pv, t: number, i: number) {
  const names = p.services.map((s) => s.name).filter((n) => n in sample) as (keyof typeof sample)[]
  const s = names[i % names.length] ?? "web"
  const texts = sample[s]
  return { s, t: new Date(t).toISOString(), m: texts[Math.floor(i / names.length) % texts.length] }
}

function logStream(p: Pv, req: IncomingMessage, res: ServerResponse, url: URL) {
  res.statusCode = 200
  res.setHeader("Content-Type", "application/x-ndjson; charset=utf-8")
  res.setHeader("Cache-Control", "no-store")
  const tail = Math.min(Number(url.searchParams.get("tail") ?? 500) || 500, 2000)
  const since = url.searchParams.get("since")
  const now = Date.now()
  let n = 0
  // A backlog of `tail` lines, one every 1.5 s back from now.
  for (let i = tail; i > 0; i--) {
    const t = now - i * 1500
    if (since && new Date(t).toISOString() < since) continue
    res.write(JSON.stringify(line(p, t, n++)) + "\n")
  }
  if (p.state === "stopped" || p.state === "failed") {
    res.end(JSON.stringify({ k: "end" }) + "\n")
    return
  }
  const live = setInterval(() => res.write(JSON.stringify(line(p, Date.now(), n++)) + "\n"), 900)
  const ping = setInterval(() => res.write(JSON.stringify({ k: "ping" }) + "\n"), 25_000)
  req.on("close", () => {
    clearInterval(live)
    clearInterval(ping)
  })
}

async function handle(req: IncomingMessage, res: ServerResponse): Promise<boolean> {
  const url = new URL(req.url ?? "/", "http://mock")
  const path = url.pathname
  if (path === "/__mock") {
    const s = url.searchParams.get("s") as Scenario | null
    if (s) {
      scenario = s
      stale("previews", ["/api/previews", ...previews.map((p) => `/api/previews/${p.id}`)])
    }
    json(res, 200, { scenario })
    return true
  }
  if (path === "/theme.js") {
    res.setHeader("Content-Type", "text/javascript")
    res.setHeader("Cache-Control", "no-cache")
    res.end(
      `(function(){var t=${JSON.stringify(theme)};var d=t==="dark"||(t==="system"&&window.matchMedia("(prefers-color-scheme: dark)").matches);var e=document.documentElement;e.classList.toggle("dark",d);e.dataset.theme=t;e.style.colorScheme=d?"dark":"light"})();`,
    )
    return true
  }
  if (!path.startsWith("/api/")) return false
  if (scenario === "api-gone") {
    req.socket.destroy()
    return true
  }
  if (scenario === "signed-out" && path !== "/api/health") {
    json(res, 401, { error: "not signed in: run `alm pv dashboard` to open the dashboard" })
    return true
  }
  const method = req.method ?? "GET"
  if (path === "/api/session") return (json(res, 200, { signed_in: true, via: "cookie", version: "mock" }), true)
  if (path === "/api/settings") {
    if (method === "PUT") {
      const b = JSON.parse((await readBody(req)) || "{}") as { theme?: string }
      if (b.theme && !["light", "dark", "system"].includes(b.theme)) return (json(res, 400, { error: "theme is light, dark or system" }), true)
      if (b.theme) theme = b.theme
      stale("settings", ["/api/settings"])
    }
    return (json(res, 200, { theme }), true)
  }
  if (path === "/api/app/events") {
    res.statusCode = 200
    res.setHeader("Content-Type", "text/event-stream")
    res.setHeader("Cache-Control", "no-store")
    res.write("retry: 3000\n: connected\n\n")
    streams.add(res)
    const ping = setInterval(() => res.write("event: ping\ndata: {}\n\n"), 25_000)
    req.on("close", () => {
      clearInterval(ping)
      streams.delete(res)
    })
    return true
  }
  const docker = { error: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?" }
  if (path === "/api/previews") {
    if (scenario === "docker-unknown") return (json(res, 500, docker), true)
    return (json(res, 200, snapshot()), true)
  }
  if (path === "/api/health") return (json(res, 200, { ok: true, version: "mock" }), true)
  // Pairing the extension: any code of eight letters and digits works.
  if (path === "/api/pair" && method === "POST") {
    const b = JSON.parse((await readBody(req)) || "{}") as { code?: string }
    if ((b.code ?? "").replace(/[-\s]/g, "").length !== 8)
      return (json(res, 400, { error: "wrong or expired pairing code: run `alm pv pair` for a new one" }), true)
    return (json(res, 200, { id: "mock-browser", name: "Chrome", token: "mock-token" }), true)
  }
  if (path === "/api/pair" && method === "DELETE") return (json(res, 200, {}), true)
  if (path === "/api/events") {
    res.statusCode = 200
    res.setHeader("Content-Type", "text/event-stream")
    res.setHeader("Cache-Control", "no-store")
    res.write(`event: snapshot\ndata: ${JSON.stringify(snapshot())}\n\n`)
    snapStreams.add(res)
    req.on("close", () => snapStreams.delete(res))
    return true
  }
  if (path === "/api/routes" && method === "POST") {
    const b = JSON.parse((await readBody(req)) || "{}") as { id: string; to: string; header: string; service?: string }
    const p = previews.find((x) => x.id === b.id)
    if (!p) return (json(res, 404, { error: `no preview ${b.id}` }), true)
    const [name, value] = b.header.split(/:\s*/)
    const rule = {
      id: `r${routes.length + 1}`,
      host: `${slug(p)}.${project(p)}.localhost`,
      host_of: b.id,
      header: { name, value },
      target: b.to,
      target_service: b.service ?? "web",
      added: new Date().toISOString(),
      project: project(p),
      live: true,
    }
    routes.push(rule)
    stale("previews", ["/api/previews", "/api/routes"])
    return (json(res, 200, { rule }), true)
  }
  const m = /^\/api\/previews\/([^/]+)\/([^/]+)(?:\/(.+))?$/.exec(path)
  if (m) {
    const p = previews.find((x) => x.id === `${decodeURIComponent(m[1])}/${decodeURIComponent(m[2])}`)
    if (!p) return (json(res, 404, { error: `no preview ${m[1]}/${m[2]} (see \`alm pv ls\`)` }), true)
    const rest = m[3]
    if (!rest && method === "GET") {
      if (scenario === "docker-unknown") return (json(res, 500, docker), true)
      return (json(res, 200, status(p)), true)
    }
    if (rest === "logs/stream") return (logStream(p, req, res, url), true)
    if (rest === "remove" && method === "GET") {
      if (scenario === "docker-unknown") return (json(res, 500, docker), true)
      // Measuring volumes takes Docker a while.
      if (url.searchParams.get("data") === "1") await new Promise((r) => setTimeout(r, 700))
      return (json(res, 200, removePlan(p, url.searchParams.get("data") === "1")), true)
    }
    if (rest === "remove" && method === "POST") {
      const b = JSON.parse((await readBody(req)) || "{}") as { data?: boolean; hash?: string }
      if (!b.hash) return (json(res, 400, { error: "hash is required: the plan's, from GET …/remove" }), true)
      if (scenario === "plan-changed" || b.hash !== removePlan(p, !!b.data).hash)
        return (json(res, 409, { error: "what this removes changed since the list was shown; nothing was removed: look at the list again" }), true)
      const id = startAction("remove", p.id, `Remove ${p.id}${b.data ? " and delete its data" : ", keep data"}`, 2000, () => {
        if (scenario === "remove-fails") return { error: "docker compose down failed: Error response from daemon: container is in use by <another> process" }
        previews.splice(previews.indexOf(p), 1)
        stale("previews", ["/api/previews", `/api/previews/${p.id}`])
        return { message: `removed ${p.id}` }
      })
      return (json(res, 202, { action: id }), true)
    }
    if (method === "POST" && rest) {
      const to: Record<string, string> = { stop: "stopped", start: "running", sleep: "sleeping", wake: "running" }
      if (!(rest in to)) return (json(res, 404, { error: `unknown action "${rest}"` }), true)
      await new Promise((r) => setTimeout(r, 800))
      p.state = to[rest]
      for (const s of p.services) if (s.state !== "missing") s.state = p.state === "running" ? "running" : "exited"
      stale("previews", ["/api/previews", `/api/previews/${p.id}`])
      return (json(res, 200, { message: `${p.id} ${to[rest]}` }), true)
    }
  }
  if (path === "/api/shared" && method === "GET") return (json(res, 200, sharedRows()), true)
  const la = /^\/api\/long\/(.+)$/.exec(path)
  if (la) {
    const a = actions.get(decodeURIComponent(la[1]))
    return (a ? json(res, 200, a) : json(res, 404, { error: "no such action (the service may have restarted)" }), true)
  }
  const sa = /^\/api\/shared\/([^/]+)\/([^/]+)\/([^/]+)\/([^/]+)$/.exec(path)
  if (sa && method === "POST") {
    const provider = `${decodeURIComponent(sa[1])}/${decodeURIComponent(sa[2])}`
    const r = sharedRows().find((x) => x.provider === provider && x.service === decodeURIComponent(sa[3]))
    const act = sa[4]
    if (!r) return (json(res, 404, { error: `${provider} has no shared service "${sa[3]}"` }), true)
    if (!["sleep", "wake", "restart"].includes(act)) return (json(res, 404, { error: `unknown action "${act}"` }), true)
    if (act === "sleep" && r.sleep_refused) return (json(res, 409, { error: `${provider} can't sleep: ${r.sleep_refused}` }), true)
    const p = previews.find((x) => x.id === provider)!
    const title = `${act[0].toUpperCase()}${act.slice(1)} ${provider}'s ${r.service}`
    const id = startAction(`shared-${act}`, `${provider} ${r.service}`, title, 1800, () => {
      if (act === "sleep") p.state = "sleeping"
      else p.state = "running"
      for (const s of p.services) s.state = p.state === "running" ? "running" : "exited"
      stale("previews", ["/api/previews", `/api/previews/${p.id}`])
      return { message: `${title}: done` }
    })
    return (json(res, 202, { action: id }), true)
  }
  json(res, 404, { error: "not in the mock" })
  return true
}

function startAction(kind: string, target: string, title: string, ms: number, fn: () => { message?: string; error?: string }) {
  const id = `a${++actionN}`
  const a: LongA = { id, kind, target, title, state: "running", message: "", error: "", started: new Date().toISOString() }
  actions.set(id, a)
  setTimeout(() => {
    const r = fn()
    a.ended = new Date().toISOString()
    a.state = r.error ? "failed" : "done"
    a.message = r.message ?? ""
    a.error = r.error ?? ""
  }, ms)
  return id
}

function sharedRows() {
  const unknown = scenario === "docker-unknown"
  return shares.map((sh) => {
    const p = previews.find((x) => x.id === sh.provider)!
    const svc = p.services.find((s) => s.name === sh.service)!
    const asleep = p.state.startsWith("sleeping")
    const users = sh.users
      .filter((u) => previews.some((x) => x.id === u.id))
      .map((u) => {
        const c = previews.find((x) => x.id === u.id)!
        const state = unknown ? "not known" : u.id === "docs-site/old" ? "down (data kept)" : c.state
        return { id: u.id, service: u.service, state, stub: u.stub, hook_error: u.hook_error ?? "" }
      })
    const live = users.filter((u) => !u.state.startsWith("down"))
    const wired = (sh.wired ?? []).filter((w) => previews.some((x) => x.id === w))
    const breaks = [
      ...live.map((u) =>
        u.stub === "inert"
          ? `${u.id}: calls to ${sh.provider}'s ${sh.service} fail (its ${u.service} points there directly)`
          : `${u.id}: its ${u.service} stops answering (the forwarder to ${sh.provider}'s ${sh.service} turns unhealthy)`,
      ),
      ...wired.map((w) => `${w} is wired to ${sh.provider}: its calls there fail`),
    ]
    const refusedBy = [...live.map((u) => u.id)]
    return {
      provider: sh.provider,
      service: sh.service,
      url: `https://${host(p, svc)}`,
      alias: `${sh.service}.${sh.provider.replace("/", "-")}`,
      state: unknown ? "not known" : asleep ? "exited" : svc.state === "running" ? `running${svc.health ? `, ${svc.health}` : ""}` : svc.state,
      provider_state: unknown ? "not known" : p.state,
      asleep,
      users,
      wired,
      breaks,
      sleep_refused: refusedBy.length
        ? `previews use its shared services over Docker's network, which wouldn't wake it: ${refusedBy.join(", ")}`
        : wired.length
          ? `previews are wired to it over Docker's network, which wouldn't wake it: ${wired.join(", ")}`
          : "",
    }
  })
}

function removePlan(p: Pv, data: boolean) {
  const items: { kind: string; name: string; size?: string; bytes?: number }[] = []
  for (const s of p.services) if (s.state !== "missing") items.push({ kind: "container", name: `pv-${project(p)}-${slug(p)}-${s.name}-1` })
  for (const s of p.services) if (!s.internal) items.push({ kind: "link", name: `https://${host(p, s)}` })
  if (p.current) items.push({ kind: "link", name: `https://${project(p)}.localhost` })
  const dataItems = [
    { kind: "volume", name: `pv-${project(p)}-${slug(p)}_db`, size: "1.2GB", bytes: 1.2e9 },
    { kind: "image", name: `${project(p)}-api:${slug(p)}`, size: "840MB", bytes: 8.4e8 },
  ]
  if (data) items.push(...dataItems)
  const users = shares
    .filter((s) => s.provider === p.id)
    .flatMap((s) => s.users.map((u) => `${u.id} uses its ${s.service} for ${u.service}: that stops working until ${p.id} is up again`))
  return {
    id: p.id,
    data,
    items,
    kept: data ? [] : dataItems.map((d) => ({ kind: d.kind, name: d.name })),
    bytes: data ? 2.04e9 : 0,
    hash: `h${data ? 1 : 0}-` + items.map((i) => i.name).join(",").length,
    warnings: users,
  }
}

export function mockApi(): Plugin {
  return {
    name: "alm-preview-mock-api",
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        handle(req, res).then((done) => (done ? undefined : next()), next)
      })
    },
  }
}
