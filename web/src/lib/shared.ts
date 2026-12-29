// The Shared services page's logic (W1c): a word for each state, and the
// confirm that names the previews an action affects.

import type { SharedService } from "./api-types"
import { classify, type StateLook } from "./states"

/** The look of a shared service's container state (from SharedServices). */
export function serviceLook(s: Pick<SharedService, "state" | "asleep">): StateLook {
  const st = (s.state ?? "").trim()
  if (s.asleep) return { kind: "asleep", word: "Asleep", detail: "" }
  if (st === "" || st === "not known") return { kind: "unknown", word: "Not known", detail: "" }
  if (st === "running" || st === "running, healthy") return { kind: "running", word: "Running", detail: "" }
  if (st.includes("unhealthy")) return { kind: "failing", word: "Unhealthy", detail: st }
  if (st.endsWith("starting")) return { kind: "starting", word: "Starting", detail: st }
  if (st === "exited" || st.startsWith("exited")) return { kind: "stopped", word: "Stopped", detail: st }
  if (st === "no container") return { kind: "stopped", word: "No container", detail: "" }
  if (st === "down") return { kind: "down", word: "Down", detail: "" }
  if (st.startsWith("restarting")) return { kind: "starting", word: "Restarting", detail: st }
  return classify(st)
}

export type SharedAction = "sleep" | "wake" | "restart"

/** Previews still using it (not removed). */
export function activeUsers(s: SharedService): string[] {
  return [...new Set([...(s.users ?? []).filter((u) => !u.state.startsWith("down")).map((u) => u.id), ...(s.wired ?? [])])]
}

/** Which actions to offer, and why one isn't (shown as text, never a bare disabled button). */
export function actions(s: SharedService): { action: SharedAction; disabled: string }[] {
  const look = serviceLook(s)
  if (look.kind === "unknown") return [{ action: "restart", disabled: "Its state is not known" }]
  if (s.asleep) return [{ action: "wake", disabled: "" }]
  if (look.kind === "down" || look.word === "No container") return []
  return [
    { action: "restart", disabled: look.kind === "stopped" ? "It isn't running" : "" },
    { action: "sleep", disabled: s.sleep_refused ? `Can't sleep: ${s.sleep_refused}` : "" },
  ]
}

/** The confirm dialog's words for an action: who it affects, by name. */
export function confirmText(s: SharedService, a: SharedAction): { title: string; body: string; button: string } {
  const users = activeUsers(s)
  const who = users.length === 0 ? "No preview uses it." : `${andList(users)} ${users.length === 1 ? "uses" : "use"} it.`
  switch (a) {
    case "restart":
      return {
        title: `Restart ${s.provider}'s ${s.service}?`,
        body: `${who}${users.length ? " Until it is healthy again they lose it, then their on_attach hooks run again." : ""}`,
        button: users.length ? `Restart, affecting ${users.length === 1 ? users[0] : `${users.length} previews`}` : "Restart",
      }
    case "sleep":
      return {
        title: `Put ${s.provider} to sleep?`,
        body: `This stops all of ${s.provider}, not only ${s.service}. ${who} Its addresses wake it again.`,
        button: `Sleep ${s.provider}`,
      }
    case "wake":
      return { title: `Wake ${s.provider}?`, body: `This starts all of ${s.provider} and waits until it answers. ${who}`, button: `Wake ${s.provider}` }
  }
}

/** For the previews table: which providers each preview uses (sorted, each
 * once) and how many shared services each provider offers. */
export function sharing(list: SharedService[] | null | undefined): { uses: Map<string, string[]>; provides: Map<string, number> } {
  const uses = new Map<string, Set<string>>()
  const provides = new Map<string, number>()
  for (const s of list ?? []) {
    provides.set(s.provider, (provides.get(s.provider) ?? 0) + 1)
    for (const u of s.users ?? []) {
      if (!uses.has(u.id)) uses.set(u.id, new Set())
      uses.get(u.id)!.add(s.provider)
    }
  }
  return { uses: new Map([...uses].map(([k, v]) => [k, [...v].sort()])), provides }
}

/** The app's address of one shared service. */
export const sharedServicePath = (provider: string, service: string) =>
  `/shared/${provider.split("/").map(encodeURIComponent).join("/")}/${encodeURIComponent(service)}`

/** Shared services grouped by provider, providers and services by name. */
export function byProvider(list: SharedService[] | null | undefined): { provider: string; services: SharedService[] }[] {
  const by = new Map<string, SharedService[]>()
  for (const s of list ?? []) {
    if (!by.has(s.provider)) by.set(s.provider, [])
    by.get(s.provider)!.push(s)
  }
  return [...by]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([provider, services]) => ({ provider, services: services.slice().sort((a, b) => a.service.localeCompare(b.service)) }))
}

/** The previews using a service, each once (a preview may use it as two of its services). */
export function usersOnce(s: SharedService): string[] {
  return [...new Set((s.users ?? []).map((u) => u.id))].sort()
}

/** What each preview loses if the provider stops: its services from the
 * provider, each preview once (wired previews lose their calls to it). */
export function whatElse(list: SharedService[] | null | undefined, provider: string): { id: string; loses: string[]; wired: boolean }[] {
  const by = new Map<string, { loses: Set<string>; wired: boolean }>()
  const get = (id: string) => {
    if (!by.has(id)) by.set(id, { loses: new Set(), wired: false })
    return by.get(id)!
  }
  for (const s of list ?? []) {
    if (s.provider !== provider) continue
    for (const u of s.users ?? []) if (!u.state.startsWith("down")) get(u.id).loses.add(s.service)
    for (const w of s.wired ?? []) get(w).wired = true
  }
  return [...by].sort(([a], [b]) => a.localeCompare(b)).map(([id, v]) => ({ id, loses: [...v.loses].sort(), wired: v.wired }))
}

/** "a", "a and b", "a, b and c". */
export function andList(xs: string[]): string {
  return xs.length <= 1 ? (xs[0] ?? "") : `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`
}

/** A shared service's state word for its pill: asleep wins, not known is "". */
export function sharedState(s: Pick<SharedService, "state" | "asleep">): string {
  if (s.asleep) return "sleeping"
  return serviceLook(s).kind === "unknown" ? "" : s.state
}
