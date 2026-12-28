// A preview's page (T-04): what its services come from, which previews an
// action affects, what its hooks last did.

import type { HookInfo, Status } from "./api-types"

/** The preview a service comes from, when another one provides it. */
export function providerOf(st: Pick<Status, "shares">, service: string): string | null {
  return st.shares?.[service]?.provider ?? null
}

/** The previews this one uses, each once, sorted. */
export function usesOf(st: Pick<Status, "shares">): string[] {
  return [...new Set(Object.values(st.shares ?? {}).map((s) => s.provider))].sort()
}

/** The previews that use this one's services, each once, sorted. */
export function usersOf(st: Pick<Status, "consumers">): string[] {
  return [...new Set((st.consumers ?? []).map((c) => c.consumer))].sort()
}

export type Action = "restart" | "sleep" | "stop"

/** A confirm for an action that affects other previews, or null to just do it. */
export function confirmFor(action: Action, id: string, users: string[]): { title: string; body: string; button: string } | null {
  if (users.length === 0) return null
  const names = users.length === 1 ? users[0] : `${users.slice(0, -1).join(", ")} and ${users[users.length - 1]}`
  const lose = users.length === 1 ? "loses" : "lose"
  const verb = { restart: "Restart", sleep: "Put to sleep", stop: "Stop" }[action]
  const while_ = action === "restart" ? "until it is back" : "until it runs again"
  return {
    title: `${verb} ${id}?`,
    body: `${names} ${users.length === 1 ? "uses" : "use"} its services and ${lose} them ${while_}.`,
    button: verb,
  }
}

/** What a hook last did, in words. */
export function hookLast(h: HookInfo, st: Pick<Status, "consumers">): string {
  switch (h.name) {
    case "on_create":
      return h.ran ? `ran ${new Date(h.ran).toLocaleString()}` : "not run to the end yet: the next up runs it"
    case "on_attach": {
      const cs = st.consumers ?? []
      if (cs.length === 0) return "runs when a preview starts using a shared service"
      const failed = cs.filter((c) => c.hook_error).length
      return failed ? `${failed} of ${cs.length} failed: see Used by` : `ran for ${cs.length === 1 ? "1 preview" : `${cs.length} previews`}`
    }
    case "on_detach":
      return "runs when a preview stops using a shared service"
    case "on_purge":
      return "runs when its data is deleted; runs aren't recorded"
  }
  return ""
}

/** "2 h", "5 min", "3 d" since a time. */
export function since(iso: string | undefined, now = Date.now()): string {
  if (!iso) return ""
  const s = Math.max(0, (now - new Date(iso).getTime()) / 1000)
  if (s < 60) return "just now"
  if (s < 3600) return `${Math.floor(s / 60)} min`
  if (s < 86400) return `${Math.floor(s / 3600)} h`
  return `${Math.floor(s / 86400)} d`
}
