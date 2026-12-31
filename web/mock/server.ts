// A mock of the API for `bun run dev:mock` (dev only, never built into the
// app). It answers like internal/api, with the rare states on purpose:
// a failing preview, one asleep, one waking, and scenarios where Docker or
// the whole API doesn't answer, or the browser isn't signed in.
//
// Switch scenario from the browser or a script:
//   /__mock?s=normal | docker-unknown | api-gone | signed-out
//   /__mock?count=0 | 1 | 40 | sample (how many previews there are)
//             | plan-changed (a remove is refused: the list changed)
//             | remove-fails (the remove runs and fails)
// and add activity: /__mock?activity=busy (a wake running) | empty | sample
// Data: /__mock?data=sizing (Docker's volumes not read yet) | sized
// Doctor: /__mock?doctor=clean (nothing to look at) | sample
// Actions run for a few seconds as activity, with progress lines; a code
// from "Pair another" is redeemed by a pretend browser after 8 s.
import type { IncomingMessage, ServerResponse } from "node:http"
import type { Plugin } from "vite"

type Scenario = "normal" | "docker-unknown" | "api-gone" | "signed-out" | "plan-changed" | "remove-fails"

interface Svc {
  name: string
  state: string
  health?: string
  public?: boolean
  internal?: boolean
  // A manifest service that doesn't speak HTTP (a database on 5432): its
  // link exists, but the API sends no address for it (T-07).
  tcp?: number
  // T-20: a one-shot job the latest up ran (exited 0), or a leftover
  // container and why.
  done?: boolean
  leftover?: string
  // A manifest service that crashed: failed, with Start/Restart, not a
  // leftover ("exited 1").
  failed?: string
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
      // Stopped since checkout takes its sessions from shop/main (T-19):
      // the latest up didn't start it (T-20).
      { name: "sessions-db", state: "exited", internal: true, leftover: "not started by the latest up" },
      // A one-shot setup job the latest up ran to the end (T-20).
      { name: "init-db", state: "exited", internal: true, done: true },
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
      // Crashed: failed, not a leftover (T-20 review).
      { name: "worker", state: "exited", failed: "exited 1" },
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
      { name: "pg", state: "running", health: "healthy", tcp: 5432 },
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
      { name: "vault", state: "running", health: "healthy" },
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
  { provider: "sso/main", service: "vault", users: [{ id: "shop/checkout", service: "vault", stub: "forwarder" }] },
  { provider: "shop/main", service: "api", users: [{ id: "shop/checkout", service: "api", stub: "forwarder" }], wired: ["docs-site/main"] },
  { provider: "shop/main", service: "pg", users: [{ id: "shop/checkout", service: "pg", stub: "forwarder" }] },
  { provider: "shop/search-v2", service: "api", users: [] },
  { provider: "mail/main", service: "mailpit", users: [] },
]

// Each consumer of provider once, with every service it takes from it, as
// the service says it (T-18): "shop/checkout uses keycloak and vault".
const andList = (xs: string[]) => (xs.length < 2 ? xs.join("") : `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`)
function usesOf(provider: string, keep: (id: string) => boolean = () => true): { id: string; services: string[] }[] {
  const out: { id: string; services: string[] }[] = []
  for (const sh of shares.filter((x) => x.provider === provider))
    for (const u of sh.users) {
      if (!keep(u.id)) continue
      let e = out.find((o) => o.id === u.id)
      if (!e) out.push((e = { id: u.id, services: [] }))
      if (!e.services.includes(sh.service)) e.services.push(sh.service)
    }
  return out.sort((a, b) => a.id.localeCompare(b.id))
}
const usesSentence = (u: { id: string; services: string[] }) => `${u.id} uses ${andList(u.services)}`

// Hook runs (T-10): a shop preview's on_create, and sso/main's on_attach
// and on_detach for each user of its services, kept on the provider.
// Hook runs run again from the dashboard (T-28): when.
const rerunAt = new Map<string, string>()
const runID = (hook: string, who: string, svc = "") => `${hook}-${who}-${svc}`.replace(/[^a-z0-9-]/gi, "-")
type HookRun = { id: string; hook: string; for?: string; service?: string; started: string; duration_ms: number; exit: number; error?: string; output: string }
function hookRuns(p: Pv): HookRun[] | undefined {
  if (project(p) === "shop") {
    const failed = p.state.startsWith("failed")
    return [
      {
        id: runID("on_create", p.id),
        hook: "on_create",
        started: rerunAt.get(runID("on_create", p.id)) ?? ago(86_400_000),
        duration_ms: failed ? 940 : 3240,
        exit: failed ? 1 : 0,
        error: failed ? "exit status 1" : undefined,
        output: failed
          ? "creating database shop_" + slug(p) + '\npsql: error: connection to server at "db" (172.18.0.3), port 5432 failed: Connection refused'
          : [
              "creating database shop_" + slug(p),
              "running 14 migrations",
              ...Array.from({ length: 14 }, (_, i) => `  ${String(i + 1).padStart(3, "0")}_step.sql ok`),
              "seeded 120 products",
            ].join("\n"),
      },
    ]
  }
  const mine = shares.filter((sh) => sh.provider === p.id)
  if (!mine.length) return undefined
  return mine.flatMap((sh) =>
    sh.users.map((u) => {
      const detached = u.id === "docs-site/old"
      const failed = !!u.hook_error
      return {
        id: runID(detached ? "on_detach" : "on_attach", u.id, sh.service),
        hook: detached ? "on_detach" : "on_attach",
        for: u.id,
        service: sh.service,
        // One consumer at a time, a service every second or two, as the
        // service runs them.
        started:
          rerunAt.get(runID("on_attach", u.id, sh.service)) ??
          ago((detached ? 3 * 86_400_000 : 5_400_000) + (u.id === "shop/search-v2" ? 120_000 : 0) + (sh.service === "keycloak" ? 1_500 : 0)),
        duration_ms: failed ? 2210 : 860,
        exit: failed ? 22 : 0,
        error: failed ? "exit status 22" : undefined,
        output: failed
          ? `registering client ${u.id} in realm shop\ncurl: (22) The requested URL returned error: 401 <b>Unauthorized</b>`
          : detached
            ? `removing client ${u.id}\nremoved`
            : `registering client ${u.id} in realm shop\nredirect: https://${u.id.split("/")[1]}.${u.id.split("/")[0]}.localhost/*\nclient ready`,
      }
    }),
  )
}

const samplePreviews = previews.slice()

// count=40: many previews over a few projects, in every state.
function manyPreviews(n: number): Pv[] {
  const projects = ["shop", "docs-site", "mail", "billing", "search"]
  const states = ["running", "running", "running", "sleeping", "stopped", "partial (1/2 running)", "failed, running", "starting"]
  return Array.from({ length: n }, (_, i) => {
    const project = projects[i % projects.length]
    const slug = i < projects.length ? "main" : `feat-${String(i).padStart(2, "0")}`
    const state = states[i % states.length]
    return {
      id: `${project}/${slug}`,
      branch: slug === "main" ? "main" : `feat/${slug}`,
      commit: (0xabc0000 + i * 7919).toString(16).slice(0, 7),
      state,
      memory: state === "running" ? `${100 + i * 13}MiB` : undefined,
      error: state.startsWith("failed") ? "api exited 1" : undefined,
      services: [
        { name: "web", state: state === "stopped" ? "exited" : "running", public: true },
        { name: "api", state: state === "stopped" || state.startsWith("partial") ? "exited" : "running", health: "healthy" },
      ],
    }
  })
}

let scenario: Scenario = (process.env.MOCK_SCENARIO as Scenario) || "normal"
let settings = { theme: "system", banner: false, shortcuts: true, sleep_after: "2h" }
const projectSleep: Record<string, string> = { "docs-site": "off" }

interface Act {
  id: string
  kind: string
  target: string
  who: string
  title?: string
  started: string
  finished?: string
  outcome: string
  progress?: string
  message?: string
  error?: string
}
let acts: Act[] = []
let actSeq = 0
const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
function sampleActs(): Act[] {
  return [
    {
      id: "s1",
      kind: "stop",
      target: "docs-site/old",
      who: "extension",
      started: ago(3_600_000),
      finished: ago(3_597_000),
      outcome: "ok",
      message: "docs-site/old stopped",
    },
    {
      id: "s2",
      kind: "start",
      target: "shop/legacy-cart",
      who: "app",
      started: ago(1_800_000),
      finished: ago(1_788_000),
      outcome: "failed",
      error: "<b>docker compose up</b> failed: Bind for 0.0.0.0:5432 failed: port is already allocated",
    },
    {
      id: "s3",
      kind: "sleep",
      target: "shop/payments",
      who: "service",
      started: ago(900_000),
      finished: ago(898_000),
      outcome: "ok",
      message: "autosleep: idle 2h0m0s of 2h0m0s",
    },
    {
      id: "s4",
      kind: "wake",
      target: "shop/main",
      who: "service",
      started: ago(600_000),
      finished: ago(582_000),
      outcome: "ok",
      message: "shop/main is awake",
    },
    {
      id: "s5",
      kind: "shared-restart",
      target: "sso/main keycloak",
      who: "app",
      started: ago(7_200_000),
      finished: ago(7_170_000),
      outcome: "ok",
      message: "keycloak restarted; 2 previews reattached",
    },
    {
      id: "s6",
      kind: "use",
      target: "shop/search-v2",
      who: "cli",
      started: ago(5_400_000),
      finished: ago(5_399_000),
      outcome: "ok",
      message: "shop.localhost now serves shop/search-v2",
    },
    {
      id: "s7",
      kind: "import",
      target: "billing/main",
      title: "Import a database dump",
      who: "cli",
      started: ago(26 * 3_600_000),
      finished: ago(26 * 3_600_000 - 95_000),
      outcome: "failed",
      error: "pg_restore: error: input file appears to be a text format dump",
    },
  ]
}
acts = sampleActs()

const browsers = [
  {
    id: "a1b2c3",
    name: "Chrome · Work",
    origin: "chrome-extension://ljcdbmhjjdimgnpdkfaaehmmomlnkdee",
    store: true,
    created: ago(20 * 86_400_000),
    last_used: ago(120_000),
  },
  { id: "d4e5f6", name: "<i>Brave</i> laptop", origin: "chrome-extension://ocibkcmekoflmdfahcmmldnhlhpbpejn", store: false, created: ago(3 * 86_400_000) },
]
let pending = 0

const progressLines: Record<string, string[]> = {
  share: [
    "docker compose -p pv-{p} up",
    "Container pv-{p}-keycloak-1  Recreate",
    "Container pv-{p}-api-1  Recreate",
    "running on_attach of keycloak on sso/main…",
  ],
  unshare: [
    "running on_detach of keycloak on sso/main…",
    "docker compose -p pv-{p} up",
    "Container pv-{p}-keycloak-1  Recreate",
    "Container pv-{p}-api-1  Recreate",
  ],
  wake: [
    "Container pv-{p}-db-1  Starting",
    "Container pv-{p}-api-1  Starting",
    "Container pv-{p}-web-1  Starting",
    "waiting for services to take connections…",
  ],
  start: ["Container pv-{p}-db-1  Starting", "Container pv-{p}-web-1  Started"],
  stop: ["Container pv-{p}-web-1  Stopping", "Container pv-{p}-db-1  Stopped"],
  sleep: ["Container pv-{p}-web-1  Stopping", "pointing its addresses at the service…"],
  restart: ["stopping…", "Container pv-{p}-web-1  Stopped", "starting…", "Container pv-{p}-web-1  Started"],
}

function titled(a: Act, title: string): Act {
  a.title = title
  return a
}

function startAct(kind: string, target: string, who: string, steps: number, end: () => { message?: string; error?: string }) {
  const a: Act = { id: `m${++actSeq}`, kind, target, who, started: new Date().toISOString(), outcome: "running" }
  acts.unshift(a)
  activityStale(a.id)
  const lines = (progressLines[kind] ?? ["working…"]).map((l) => l.replace("{p}", target.replace("/", "-")))
  let i = 0
  const t = setInterval(() => {
    if (i < steps) {
      a.progress = lines[i % lines.length]
      i++
      activityStale(a.id)
      return
    }
    clearInterval(t)
    const r = end()
    a.finished = new Date().toISOString()
    a.progress = undefined
    a.outcome = r.error ? "failed" : "ok"
    a.error = r.error
    a.message = r.error ? undefined : r.message
    activityStale(a.id)
  }, 1200)
  return a
}

function activityStale(id: string) {
  stale("activity", ["/api/activity", `/api/activity/${id}`])
}

function activityList() {
  const running = acts.filter((a) => a.outcome === "running").reverse()
  const done = acts.filter((a) => a.outcome !== "running")
  return { entries: [...running, ...done].slice(0, 200), running: running.length }
}
const streams = new Set<ServerResponse>()
// The extension popup's stream (/api/events): a whole snapshot per change.
const snapStreams = new Set<ServerResponse>()
type Rule = {
  id: string
  host: string
  host_of: string
  path?: string
  header?: { name: string; value: string }
  cookie?: { name: string; value: string }
  target: string
  target_service: string
  added: string
  project: string
  live: boolean
  waiting?: string
}
const routes: Rule[] = [
  {
    id: "r1",
    host: "shop.localhost",
    host_of: "current",
    header: { name: "X-Preview", value: "search-v2" },
    target: "shop/search-v2",
    target_service: "web",
    added: ago(86_400_000),
    project: "shop",
    live: true,
  },
  {
    id: "r2",
    host: "shop.localhost",
    host_of: "current",
    path: "/api/pay",
    target: "shop/payments",
    target_service: "api",
    added: ago(7_200_000),
    project: "shop",
    live: true,
  },
  {
    id: "r3",
    host: "docs-site.localhost",
    host_of: "current",
    cookie: { name: "preview", value: "old" },
    target: "docs-site/old",
    target_service: "web",
    added: ago(172_800_000),
    project: "docs-site",
    live: false,
    waiting: "docs-site/old is stopped",
  },
]

const slug = (p: Pv) => p.id.split("/")[1]
const project = (p: Pv) => p.id.split("/")[0]
/** The port a provider's shared service listens on, and whether it speaks HTTP. */
function portOf(provider: string, service: string): { port: number; http: boolean } {
  const tcp = previews.find((x) => x.id === provider)?.services.find((v) => v.name === service)?.tcp
  return tcp ? { port: tcp, http: false } : { port: 8080, http: true }
}
const host = (p: Pv, s: Svc) => (s.public ? `${slug(p)}.${project(p)}.localhost` : `${s.name}.${slug(p)}.${project(p)}.localhost`)

function row(p: Pv) {
  const urls: Record<string, string> = {}
  for (const s of p.services) if (!s.internal && !s.tcp) urls[s.name] = `https://${host(p, s)}`
  return {
    id: p.id,
    project: project(p),
    dir: `${home}/${project(p)}-${slug(p)}`,
    branch: p.branch,
    commit: p.commit,
    state: p.state,
    current: !!p.current,
    urls,
    url: p.services.filter((s) => s.public).map((s) => urls[s.name])[0],
    memory: p.memory,
    services_up: p.services.filter((s) => s.state === "running").length,
    services_total: p.services.length,
    trouble: troubleOf(p),
  }
}

// Like the API: what is wrong, only while the preview fails.
function troubleOf(p: Pv): string | undefined {
  if (!/^(failed|unhealthy|partial)/.test(p.state)) return undefined
  const sick = p.services.find((s) => s.health === "unhealthy")
  if (sick) return `${sick.name} unhealthy`
  const down = p.services.find((s) => s.state !== "running")
  if (down) return `${down.name} exited 1 · 3 min ago`
  return p.error
}

// sso/main held sso.localhost, but alm's link is gone (T-25 review).
const staleHolder: Record<string, string> = { sso: "sso/main" }

// The preview PROJECT.localhost shows, as the Routing page has it (T-25).
function holderOf(p: Pv): string | undefined {
  return hostRows().find((h) => h.current && h.project === project(p))?.id
}

// Why Use can't point the project's address at p, as the real API says it.
function whyNotUse(p: Pv): string | undefined {
  const pub = p.services.find((s) => s.public)
  if (!pub) return "It has no public service: its manifest marks none `public: true`"
  const from = shares.find((sh) => sh.users.some((u) => u.id === p.id && u.service === pub.name))
  if (from) return `Its public service ${pub.name} is ${from.provider}'s`
  if (pub.state === "missing") return `It has no ${pub.name} container: start it first`
  return undefined
}

function status(p: Pv) {
  const name = `pv-${project(p)}-${slug(p)}`
  // What it takes from other previews, and who takes from it (from `shares`).
  const taken = shares.flatMap((sh) => sh.users.filter((u) => u.id === p.id).map((u) => ({ sh, u })))
  const shareMap = Object.fromEntries(
    taken.map(({ sh, u }) => {
      const prov = previews.find((x) => x.id === sh.provider)
      return [
        u.service,
        {
          provider: sh.provider,
          provider_service: sh.service,
          alias: `${sh.service}.${sh.provider.replace("/", "-")}`,
          port: portOf(sh.provider, sh.service).port,
          host: prov ? host(prov, { name: sh.service, state: "running" }) : "",
          stub: u.stub,
          attached: u.hook_error ? undefined : ago(3_600_000),
          hook_error: u.hook_error,
        },
      ]
    }),
  )
  const consumers = shares
    .filter((sh) => sh.provider === p.id)
    .flatMap((sh) =>
      sh.users.map((u) => ({
        consumer: u.id,
        service: u.service,
        provider: p.id,
        provider_service: sh.service,
        alias: `${sh.service}.${p.id.replace("/", "-")}`,
        port: portOf(p.id, sh.service).port,
        host: host(p, { name: sh.service, state: "running" }),
        stub: u.stub,
        attached: u.hook_error ? undefined : ago(3_600_000),
        hook_error: u.hook_error,
      })),
    )
  const svc = (s: Svc) => ({
    name: s.name,
    container: s.state === "missing" ? undefined : `${name}-${s.name}-1`,
    state: s.state,
    health: s.health,
    host_port: s.state === "running" ? `127.0.0.1:${52000 + s.name.length * 7}` : undefined,
    url: s.tcp ? "" : `https://${host(p, s)}`,
    network: s.tcp ? `${s.name}:${s.tcp}` : undefined,
    link: p.state.startsWith("sleeping") ? "down" : "up",
    public: s.public,
    done: s.done,
    failed: s.failed,
  })
  const own = p.services.filter((s) => !s.internal).map(svc)
  const fromShares = taken
    .filter(({ u }) => !p.services.some((s) => s.name === u.service))
    .map(({ sh, u }) => ({
      name: u.service,
      container: `${name}-${u.service}-1`,
      state: "running",
      health: "healthy",
      url: portOf(sh.provider, sh.service).http ? `https://${shareMap[u.service].host}` : "",
      network: portOf(sh.provider, sh.service).http ? undefined : `${shareMap[u.service].alias}:${shareMap[u.service].port}`,
      link: `shared from ${sh.provider}`,
    }))
  return {
    id: p.id,
    dir: `${home}/${project(p)}-${slug(p)}`,
    branch: p.branch,
    commit: p.commit,
    compose_project: name,
    state: p.state,
    error: p.error,
    current: holderOf(p) === p.id,
    current_url: holderOf(p) === p.id ? `https://${project(p)}.localhost` : undefined,
    project_host: `${project(p)}.localhost`,
    project_holder: holderOf(p),
    project_stale: holderOf(p) ? undefined : staleHolder[project(p)],
    use_why: holderOf(p) === p.id ? undefined : whyNotUse(p),
    services: [...own, ...fromShares],
    network_only: p.services
      .filter((s) => s.internal)
      .map((s) => ({ name: s.name, container: `${name}-${s.name}-1`, state: s.state, health: s.health, url: "", link: "network only", done: s.done })),
    leftovers: leftoversOf(p),
    volumes: [`${name}_data`, ...(p.services.some((s) => s.internal) ? [`${name}_db`] : [])],
    updated: ago(2 * 3_600_000),
    shares: taken.length ? shareMap : undefined,
    consumers: consumers.length ? consumers : undefined,
    hook_runs: hookRuns(p),
    hooks:
      project(p) === "shop"
        ? [
            { name: "on_create", run: "./scripts/seed-db.sh", ran: p.state.startsWith("failed") ? undefined : ago(86_400_000) },
            { name: "on_purge", run: "./scripts/drop-shared-db.sh" },
          ]
        : p.id === "sso/main"
          ? [
              { name: "on_attach", run: "./scripts/add-client.sh" },
              { name: "on_detach", run: "./scripts/remove-client.sh" },
            ]
          : undefined,
  }
}

/** A preview's leftover containers (T-20), as the API sends them. */
function leftoversOf(p: Pv) {
  const name = `pv-${project(p)}-${slug(p)}`
  const l =
    p.state === "running" ? p.services.filter((s) => s.leftover).map((s) => ({ container: `${name}-${s.name}-1`, service: s.name, why: s.leftover ?? "" })) : []
  return l.length ? l : undefined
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

type HostRow = {
  host: string
  id: string
  project: string
  slug: string
  service: string
  public?: boolean
  current?: boolean
  shared?: boolean
  fixed?: boolean
  no_http?: boolean
}

function hostRows(): HostRow[] {
  const hosts: HostRow[] = previews.flatMap((p) =>
    p.services
      .filter((s) => !s.internal)
      .map((s) =>
        // sso's manifest gives keycloak a fixed address (host: keycloak).
        p.id === "sso/main" && s.name === "keycloak"
          ? { host: "keycloak.sso.localhost", id: p.id, project: "sso", slug: "main", service: s.name, fixed: true }
          : { host: host(p, s), id: p.id, project: project(p), slug: slug(p), service: s.name, public: s.public, no_http: s.tcp ? true : undefined },
      ),
  )
  for (const p of previews.filter((x) => x.current))
    hosts.push({ host: `${project(p)}.localhost`, id: p.id, project: project(p), slug: slug(p), service: "web", public: true, current: true, fixed: true })
  if (previews.some((x) => x.id === "docs-site/main") && !previews.some((x) => x.current && project(x) === "docs-site"))
    hosts.push({
      host: "docs-site.localhost",
      id: "docs-site/main",
      project: "docs-site",
      slug: "main",
      service: "web",
      public: true,
      current: true,
      fixed: true,
    })
  return hosts.sort((a, b) => a.host.localeCompare(b.host))
}

function snapshot() {
  const hosts: HostRow[] = hostRows()
  hosts.push({ host: "api.main.shop.localhost", id: "shop/main", project: "shop", slug: "main", service: "api", shared: true })
  return { previews: previews.map(row), hosts, routes }
}

// The Routing page's lookup, in the order alm's proxy picks a rule: the
// longest path, then a header, then a cookie (preview's resolve.go).
// http:// is redirected to https first, as alm's proxy does (alm proxy match).
function resolve(raw: string, headerArgs: string[]) {
  const r = resolveAddr(raw, headerArgs)
  if (!("error" in r) && r.link && raw.trim().startsWith("http://")) return { ...r, redirect: raw.trim().replace(/^http:/, "https:") }
  return r
}

function resolveAddr(raw: string, headerArgs: string[]) {
  let u: URL
  try {
    if (!raw.trim()) throw new Error()
    u = new URL(raw.includes("://") ? raw.trim() : `https://${raw.trim()}`)
  } catch {
    return { error: `${JSON.stringify(raw)}: not an address` }
  }
  const hostname = u.hostname.toLowerCase()
  const path = u.pathname || "/"
  const headers = headerArgs.map((h) => h.split(/:\s*/)).map(([n, v]) => [n.toLowerCase(), v ?? ""])
  const owner = hostRows().find((h) => h.host === hostname)
  const rules = routes.filter((r) => r.host === hostname && r.live)
  if (!owner && rules.length === 0) return { host: hostname, path, link: false, skipped: [], why: `alm's proxy has no link for ${hostname}` }
  const under = (r: Rule) => !r.path || path === r.path || path.startsWith(r.path + "/")
  const hasHeader = (r: Rule) => !r.header || headers.some(([n, v]) => n === r.header!.name.toLowerCase() && v === r.header!.value)
  const hasCookie = (r: Rule) => !r.cookie
  const matches = (r: Rule) => under(r) && hasHeader(r) && hasCookie(r)
  const rank = (r: Rule) => [(r.path ?? "").length, r.header ? 1 : 0, r.cookie ? 1 : 0]
  let best: Rule | undefined
  for (const r of rules.filter(matches)) {
    const [a, b] = [rank(r), best && rank(best)]
    if (!b || a[0] > b[0] || (a[0] === b[0] && (a[1] > b[1] || (a[1] === b[1] && a[2] > b[2])))) best = r
  }
  const view = (r: Rule, note = "") => ({ id: r.id, path: r.path, header: r.header, cookie: r.cookie, target: r.target, note: note || undefined })
  const skipped = rules
    .filter((r) => r !== best)
    .map((r) =>
      view(
        r,
        !under(r)
          ? `only under ${r.path}`
          : !hasHeader(r)
            ? `needs the header ${r.header!.name}: ${r.header!.value}`
            : !hasCookie(r)
              ? `needs the cookie ${r.cookie!.name}=${r.cookie!.value}`
              : "another rule comes first (longest path, then header, then cookie)",
      ),
    )
  const id = best ? best.target : owner!.id
  const service = best ? best.target_service : owner!.service
  const p = previews.find((x) => x.id === id)
  if (!p) return { host: hostname, path, link: true, rule: best && view(best), skipped, why: `its rule leads to ${id}, which no longer exists` }
  const running = p.state.startsWith("running")
  const container = `pv-${project(p)}-${slug(p)}-${service}-1`
  return {
    host: hostname,
    path,
    link: true,
    rule: best && view(best),
    skipped,
    preview: p.id,
    state: scenario === "docker-unknown" ? "not known" : p.state,
    wakes: p.state.startsWith("sleeping") || undefined,
    service,
    container: scenario === "docker-unknown" ? undefined : container,
    host_port: running && scenario !== "docker-unknown" ? `127.0.0.1:${41000 + ((container.length * 37) % 900)}` : undefined,
    source: "docker",
    target: `${container}:80`,
  }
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

// Services without sample lines say something plain; an unhealthy one fails now and then.
const plain = ["GET /health 200 2ms", "worker tick: 0 jobs due", "cache hit ratio 0.97", "listening on :8080", "flushed 12 metrics"]
function line(p: Pv, t: number, i: number) {
  const names = p.services.map((s) => s.name)
  const s = names[i % names.length] ?? "web"
  const svc = p.services.find((x) => x.name === s)
  const texts: string[] =
    s in sample ? sample[s as keyof typeof sample] : svc?.health === "unhealthy" ? [...plain, "ERROR health check timed out after 5s"] : plain
  return { s, t: new Date(t).toISOString(), m: texts[Math.floor(i / names.length) % texts.length] }
}

// A big project for the logs tab: 30 services, a few in trouble (/__mock?big=1).
const bigNames = [
  "gateway",
  "auth",
  "users",
  "orders",
  "cart",
  "catalog",
  "search",
  "inventory",
  "pricing",
  "payments",
  "invoices",
  "ledger",
  "notify",
  "email",
  "sms",
  "push",
  "scheduler",
  "worker-1",
  "worker-2",
  "worker-3",
  "reports",
  "exports",
  "imports",
  "media",
  "thumbs",
  "admin",
  "web",
  "api",
  "db",
  "cache",
]
const bigPreview: Pv = {
  id: "billing/main",
  branch: "main",
  commit: "b16b00b",
  state: "unhealthy (1)",
  memory: "2.1GiB",
  services: bigNames.map((name) => ({
    name,
    state: name === "exports" ? "exited" : name === "thumbs" ? "starting" : "running",
    health: name === "orders" ? "unhealthy" : name === "db" || name === "cache" ? "healthy" : undefined,
    public: name === "web",
  })),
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
    const doc = url.searchParams.get("doctor")
    if (doc) doctorClean = doc === "clean"
    const data = url.searchParams.get("data")
    if (data) sizing = data === "sizing"
    const act = url.searchParams.get("activity")
    if (act === "empty") acts = []
    if (act === "sample") acts = sampleActs()
    if (act === "busy") startAct("wake", "docs-site/new-nav", "extension", 1000, () => ({ message: "docs-site/new-nav is awake" }))
    if (act) activityStale("x")
    const big = url.searchParams.get("big")
    if (big) {
      const at = previews.findIndex((p) => p.id === bigPreview.id)
      if (big === "1" && at < 0) previews.push(bigPreview)
      if (big === "0" && at >= 0) previews.splice(at, 1)
      stale("previews", ["/api/previews", `/api/previews/${bigPreview.id}`])
    }
    const count = url.searchParams.get("count")
    if (count) {
      const next = count === "sample" ? samplePreviews : count === "1" ? samplePreviews.slice(0, 1) : manyPreviews(Number(count) || 0)
      previews.splice(0, previews.length, ...next)
      stale("previews", ["/api/previews", "/api/shared"])
    }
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
      `(function(){var t=${JSON.stringify(settings.theme)};var d=t==="dark"||(t==="system"&&window.matchMedia("(prefers-color-scheme: dark)").matches);var e=document.documentElement;e.classList.toggle("dark",d);e.dataset.theme=t;e.style.colorScheme=d?"dark":"light"})();`,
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
      const b = JSON.parse((await readBody(req)) || "{}") as Partial<typeof settings>
      if (b.theme && !["light", "dark", "system"].includes(b.theme)) return (json(res, 400, { error: "theme is light, dark or system" }), true)
      if (b.sleep_after !== undefined && !/^(off|0|(\d+(h|m))+)$/.test(b.sleep_after))
        return (json(res, 400, { error: `sleep_after "${b.sleep_after}": give a duration like 30m or 4h, or off` }), true)
      settings = { ...settings, ...b }
      if (settings.sleep_after === "0") settings.sleep_after = "off"
      stale("settings", ["/api/settings", "/api/autosleep"])
    }
    return (json(res, 200, settings), true)
  }
  // A project's own autosleep (T-27); docs-site never sleeps.
  const autosleep = () => ({ default: settings.sleep_after, projects: { ...projectSleep } })
  if (path === "/api/autosleep" && method === "GET") return (json(res, 200, autosleep()), true)
  const as = /^\/api\/autosleep\/([^/]+)$/.exec(path)
  if (as && method === "PUT") {
    const name = decodeURIComponent(as[1])
    const v = (JSON.parse((await readBody(req)) || "{}") as { sleep_after?: string }).sleep_after
    if (!/^[a-z0-9-]+$/.test(name)) return (json(res, 400, { error: `"${name}" is not a project name` }), true)
    if (v === undefined || !/^(default|off|0|(\d+(h|m))+)$/.test(v))
      return (json(res, 400, { error: `sleep_after "${v ?? ""}": give a duration like 30m or 4h, off, or default` }), true)
    if (v === "default") delete projectSleep[name]
    else projectSleep[name] = v === "0" ? "off" : v
    stale("settings", ["/api/autosleep"])
    return (json(res, 200, autosleep()), true)
  }
  if (path === "/api/activity") return (json(res, 200, activityList()), true)
  if (path.startsWith("/api/activity/")) {
    const a = acts.find((x) => x.id === path.slice("/api/activity/".length))
    return (a ? json(res, 200, a) : json(res, 404, { error: "no such activity (the log is kept while the service runs)" }), true)
  }
  if (path === "/api/pairing" && method === "GET") return (json(res, 200, { browsers, pending }), true)
  if (path === "/api/pairing/code" && method === "POST") {
    const abc = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
    const pick = () => abc[Math.floor(Math.random() * abc.length)]
    const code = `${pick()}${pick()}${pick()}${pick()}-${pick()}${pick()}${pick()}${pick()}`
    pending++
    setTimeout(() => {
      pending = Math.max(0, pending - 1)
      browsers.push({
        id: Math.random().toString(16).slice(2, 8),
        name: "Chrome · Home",
        origin: "chrome-extension://ljcdbmhjjdimgnpdkfaaehmmomlnkdee",
        store: true,
        created: new Date().toISOString(),
      })
      stale("pairing", ["/api/pairing"])
    }, 8000)
    stale("pairing", ["/api/pairing"])
    return (json(res, 200, { code, expires: new Date(Date.now() + 5 * 60_000).toISOString() }), true)
  }
  const unpair = /^\/api\/pairing\/([^/]+)$/.exec(path)
  if (unpair && method === "DELETE") {
    const i = browsers.findIndex((b) => b.id === decodeURIComponent(unpair[1]))
    if (i < 0) return (json(res, 404, { error: `no paired client with ID ${unpair[1]} (see \`alm pv pair ls\`)` }), true)
    browsers.splice(i, 1)
    stale("pairing", ["/api/pairing"])
    return (json(res, 200, { removed: unpair[1] }), true)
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
  if (path === "/api/routes" && method === "GET") return (json(res, 200, routes), true)
  if (path === "/api/data" && method === "GET") return (json(res, 200, storeList()), true)
  if (path.startsWith("/api/data/") && method === "DELETE") {
    const id = decodeURIComponent(path.slice("/api/data/".length))
    const s = storeList().stores.find((x) => x.id === id) as { id: string; name?: string; kind?: string; owner?: string; owner_down?: boolean } | undefined
    if (!s) return (json(res, 409, { error: `Docker has no volume ${id.replace(/^volume:/, "")}` }), true)
    if (s.kind !== "volume") return (json(res, 409, { error: `only volumes can be deleted here; ${id} is kept in a shared service: drop it there` }), true)
    const owner = s.owner ? previews.find((p) => p.id === s.owner) : undefined
    if (owner && !s.owner_down && owner.state !== "stopped")
      return (
        json(res, 409, { error: `${owner.id} ${owner.state === "sleeping" ? "is asleep and wakes on the next request" : "is running"}: stop it first` }),
        true
      )
    await new Promise((r) => setTimeout(r, 500))
    deletedData.add(id)
    stale("previews", ["/api/data", "/api/doctor"])
    const msg = `deleted volume ${s.name}${owner ? ` of ${owner.id}` : ""}`
    return (json(res, 200, { message: msg, activity: startAct("data-delete", s.name ?? id, "app", 1, () => ({ message: msg })).id }), true)
  }
  // Doctor's fixes (T-22): approve a changed manifest, gc.
  if (path === "/api/gc" && method === "GET") return (json(res, 200, gcPlan()), true)
  if (path === "/api/gc" && method === "POST") {
    const b = JSON.parse((await readBody(req)) || "{}") as { hash?: string }
    const plan = gcPlan()
    if (!b.hash) return (json(res, 400, { error: "hash is required: the plan's, from GET /api/gc" }), true)
    if (b.hash !== plan.hash)
      return (json(res, 409, { error: "what this removes changed since the list was shown; nothing was removed: look at the list again" }), true)
    const id = startAction("gc", "gc", "Remove previews whose folder or branch is gone, data included", 2400, () => {
      for (const d of plan.previews) {
        const i = previews.findIndex((p) => p.id === d.id)
        if (i >= 0) previews.splice(i, 1)
      }
      stale("previews", ["/api/previews", "/api/doctor", "/api/data"])
      return { message: `removed ${plan.previews.length} stale preview(s)` }
    })
    return (json(res, 202, { action: id }), true)
  }
  if (path === "/api/doctor" && method === "GET") return (json(res, 200, doctorReport(url.searchParams.get("fresh") === "1")), true)
  if (path === "/api/routes/resolve" && method === "GET") {
    const r = resolve(url.searchParams.get("url") ?? "", url.searchParams.getAll("header"))
    return (json(res, "error" in r ? 400 : 200, r), true)
  }
  if (path === "/api/routes/remove" && method === "POST") {
    const b = JSON.parse((await readBody(req)) || "{}") as { rules: string[] }
    const removed = routes.filter((r) => b.rules.includes(r.id))
    for (const r of removed) routes.splice(routes.indexOf(r), 1)
    stale("previews", ["/api/previews", "/api/routes"])
    return (json(res, 200, { removed }), true)
  }
  if (path === "/api/routes" && method === "POST") {
    const b = JSON.parse((await readBody(req)) || "{}") as { id: string; to: string; header?: string; cookie?: string; path?: string; current?: boolean }
    const p = previews.find((x) => x.id === b.id)
    if (!p) return (json(res, 404, { error: `no preview ${b.id}` }), true)
    if (!b.to || !(b.header || b.cookie || b.path)) return (json(res, 400, { error: "id, to and a path, header or cookie are required" }), true)
    const [to, toService] = b.to.split(".")
    const match = (s: string | undefined, sep: RegExp) => (s ? (([name, value]) => ({ name, value }))(s.split(sep)) : undefined)
    const rule = {
      id: `r${routes.length + 1}`,
      host: b.current ? `${project(p)}.localhost` : `${slug(p)}.${project(p)}.localhost`,
      host_of: b.current ? "current" : b.id,
      path: b.path,
      header: match(b.header, /:\s*/),
      cookie: match(b.cookie, /=/),
      target: to,
      target_service: toService ?? "web",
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
    // Use a shared service, or run its own (T-23): an up, so it runs a while.
    const sw = rest ? /^services\/([^/]+)\/(share|unshare)$/.exec(rest) : null
    if (method === "POST" && sw) {
      const svc = decodeURIComponent(sw[1])
      const busy = acts.find((a) => a.target === p.id && a.outcome === "running")
      if (busy) return (json(res, 409, { error: `${p.id} is busy: ${busy.kind} is running`, activity: busy.id }), true)
      const using = shares.find((sh) => sh.users.some((u) => u.id === p.id && u.service === svc))
      let title: string
      let done: () => string
      if (sw[2] === "share") {
        const b = JSON.parse((await readBody(req)) || "{}") as { provider?: string; service?: string }
        if (!b.provider) return (json(res, 400, { error: "provider is required: the preview whose service to use (PROJECT/SLUG)" }), true)
        const psvc = b.service || svc
        const to = shares.find((sh) => sh.provider === b.provider && sh.service === psvc)
        if (b.provider === p.id) return (json(res, 409, { error: "a preview can't use its own service" }), true)
        if (!to) return (json(res, 409, { error: `${b.provider}'s ${psvc} isn't shareable` }), true)
        if (to === using) return (json(res, 409, { error: `${p.id} already uses ${b.provider}'s ${psvc}` }), true)
        title = `Use ${b.provider}'s ${psvc} in ${p.id}`
        done = () => {
          if (using) using.users = using.users.filter((u) => !(u.id === p.id && u.service === svc))
          to.users.push({ id: p.id, service: svc, stub: "forwarder" })
          return `${p.id} now uses ${b.provider}'s ${psvc}`
        }
      } else {
        if (!using) return (json(res, 409, { error: `${p.id} doesn't use a shared ${svc}` }), true)
        title = `Run its own ${svc} in ${p.id}`
        done = () => {
          using.users = using.users.filter((u) => !(u.id === p.id && u.service === svc))
          if (!p.services.some((x) => x.name === svc)) p.services.push({ name: svc, state: "running" })
          return `${p.id} runs its own ${svc} again`
        }
      }
      const act = titled(
        startAct(sw[2], p.id, "app", 4, () => {
          const message = done()
          stale("previews", ["/api/previews", `/api/previews/${p.id}`, "/api/shared"])
          return { message }
        }),
        title,
      )
      return (json(res, 202, { activity: act.id, running: true }), true)
    }
    // Run a failed hook again (T-28): search-v2's on_attach works this
    // time; on_create runs only on a preview that is up.
    const rr = /^hook-runs\/([^/]+)\/rerun$/.exec(rest)
    if (rr && method === "POST") {
      const run = (hookRuns(p) ?? []).find((r) => r.id === decodeURIComponent(rr[1]))
      if (!run) return (json(res, 409, { error: `${p.id} has no hook run "${rr[1]}" (it keeps the last 20)` }), true)
      const what = run.for ? `${run.hook} of ${run.service} for ${run.for}` : `${run.hook} of ${p.id}`
      if (run.hook !== "on_create" && run.hook !== "on_attach")
        return (json(res, 409, { error: `${what} can't run again: ${run.hook} runs when a share ends or data is deleted, not again from here` }), true)
      if (run.hook === "on_create" && !p.state.startsWith("running"))
        return (json(res, 409, { error: `${what} can't run again: ${p.id} is ${p.state}: it runs again on the next up` }), true)
      const id = startAction("hook-rerun", p.id, `Run ${what} again`, 2400, () => {
        rerunAt.set(run.id, new Date().toISOString())
        stale("previews", ["/api/previews", `/api/previews/${p.id}`, "/api/shared", "/api/doctor"])
        if (run.hook === "on_create")
          return { error: `${run.hook} of ${p.id} failed: exit status 1: psql: error: connection to server at "db" port 5432 failed` }
        for (const sh of shares) for (const u of sh.users) if (sh.provider === p.id && u.id === run.for && sh.service === run.service) delete u.hook_error
        return { message: `${what} ran again and worked` }
      })
      return (json(res, 202, { action: id }), true)
    }
    // Approve a changed manifest (T-22): the diff first, then its hash.
    if (rest === "trust" && method === "GET") return (json(res, 200, trustPlan(p.id)), true)
    if (rest === "trust" && method === "POST") {
      const b = JSON.parse((await readBody(req)) || "{}") as { hash?: string }
      if (!b.hash) return (json(res, 400, { error: "hash is required: the plan's, from GET …/trust" }), true)
      const plan = trustPlan(p.id)
      if (b.hash !== plan.hash)
        return (json(res, 409, { error: `${plan.manifest} changed again since it was shown; nothing was approved: look at it again` }), true)
      approved.add(p.id)
      stale("previews", ["/api/doctor"])
      const msg = `trusted ${plan.manifest}; ${p.id} can come up again`
      return (json(res, 200, { message: msg, activity: startAct("trust", p.id, "app", 1, () => ({ message: msg })).id }), true)
    }
    // Remove leftover containers (T-20): each must still be one.
    if (method === "POST" && rest === "leftovers") {
      const b = JSON.parse((await readBody(req)) || "{}") as { containers?: string[] }
      if (!b.containers?.length) return (json(res, 400, { error: "containers is required" }), true)
      const left = leftoversOf(p) ?? []
      const not = b.containers.find((c) => !left.some((l) => l.container === c))
      if (not) return (json(res, 409, { error: `${not} isn't a leftover container of ${p.id} (any more)` }), true)
      await new Promise((r) => setTimeout(r, 600))
      p.services = p.services.filter((s) => !left.some((l) => l.service === s.name && b.containers?.includes(l.container)))
      stale("previews", ["/api/previews", `/api/previews/${p.id}`, "/api/doctor"])
      const n = b.containers.length
      const msg = `removed ${n === 1 ? "1 leftover container" : `${n} leftover containers`} of ${p.id}: ${b.containers.join(", ")} (named volumes kept)`
      return (json(res, 200, { message: msg, activity: startAct("leftovers-remove", p.id, "app", 1, () => ({ message: msg })).id }), true)
    }
    // One service at a time (T-19).
    const sv = rest ? /^services\/([^/]+)\/([^/]+)$/.exec(rest) : null
    if (method === "POST" && sv) {
      const svc = p.services.find((x) => x.name === decodeURIComponent(sv[1]))
      const action = sv[2]
      const done: Record<string, string> = { start: "started", stop: "stopped", restart: "restarted", remove: "removed" }
      if (!(action in done)) return (json(res, 404, { error: `unknown service action "${action}"` }), true)
      if (!svc) return (json(res, 409, { error: `${p.id} has no container for ${sv[1]}` }), true)
      const up = svc.state === "running"
      if ((action === "start" && up) || (action === "remove" && up) || (action === "stop" && !up))
        return (
          json(res, 409, {
            error: `${p.id}'s ${svc.name} ${up ? (action === "start" ? "is already running" : "is running: stop it first") : "isn't running"}`,
          }),
          true
        )
      await new Promise((r) => setTimeout(r, 600))
      if (action === "remove") p.services.splice(p.services.indexOf(svc), 1)
      else svc.state = action === "stop" ? "exited" : "running"
      stale("previews", ["/api/previews", `/api/previews/${p.id}`])
      const msg = `${p.id}'s ${svc.name} ${done[action]}${action === "remove" ? ` (container pv-${project(p)}-${slug(p)}-${svc.name}-1; its volumes stay)` : ""}`
      return (
        json(res, 200, {
          message: msg,
          activity: titled(
            startAct(`service-${action}`, p.id, "app", 1, () => ({ message: msg })),
            svc.name,
          ).id,
        }),
        true
      )
    }
    if (method === "POST" && rest === "use") {
      const why = whyNotUse(p)
      if (why) return (json(res, 400, { error: why }), true)
      const was = holderOf(p)
      for (const x of previews) if (project(x) === project(p)) x.current = x.id === p.id
      delete staleHolder[project(p)]
      const msg = `https://${project(p)}.localhost → ${p.id} (${p.services.find((s) => s.public)?.name})`
      const act = startAct("use", p.id, "app", 1, () => ({ message: msg }))
      stale("previews", ["/api/previews", `/api/previews/${p.id}`, ...(was ? [`/api/previews/${was}`] : [])])
      return (json(res, 200, { message: msg, activity: act.id }), true)
    }
    if (method === "POST" && rest) {
      const action = rest
      const to: Record<string, string> = { stop: "stopped", start: "running", sleep: "sleeping", wake: "running", restart: "running" }
      if (!(action in to)) return (json(res, 404, { error: `unknown action "${action}"` }), true)
      const busy = acts.find((a) => a.target === p.id && a.outcome === "running")
      if (busy) return (json(res, 409, { error: `${p.id} is busy: ${busy.kind} is running`, activity: busy.id }), true)
      let finish: (r: { message?: string; error?: string }) => void = () => {}
      const done = new Promise<{ message?: string; error?: string }>((ok) => (finish = ok))
      const act = startAct(action, p.id, "app", action === "wake" || action === "restart" ? 4 : 2, () => {
        const r =
          p.id === "shop/legacy-cart" && (action === "start" || action === "restart")
            ? { error: "docker compose start: Bind for 0.0.0.0:5432 failed: port is already allocated" }
            : { message: `${p.id} ${action === "wake" ? "is awake" : to[action]}` }
        if (!r.error) {
          p.state = to[action]
          for (const s of p.services) if (s.state !== "missing") s.state = p.state === "running" ? "running" : "exited"
          stale("previews", ["/api/previews", `/api/previews/${p.id}`])
        }
        finish(r)
        return r
      })
      const idOf = act.id
      if (url.searchParams.get("wait") === "0") return (json(res, 202, { activity: idOf, running: true }), true)
      const r = await done
      if (r.error) return (json(res, 500, { error: r.error, activity: idOf }), true)
      return (json(res, 200, { message: r.message, activity: idOf }), true)
    }
  }
  if (path === "/api/shared" && method === "GET") return (json(res, 200, sharedRows()), true)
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
  // Runs as an activity entry, like the real service's long actions.
  const a = startAct(kind, target, "app", Math.max(1, Math.round(ms / 1200)), fn)
  a.title = title
  return a.id
}

// The Data page (T-12): volumes of three projects' previews, one left by a
// removed preview, and areas in shared services, named or guessed.
const GB = 1_000_000_000
const MB = 1_000_000
let sizing = false // /__mock?data=sizing: Docker's volumes not read yet
// Volumes deleted from the Data page (T-21).
const deletedData = new Set<string>()

function storeList() {
  const has = (id: string) => previews.some((p) => p.id === id)
  const vol = (name: string, owner: string, size: number, extra: object = {}) => ({
    id: `volume:${name}`,
    name,
    kind: "volume",
    key: name.split("_").at(-1),
    ...(owner ? { owner, removal: "deleted" } : { removal: "none" }),
    ...(sizing ? {} : { size: Math.round(size) }),
    ...extra,
  })
  const drop = "./scripts/drop-shared-db.sh"
  const area = (kind: string, provider: string, service: string, name: string, owner: string, purge?: string, extra: object = {}) => ({
    id: `${kind}:${provider}:${service}:${name}`,
    name,
    kind,
    owner,
    provider,
    service,
    ...(has(provider) ? {} : { provider_gone: true }),
    ...(purge ? { removal: "on_purge", purge } : { removal: "kept" }),
    since: ago(6 * 86_400_000),
    ...extra,
  })
  const all: { id: string; owner?: string; owner_down?: boolean }[] = [
    vol("pv-shop-checkout_data", "shop/checkout", 340 * MB),
    vol("pv-shop-checkout_db", "shop/checkout", 1.2 * GB),
    vol("pv-shop-main_data", "shop/main", 880 * MB),
    vol("pv-shop-main_pg", "shop/main", 2.1 * GB),
    vol("pv-shop-search-v2_data", "shop/search-v2", 120 * MB),
    vol("pv-sso-main_keycloak-db", "sso/main", 410 * MB),
    vol("pv-sso-main_vault", "sso/main", 18 * MB),
    vol("pv-docs-site-main_data", "docs-site/main", 64 * MB),
    vol("pv-docs-site-main_mongo", "docs-site/main", 230 * MB),
    vol("pv-mail-main_mailpit", "mail/main", 9 * MB),
    vol("pv-docs-site-old_data", "docs-site/old", 0, { owner_down: true }), // removed without its data
    ...(sizing
      ? []
      : [
          vol("pv-shop-old-cart_db", "", 1.4 * GB, { owner_gone: "pv-shop-old-cart" }),
          vol("pv-shop-old-cart_cache", "", 220 * MB, { owner_gone: "pv-shop-old-cart" }),
        ]),
    area("postgres", "shop/main", "pg", "shop_checkout", "shop/checkout", drop),
    area("postgres", "shop/main", "pg", "shop_search_v2", "shop/search-v2", drop),
    area("clickhouse", "shop/main", "events", "events_checkout", "shop/checkout", undefined, { guessed: true }),
    area("mongo", "docs-site/main", "content", "docs_new_nav", "docs-site/new-nav", undefined, { guessed: true }),
    area("vault", "sso/main", "vault", "secret/shop/checkout", "shop/checkout", drop),
    area("vault", "sso/main", "vault", "secret/shop/search-v2", "shop/search-v2", drop),
  ]
  return {
    stores: all.filter((s) => !deletedData.has(s.id) && (!s.owner || s.owner_down || has(s.owner))),
    ...(sizing ? {} : { sized_at: ago(3 * 60_000) }),
  }
}

// Doctor's fixes (T-22).
const approved = new Set<string>()
function trustPlan(id: string) {
  const dir = `${home}/${id.split("/")[0]}`
  const lines = [
    { op: " ", text: "env:" },
    { op: " ", text: "  API_URL: '{{url.api}}'" },
    { op: " ", text: "hooks:" },
    { op: "-", text: "  on_create: ./scripts/seed.sh" },
    { op: "+", text: "  on_create: ./scripts/seed.sh --fresh" },
    { op: "+", text: "  on_purge: ./scripts/drop-db.sh" },
    { op: " ", text: "isolate:" },
    { op: " ", text: "  project: COMPOSE_PROJECT_NAME" },
    { op: " ", text: "start:" },
    { op: " ", text: "  compose:" },
    { op: " ", text: "    - compose.yaml" },
    { op: " ", text: "  ready: wait" },
  ]
  return { id, manifest: `${dir}/.alm/preview.yml`, hash: `h-${id}`, trusted: approved.has(id), base: "the last approved copy", lines }
}
function gcPlan() {
  const gone: [string, string][] = [
    ["docs-site/old", "folder is gone"],
    ["shop/search-v2", "branch search-v2 is gone"],
  ]
  const ds = gone
    .filter(([id]) => previews.some((p) => p.id === id))
    .map(([id, reason]) => {
      const name = `pv-${id.replace("/", "-")}`
      const p = previews.find((x) => x.id === id)!
      return {
        id,
        reason,
        volumes: true,
        // Its containers run: gc stops them first (T-22 review).
        running: p.services.some((s) => s.state === "running") || undefined,
        items: [
          ...p.services.map((s) => ({ kind: "container", name: `${name}-${s.name}-1` })),
          { kind: "link", name: `https://${id.split("/")[1]}.${id.split("/")[0]}.localhost` },
          { kind: "volume", name: `${name}_data`, size: "1.2GB", bytes: 1_200_000_000 },
        ],
      }
    })
  return { previews: ds, bytes: ds.length * 1_200_000_000, hash: `g-${ds.map((d) => d.id).join(",")}` }
}

// The Doctor page (T-13): this Mac's checks, and a finding of each kind
// with the words internal/preview/findings.go gives them.
let doctorClean = false
let doctorChecked = Date.now() - 40_000
function doctorReport(fresh: boolean) {
  if (fresh) doctorChecked = Date.now()
  const has = (id: string) => previews.some((p) => p.id === id)
  type Touch = {
    id: string
    detail: string
    link?: string
    command?: string
    gone?: boolean
    leftovers?: { container: string; service: string; why: string }[]
    owner?: string
    reruns?: string[]
  }
  const leftovers = previews.flatMap((p) => {
    const l = leftoversOf(p)
    if (!l) return []
    const n = l.length
    return [
      {
        id: p.id,
        detail: `${n === 1 ? "1 leftover container" : `${n} leftover containers`}: ${l.map((x) => `${x.service} (${x.why})`).join(", ")}`,
        link: `/p/${p.id}`,
        command: `docker rm ${l.map((x) => x.container).join(" ")}`,
        leftovers: l,
      },
    ]
  })
  const listed: { cause: string; title: string; status: string; why: string; fix: string; command?: string; action?: string; previews: Touch[] }[] = [
    {
      cause: "hook-failed",
      title: "A hook failed",
      status: "fail",
      why: "A manifest hook failed on its last run, so what it sets up (a database, a redirect URI) may be missing.",
      fix: "Fix the hook's cause, then run it again",
      command: "alm pv up",
      action: "rerun",
      previews: [
        ...(shares.some((sh) => sh.users.some((u) => u.id === "shop/search-v2" && u.hook_error))
          ? [
              {
                id: "shop/search-v2",
                detail: "on_attach of keycloak on sso/main: exit 22 (401 Unauthorized)",
                link: `/p/sso/main/hooks?run=${runID("on_attach", "shop/search-v2", "keycloak")}`,
                owner: "sso/main",
                reruns: [runID("on_attach", "shop/search-v2", "keycloak")],
              },
            ]
          : []),
        ...(previews.some((p) => p.id === "shop/legacy-cart")
          ? [
              {
                id: "shop/legacy-cart",
                detail: "on_create: exit 1 (psql: connection refused)",
                link: `/p/shop/legacy-cart/hooks?run=${runID("on_create", "shop/legacy-cart")}`,
                // Broken, not up: on_create runs again on its next up.
              },
            ]
          : []),
      ],
    },
    {
      cause: "port-taken",
      title: "Port already in use",
      status: "fail",
      why: "Its last up couldn't bind a host port that something else holds.",
      fix: "Free the port, or give the service a port_env so Docker picks one",
      action: "start",
      previews: [{ id: "shop/legacy-cart", detail: "Bind for 0.0.0.0:5432 failed: port is already allocated", link: "/p/shop/legacy-cart/logs" }],
    },
    {
      cause: "folder-gone",
      title: "Folder or branch gone",
      status: "warn",
      why: "The checkout it came from was deleted or its branch removed; it can't come up again.",
      fix: "Remove it (gc removes them all, data included)",
      command: "alm pv gc",
      action: "gc",
      previews: [
        { id: "docs-site/old", detail: "folder is gone" },
        { id: "shop/search-v2", detail: "branch search-v2 is gone" },
      ],
    },
    ...(["volume:pv-shop-old-cart_db", "volume:pv-shop-old-cart_cache"].every((id) => deletedData.has(id))
      ? []
      : [
          {
            cause: "orphan-data",
            title: "Data nobody owns",
            status: "warn",
            why: "Volumes left by previews that are gone take disk space, and no remove will delete them.",
            fix: "Delete what you don't need, here or on the Data page",
            action: "data",
            previews: [{ id: "pv-shop-old-cart", detail: "2 volumes · 1.6 GB", link: "/data?q=pv-shop-old-cart", gone: true }],
          },
        ]),
    {
      cause: "leftovers",
      title: "Leftover containers",
      status: "warn",
      why: "Containers that failed, or that the latest up didn't start: nothing uses them. Removing one keeps its volumes; if its service is still in the compose files, the next up makes it again.",
      fix: "Remove them: their logs go, named volumes stay",
      action: "leftovers",
      previews: leftovers,
    },
    {
      cause: "untrusted",
      title: "Manifest changed since it was approved",
      status: "warn",
      why: "Its manifest's start, env, hooks or overrides changed; until it's approved again, up refuses and hooks don't run.",
      fix: "Look at the change and approve it",
      command: "alm pv trust FOLDER",
      action: "trust",
      previews: approved.has("docs-site/main")
        ? []
        : [{ id: "docs-site/main", detail: "its manifest changed since it was approved", command: "alm pv trust ~/code/docs-site" }],
    },
  ]
  const findings = listed.map((f) => ({ ...f, previews: f.previews.filter((t) => t.gone || has(t.id)) })).filter((f) => f.previews.length > 0)
  return {
    checked: new Date(doctorChecked).toISOString(),
    machine: [
      { name: "docker", status: "ok", detail: "server 27.3.1" },
      {
        name: "docker compose",
        status: doctorClean ? "ok" : "warn",
        detail: doctorClean ? "2.29.1" : "2.23.0: shared services need 2.24 or later (for !reset in the generated override)",
      },
      { name: "alm proxy", status: "ok", detail: "running" },
      { name: "certificate", status: "ok", detail: "alm's CA is set up" },
    ],
    findings: doctorClean ? [] : findings,
  }
}

function sharedRows() {
  const unknown = scenario === "docker-unknown"
  return shares
    .filter((sh) => previews.some((x) => x.id === sh.provider && x.services.some((v) => v.name === sh.service)))
    .map((sh) => {
      const p = previews.find((x) => x.id === sh.provider)!
      const svc = p.services.find((s) => s.name === sh.service)!
      const asleep = p.state.startsWith("sleeping")
      const users = sh.users
        .filter((u) => previews.some((x) => x.id === u.id))
        .map((u) => {
          const c = previews.find((x) => x.id === u.id)!
          const state = unknown ? "not known" : u.id === "docs-site/old" ? "down (data kept)" : c.state
          const hook_run = p.id === "sso/main" && u.id !== "docs-site/old" ? runID("on_attach", u.id, sh.service) : undefined
          return {
            id: u.id,
            service: u.service,
            state,
            stub: u.stub,
            hook_error: u.hook_error ?? "",
            attached: u.hook_error ? undefined : ago(5_400_000),
            hook_run,
          }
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
      const refusedBy = usesOf(sh.provider, (id) => id !== "docs-site/old")
      return {
        provider: sh.provider,
        service: sh.service,
        url: svc.tcp ? "" : `https://${host(p, svc)}`,
        alias: `${sh.service}.${sh.provider.replace("/", "-")}`,
        port: portOf(sh.provider, sh.service).port,
        state: unknown ? "not known" : asleep ? "exited" : svc.state === "running" ? `running${svc.health ? `, ${svc.health}` : ""}` : svc.state,
        provider_state: unknown ? "not known" : p.state,
        asleep,
        users,
        wired,
        breaks,
        sleep_refused: refusedBy.length
          ? refusedBy.length === 1
            ? `${usesSentence(refusedBy[0])} over Docker's network, which wouldn't wake it`
            : `previews use it over Docker's network, which wouldn't wake it: ${refusedBy.map(usesSentence).join("; ")}`
          : wired.length
            ? `${andList(wired)} ${wired.length === 1 ? "is" : "are"} wired to it over Docker's network, which wouldn't wake it`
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
  const users = usesOf(p.id, (id) => id !== "docs-site/old").map(
    (u) => `${usesSentence(u)}: ${u.services.length === 1 ? "that stops working" : "those stop working"} until ${p.id} is up again`,
  )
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
