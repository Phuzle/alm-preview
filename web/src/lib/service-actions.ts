// A preview's Services tab: what each service's row menu offers (T-19).
// Pure, tested with `bun test`.

import type { ServiceStatus, Status } from "./api-types"

export type ServiceAction = "start" | "stop" | "restart" | "remove"

export type MenuItem =
  | { kind: "action"; action: ServiceAction; label: string; disabledWhy?: string }
  | { kind: "provider"; provider: string; service: string }
  // T-23: use another preview's shared service, or run its own again.
  | { kind: "share"; label: string; current?: { provider: string; service: string } }
  | { kind: "unshare"; label: string; provider: string }

const running = (state: string) => state === "running" || state === "restarting"

/** What one service's menu offers, besides Logs (always there). A service
 * another preview provides offers its page, running its own again, or
 * another shared one; a stopped one can be started or removed; a running
 * one restarted or stopped. Start and the rest do nothing while the
 * preview is asleep or down: it says why. Any of its own can be switched
 * to a shared one (an up, which also brings it up). */
export function serviceMenu(
  st: Pick<Status, "state" | "shares"> & Partial<Pick<Status, "network_only">>,
  s: Pick<ServiceStatus, "name" | "state">,
): MenuItem[] {
  const sh = st.shares?.[s.name]
  if (sh) {
    const service = sh.provider_service || s.name
    return [
      { kind: "provider", provider: sh.provider, service },
      { kind: "unshare", label: `Run its own ${s.name}…`, provider: sh.provider },
      { kind: "share", label: "Use another shared one…", current: { provider: sh.provider, service } },
    ]
  }
  // Only the manifest's services can be shared (--share SERVICE); the
  // compose files' other services can't.
  if ((st.network_only ?? []).some((n) => n.name === s.name)) return ownActions(st, s)
  return [...ownActions(st, s), { kind: "share", label: "Use a shared one…" }]
}

function ownActions(st: Pick<Status, "state">, s: Pick<ServiceStatus, "name" | "state">): MenuItem[] {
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
