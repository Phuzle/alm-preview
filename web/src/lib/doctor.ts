// The Doctor page's model (T-11 mockup; the API comes with T-13): what
// `pv doctor` checks on the machine, and findings across every preview,
// grouped by cause, each with its fix. Shapes are the mock's (web/mock).

export interface MachineCheck {
  name: string // docker, docker compose, alm proxy, certificate
  status: "ok" | "warn" | "fail"
  detail: string
}

export interface Touch {
  id: string // a preview's ID
  detail: string // one line: what's wrong with this one
  link?: string // where to look (a hook run, a log)
  gone?: boolean // the preview was removed: no page to link to
}

export interface Finding {
  cause: string // stable key: folder-gone, hook-failed…
  title: string // "Folder gone"
  status: "warn" | "fail"
  why: string // one line, behind "Why"
  fix: string // what to do, in a few words
  command?: string // the command that fixes it, when there's one
  action?: string // the button's word, when the dashboard can do it
  previews: Touch[]
}

export interface DoctorReport {
  machine: MachineCheck[]
  findings: Finding[]
  checked: string
}

const rank = { fail: 0, warn: 1, ok: 2 }

/** Failures first, then warnings; within each, the most previews first. */
export function byCause(fs: Finding[] | undefined): Finding[] {
  return [...(fs ?? [])].sort((a, b) => rank[a.status] - rank[b.status] || b.previews.length - a.previews.length || a.title.localeCompare(b.title))
}

export interface PreviewFindings {
  id: string
  status: "warn" | "fail"
  items: { finding: Finding; touch: Touch }[]
}

/** Option B: the same findings per preview, worst first. Machine-wide
 * findings (no previews) aren't here. */
export function byPreview(fs: Finding[] | undefined): PreviewFindings[] {
  const by = new Map<string, PreviewFindings>()
  for (const f of byCause(fs)) {
    for (const t of f.previews) {
      const p = by.get(t.id) ?? { id: t.id, status: "warn", items: [] }
      p.items.push({ finding: f, touch: t })
      if (f.status === "fail") p.status = "fail"
      by.set(t.id, p)
    }
  }
  return [...by.values()].sort((a, b) => rank[a.status] - rank[b.status] || b.items.length - a.items.length || a.id.localeCompare(b.id))
}

/** How many things need a look: findings plus machine checks that aren't ok. */
export function troubleCount(r: DoctorReport | undefined): number {
  if (!r) return 0
  return r.findings.length + r.machine.filter((c) => c.status !== "ok").length
}
