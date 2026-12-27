// Opening the dashboard at an exact address, reusing an open dashboard tab
// unless the person is in the middle of something there. No chrome.* here
// except in pageBusy, which runs in the page.

export const DASHBOARD = "https://preview.localhost";

export interface TabLike {
  id?: number;
  windowId?: number;
  url?: string;
  lastAccessed?: number;
}

/** dashboardURL turns a path such as /p/shop/checkout/logs into the dashboard's address; anything else is the home page. */
export function dashboardURL(path: string | undefined): string {
  if (!path || !path.startsWith("/") || path.startsWith("//")) return DASHBOARD + "/";
  return DASHBOARD + path;
}

/**
 * dashboardTab picks the open dashboard tab to reuse: one that isn't busy
 * (a dialog open or something typed), preferring the focused window, then
 * the tab used last. None means open a new tab.
 */
export function dashboardTab<T extends TabLike>(tabs: T[], busy: Set<number>, windowId?: number): T | undefined {
  const ok = tabs.filter((t) => t.id !== undefined && (t.url ?? "").startsWith(DASHBOARD + "/") && !busy.has(t.id));
  return ok.sort(
    (a, b) => Number(b.windowId === windowId) - Number(a.windowId === windowId) || (b.lastAccessed ?? 0) - (a.lastAccessed ?? 0),
  )[0];
}

/**
 * pageBusy runs inside a dashboard tab (chrome.scripting) and says whether
 * leaving it would lose something: a dialog is open, the page marks itself
 * with data-unsaved, or a text field holds typing that its address doesn't
 * keep (the app's search fields put their text in the URL). Self-contained:
 * it is serialised into the page.
 */
export function pageBusy(): boolean {
  if (document.querySelector('[role="dialog"], [role="alertdialog"], dialog[open], [data-unsaved]')) return true;
  const kept = decodeURIComponent(location.search.replace(/\+/g, " "));
  const skip = new Set(["checkbox", "radio", "hidden", "button", "submit", "reset", "range", "color", "file"]);
  for (const el of Array.from(document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("input, textarea"))) {
    if (el instanceof HTMLInputElement && skip.has(el.type)) continue;
    const v = el.value.trim();
    if (v && v !== el.defaultValue.trim() && !kept.includes(v)) return true;
  }
  for (const el of Array.from(document.querySelectorAll<HTMLElement>('[contenteditable="true"], [contenteditable=""]'))) {
    if ((el.textContent ?? "").trim()) return true;
  }
  return false;
}
