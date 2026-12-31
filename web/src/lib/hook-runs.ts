// The Hooks tab's logic: runs per hook, newest first, a result word, a
// duration, and the address of one run. Pure, tested with `bun test`.

import type { HookInfo, HookRun } from "./api-types"
import type { Tone } from "./pill"
import { pagePath } from "./api"

/** Each hook of the manifest with its kept runs, newest first. Runs of a
 * hook the manifest no longer has come last, under their own name. */
export function runsByHook(hooks: HookInfo[] | undefined, runs: HookRun[] | undefined): { hook: string; run?: string; runs: HookRun[] }[] {
  const by = new Map<string, HookRun[]>()
  for (const r of runs ?? []) {
    if (!by.has(r.hook)) by.set(r.hook, [])
    by.get(r.hook)!.push(r)
  }
  const out: { hook: string; run?: string; runs: HookRun[] }[] = (hooks ?? []).map((h) => ({ hook: h.name, run: h.run, runs: newest(by.get(h.name)) }))
  for (const [hook, rs] of by) if (!out.some((o) => o.hook === hook)) out.push({ hook, run: undefined, runs: newest(rs) })
  return out
}

const newest = (rs: HookRun[] | undefined) => (rs ?? []).slice().sort((a, b) => b.started.localeCompare(a.started))

/** Runs one attach or detach made: the same hook for the same consumer,
 * each for another service, started within a minute of each other. The
 * consumer is named once for all of them. */
export type Batch = { id: string; for?: string; started: string; runs: HookRun[] }

const WITHIN_MS = 60_000

/** Groups runs (newest first, as runsByHook gives them) into batches. A
 * run with no consumer, or a second run for a service already in the
 * batch, starts a new one. */
export function batches(runs: HookRun[]): Batch[] {
  const out: Batch[] = []
  for (const r of runs) {
    const b = out[out.length - 1]
    const last = b?.runs[b.runs.length - 1]
    if (
      b &&
      last &&
      r.for &&
      b.for === r.for &&
      last.hook === r.hook &&
      !b.runs.some((x) => x.service === r.service) &&
      Math.abs(Date.parse(last.started) - Date.parse(r.started)) <= WITHIN_MS
    ) {
      b.runs.push(r)
      continue
    }
    out.push({ id: r.id, for: r.for, started: r.started, runs: [r] })
  }
  return out
}

/** A batch's result: the run's own when it has one, else Done or how many
 * failed. */
export function batchResult(b: Batch): { tone: Tone; word: string } {
  if (b.runs.length === 1) return resultOf(b.runs[0])
  const failed = b.runs.filter((r) => resultOf(r).tone !== "ok").length
  return failed ? { tone: "bad", word: `${failed} failed` } : { tone: "ok", word: "Done" }
}

/** The batch a run belongs to, for a link to one run. */
export function batchOf(bs: Batch[], run: string | null): Batch | undefined {
  return run ? bs.find((b) => b.runs.some((r) => r.id === run)) : undefined
}

/** The run's result as a pill: done, the exit code, or why it had none. */
export function resultOf(r: Pick<HookRun, "exit" | "error">): { tone: Tone; word: string } {
  if (r.exit === 0 && !r.error) return { tone: "ok", word: "Done" }
  if (r.exit > 0) return { tone: "bad", word: `Exit ${r.exit}` }
  if (r.error?.startsWith("ran out of time")) return { tone: "bad", word: "Timed out" }
  return { tone: "bad", word: "Didn't run" }
}

/** "120 ms", "1.2 s", "48 s", "2 min 5 s". */
export function durationText(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))} ms`
  const s = ms / 1000
  if (s < 10) return `${s.toFixed(1)} s`
  if (s < 60) return `${Math.round(s)} s`
  const m = Math.floor(s / 60)
  const rest = Math.round(s - m * 60)
  return rest ? `${m} min ${rest} s` : `${m} min`
}

/** The address of one run on its preview's Hooks tab. */
export function runPath(preview: string, run: string): string {
  return `${pagePath(preview, "hooks")}?run=${encodeURIComponent(run)}`
}

/** One line on when a hook runs, for a hook with no runs kept. */
export function whenItRuns(hook: string): string {
  switch (hook) {
    case "on_create":
      return "It runs after the first up, until it works once."
    case "on_attach":
      return "It runs when a preview starts using one of its shared services."
    case "on_detach":
      return "It runs when a preview stops using one of its shared services."
    case "on_purge":
      return "It runs when its data is deleted, just before the preview goes."
  }
  return ""
}

/** Why a run can't run again from the dashboard, or "" when it can. The
 * service checks again: this only hides the button where it would be
 * refused anyway. */
export function rerunWhy(r: Pick<HookRun, "hook" | "exit" | "error">): string {
  if (resultOf(r).tone === "ok") return "It worked"
  if (r.hook === "on_create" || r.hook === "on_attach") return ""
  return `${r.hook} runs when a share ends or data is deleted, not again from here`
}

/** "on_attach of keycloak for shop/checkout", as the service names it. */
export function rerunTitle(owner: string, r: Pick<HookRun, "hook" | "for" | "service">): string {
  return r.for ? `${r.hook} of ${r.service} for ${r.for}` : `${r.hook} of ${owner}`
}

/** Why no hook of a preview can run again now, from its state word, or "":
 * on_create and on_attach run again only on a preview that is up (the
 * service checks again). */
export function ownerWhy(id: string, state: string): string {
  if (["running", "healthy", "unhealthy", "partial"].some((w) => state.startsWith(w))) return ""
  return `${id} isn't up${state ? ` (${state})` : ""}: its hooks run again on its next up`
}
