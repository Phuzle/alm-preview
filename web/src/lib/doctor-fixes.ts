// Doctor's fixes as buttons (T-22): what the approve and gc confirms say.
// Pure, tested with `bun test`.

import type { Deletion, GCPlan, Line, TrustPlan } from "./api-types"
import { sizeText } from "./stores"

/** The approve confirm: what it compares with, and what approving does. */
export function trustText(p: Pick<TrustPlan, "id" | "manifest" | "base" | "lines" | "overrides">): { title: string; body: string; button: string } {
  const changed = (p.lines ?? []).filter((l) => l.op !== " ").length
  const what = p.base
    ? `${changed === 1 ? "1 line changed" : `${changed} lines changed`} since ${p.base}.`
    : "No earlier approved copy is known, so this is all of what it runs."
  return {
    title: `Approve ${p.id}'s manifest?`,
    body:
      `${what} Approving trusts ${p.manifest} as it is now, as alm pv trust does: up and its hooks run this code again.` +
      (p.overrides ? " Its override files show only as checksums: look at them in the files themselves." : "") +
      " If the next up finds a different manifest (a local one added, say), it asks again.",
    button: "Approve",
  }
}

/** Only the changed lines and a line of context around each run of them;
 * a gap where unchanged lines are left out is null. */
export function trimDiff(lines: Line[] | null | undefined, context = 2): (Line | null)[] {
  const ls = lines ?? []
  if (!ls.some((l) => l.op !== " ")) return ls
  const keep = ls.map((_, i) => ls.slice(Math.max(0, i - context), i + context + 1).some((l) => l.op !== " "))
  const out: (Line | null)[] = []
  ls.forEach((l, i) => {
    if (keep[i]) out.push(l)
    else if (out.length > 0 && out[out.length - 1] !== null) out.push(null)
  })
  if (out[out.length - 1] === null) out.pop()
  return out
}

/** One preview in gc's list: "2 containers, 1 link, 2 volumes (1.6 GB)". */
export function deletionLine(d: Pick<Deletion, "items">): string {
  const n: Record<string, number> = {}
  let bytes = 0
  for (const it of d.items ?? []) {
    n[it.kind] = (n[it.kind] ?? 0) + 1
    bytes += it.bytes ?? 0
  }
  const word = (k: string, c: number) => `${c} ${k}${c === 1 ? "" : "s"}`
  const parts = ["container", "link", "volume", "image"].filter((k) => n[k]).map((k) => word(k, n[k]))
  for (const k of Object.keys(n).filter((k) => !["container", "link", "volume", "image"].includes(k))) parts.push(word(k, n[k]))
  const s = parts.join(", ") || "nothing left in Docker"
  return bytes > 0 ? `${s} (${sizeText(bytes)} of data)` : s
}

/** The gc confirm: each preview once, data included, can't be undone. */
export function gcText(p: Pick<GCPlan, "previews" | "bytes">): { title: string; body: string; button: string } {
  const n = (p.previews ?? []).length
  const running = (p.previews ?? []).filter((d) => d.running).length
  const data = p.bytes > 0 ? ` and ${sizeText(p.bytes)} of data` : " and their data"
  const stops =
    running === 0
      ? ""
      : running === n
        ? n === 1
          ? " It is running: it is stopped first."
          : " They are running: each is stopped first."
        : ` ${running} of them are running: those are stopped first.`
  const what = n === 1 ? "it and its data" : `${n} and their data`
  return {
    title: n === 1 ? "Remove 1 preview whose folder or branch is gone?" : `Remove ${n} previews whose folder or branch is gone?`,
    body: `This removes ${n === 1 ? "it" : "them"} with everything listed${data}, as alm pv gc does.${stops} Deleted data can't be got back.`,
    button: running === 0 ? `Remove ${what}` : running === n && n === 1 ? "Stop and remove it and its data" : `Stop ${running} and remove ${what}`,
  }
}
