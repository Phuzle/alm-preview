// What the API sends, and the pure functions the popup, badge and banner
// use to read it. No chrome.* here, so it can be tested in Node.

export interface Row {
  id: string;
  project: string;
  dir: string;
  branch?: string;
  commit?: string;
  state: string;
  current: boolean;
  urls: Record<string, string>;
  url?: string; // the public service's
  memory?: string;
  folder_missing?: boolean;
}

export interface HostInfo {
  host: string;
  id: string;
  project: string;
  slug: string;
  service: string;
  public?: boolean;
  current?: boolean;
  shared?: boolean;
}

export interface Match {
  name: string;
  value: string;
}

export interface RuleRow {
  id: string;
  host: string;
  host_of: string;
  path?: string;
  header?: Match;
  cookie?: Match;
  target: string;
  target_service: string;
  project: string;
  live: boolean;
  waiting?: string;
}

export interface Snapshot {
  previews: Row[];
  hosts: HostInfo[];
  routes: RuleRow[];
}

/** The header a tab sends to one hostname, chosen in the popup. */
export interface TabHeader {
  host: string;
  name: string;
  value: string;
  target: string; // the preview that answers, for display
  ruleId: number; // its declarativeNetRequest session rule
}

/** hostnameOf gives the hostname of an http(s) URL, lower case, no port. */
export function hostnameOf(url: string | undefined): string | undefined {
  if (!url) return undefined;
  try {
    const u = new URL(url);
    if (u.protocol !== "https:" && u.protocol !== "http:") return undefined;
    return u.hostname.toLowerCase();
  } catch {
    return undefined;
  }
}

export function findHost(snap: Snapshot | undefined, hostname: string | undefined): HostInfo | undefined {
  if (!snap || !hostname) return undefined;
  return snap.hosts.find((h) => h.host === hostname);
}

export function findRow(snap: Snapshot | undefined, id: string): Row | undefined {
  return snap?.previews.find((r) => r.id === id);
}

export type Health = "ok" | "warn" | "bad" | "off" | "sleep";

/** health turns `pv ls`'s state word into a colour class. */
export function health(state: string): Health {
  if (state === "running") return "ok";
  if (state.startsWith("unhealthy") || state.startsWith("failed")) return "bad";
  if (state.startsWith("partial") || state.startsWith("starting") || state === "sleeping (waking)") return "warn";
  if (state === "sleeping") return "sleep";
  return "off";
}

export const healthColor: Record<Health, string> = {
  ok: "#1a7f37",
  warn: "#9a6700",
  bad: "#cf222e",
  off: "#6e7781",
  sleep: "#0969da",
};

export const overrideColor = "#8250df";

export function shortCommit(c: string | undefined): string {
  return c ? c.slice(0, 7) : "";
}

export function slugOf(id: string): string {
  const i = id.indexOf("/");
  return i < 0 ? id : id.slice(i + 1);
}

export interface Badge {
  text: string;
  color: string;
  title: string;
}

/** badgeFor says what the toolbar shows for a tab: its preview's slug, or the
 * slug of the backend a per-tab header sends it to. */
export function badgeFor(snap: Snapshot | undefined, url: string | undefined, override?: TabHeader): Badge | null {
  const host = hostnameOf(url);
  const info = findHost(snap, host);
  if (!info) return null;
  const row = findRow(snap, info.id);
  const where = info.current ? `${info.project}.localhost → ${info.id}` : info.id;
  let title = `${where} (${info.service})`;
  if (row) {
    const bits = [row.branch, shortCommit(row.commit), row.state].filter(Boolean);
    title += "\n" + bits.join(" · ");
  }
  if (override) {
    title += `\nThis tab: ${override.name}: ${override.value} → ${override.target}`;
    return { text: badgeText(slugOf(override.target)), color: overrideColor, title };
  }
  return {
    text: badgeText(info.slug),
    color: healthColor[health(row?.state ?? "")],
    title,
  };
}

/** badgeText fits a slug in the badge's four characters or so. */
export function badgeText(slug: string): string {
  return slug.length <= 4 ? slug : slug.slice(0, 4);
}

/** bannerText is the thin page banner: `checkout · feat/checkout · a1b2c3`. */
export function bannerText(info: HostInfo, row: Row | undefined, override?: TabHeader): string {
  const parts = [info.current ? `${info.slug} (current)` : info.slug];
  if (row?.branch) parts.push(row.branch);
  if (row?.commit) parts.push(shortCommit(row.commit));
  let s = parts.join(" · ");
  if (override) s += `  ⇢ ${override.target} via ${override.name}`;
  return s;
}

export interface ProjectGroup {
  project: string;
  rows: Row[];
}

/** byProject groups previews, keeping the API's order (sorted by ID). */
export function byProject(rows: Row[]): ProjectGroup[] {
  const out: ProjectGroup[] = [];
  for (const r of rows) {
    let g = out.find((x) => x.project === r.project);
    if (!g) {
      g = { project: r.project, rows: [] };
      out.push(g);
    }
    g.rows.push(r);
  }
  return out;
}

/** publicURL is a preview's main address: its public service's, else the shortest. */
export function publicURL(row: Row): string | undefined {
  if (row.url) return row.url;
  const urls = Object.values(row.urls ?? {});
  if (urls.length === 0) return undefined;
  return urls.reduce((a, b) => (b.length < a.length ? b : a));
}

/** headerRules are the header-only rules on a hostname: the backends a tab
 * can switch to by sending a header. */
export function headerRules(snap: Snapshot | undefined, hostname: string | undefined): RuleRow[] {
  if (!snap || !hostname) return [];
  return snap.routes.filter((r) => r.host === hostname && r.header && !r.path && !r.cookie);
}

/** switchTargets are the previews of the same project a tab could be sent
 * to with a new header rule, leaving out the one it already shows and any
 * that already have a rule. */
export function switchTargets(snap: Snapshot | undefined, info: HostInfo | undefined): Row[] {
  if (!snap || !info) return [];
  const taken = new Set(headerRules(snap, info.host).map((r) => r.target));
  return snap.previews.filter(
    (r) => r.project === info.project && r.id !== info.id && !taken.has(r.id) && !r.state.startsWith("down"),
  );
}

/** The header the popup uses for rules it makes. */
export const SWITCH_HEADER = "X-Preview";

/** mergeMemory keeps the memory figures of the last full read: live updates
 * leave memory out because docker stats is slow. */
export function mergeMemory(next: Snapshot, prev: Snapshot | undefined): Snapshot {
  if (!prev) return next;
  const mem = new Map(prev.previews.map((r) => [r.id, r.memory]));
  return {
    ...next,
    previews: next.previews.map((r) => (r.memory || !mem.get(r.id) ? r : { ...r, memory: mem.get(r.id) })),
  };
}
