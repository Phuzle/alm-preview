// A preview's Services tab: what each service's row menu offers (T-19).
// Pure, tested with `bun test`.

import type { ServiceStatus, Status } from "./api-types"

export type ServiceAction = "start" | "stop" | "restart" | "remove"

export type MenuItem = { kind: "action"; action: ServiceAction; label: string; disabledWhy?: string } | { kind: "provider"; provider: string; service: string }

const running = (state: string) => state === "running" || state === "restarting"

/** What one service's menu offers, besides Logs (always there). A service
 * another preview provides offers its page; a stopped one can be started
 * or removed; a running one restarted or stopped. Nothing to do while the
 * preview is asleep or down: it says why. */
export function serviceMenu(st: Pick<Status, "state" | "shares">, s: Pick<ServiceStatus, "name" | "state">): MenuItem[] {
  const sh = st.shares?.[s.name]
  if (sh) return [{ kind: "provider", provider: sh.provider, service: sh.provider_service || s.name }]
  const why = st.state.startsWith("sleeping") ? "It's asleep: wake it first" : st.state.startsWith("down") ? "It has no containers" : ""
  if (why)
    return [
      { kind: "action", action: "start", label: "Start", disabledWhy: why },
      { kind: "action", action: "restart", label: "Restart", disabledWhy: why },
    ]
  if (running(s.state))
    return [
      { kind: "action", action: "restart", label: "Restart" },
      { kind: "action", action: "stop", label: "Stop" },
    ]
  if (s.state === "missing" || s.state === "")
    return [{ kind: "action", action: "start", label: "Start", disabledWhy: "It has no container: bring the preview up" }]
  return [
    { kind: "action", action: "start", label: "Start" },
    { kind: "action", action: "remove", label: "Remove container…" },
  ]
}

/** "Stopping api…", for the toast while it runs. */
export const verbOf: Record<ServiceAction, string> = { start: "Starting", stop: "Stopping", restart: "Restarting", remove: "Removing" }

/** The remove confirm: names the container and says what stays. */
export function removeText(id: string, s: Pick<ServiceStatus, "name" | "container">): { title: string; body: string; button: string } {
  const c = s.container || `${s.name}'s container`
  return {
    title: `Remove ${s.name}'s container?`,
    body: `${c} is removed from ${id}. Its volumes and images stay. If ${s.name} is still in the compose files, the next up creates it again.`,
    button: "Remove container",
  }
}
