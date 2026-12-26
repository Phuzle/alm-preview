// Version checks for the unpacked build, which updates itself from the
// folder alm-preview keeps current. No chrome.* here, so it can be tested.

/** Whether dotted version a is later than b. */
export function newer(a: string | undefined, b: string): boolean {
  if (!a) return false;
  const as = a.split(".").map((n) => parseInt(n, 10) || 0);
  const bs = b.split(".").map((n) => parseInt(n, 10) || 0);
  for (let i = 0; i < Math.max(as.length, bs.length); i++) {
    const x = as[i] ?? 0;
    const y = bs[i] ?? 0;
    if (x !== y) return x > y;
  }
  return false;
}

/**
 * Whether to reload to pick up the folder's version: only for an unpacked
 * build (the store adds update_url), only when the folder is newer, and only
 * once per version, so a copy loaded from some other folder can't loop.
 */
export function shouldReload(o: {
  updateUrl?: string;
  running: string;
  onDisk?: string;
  reloadedFor?: string;
}): boolean {
  if (o.updateUrl) return false;
  if (!newer(o.onDisk, o.running)) return false;
  return o.reloadedFor !== o.onDisk;
}
