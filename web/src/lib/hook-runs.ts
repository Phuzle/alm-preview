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
