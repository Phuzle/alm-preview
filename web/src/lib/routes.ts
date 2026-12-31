// The app's addresses. Every page, tab and filter has one, so the popup,
// the banner and the CLI can link straight to it.

export type Route =
  | { page: "previews" }
  | { page: "overview" }
  | { page: "preview"; project: string; slug: string; tab: PreviewTab }
  | { page: "remove"; project: string; slug: string }
  | { page: "shared" }
  | { page: "sharedService"; provider: string; service: string }
  | { page: "routing" }
  | { page: "data" }
  | { page: "store"; id: string }
  | { page: "doctor" }
  | { page: "activity" }
  | { page: "settings" }
  | { page: "notfound" }

/** A preview page's tabs; the first is at the page's own address. */
export const previewTabs = ["services", "logs", "data", "hooks", "settings"] as const
export type PreviewTab = (typeof previewTabs)[number]

export function match(pathname: string): Route {
  const parts = pathname
    .split("/")
    .filter(Boolean)
    .map((p) => {
      try {
        return decodeURIComponent(p)
      } catch {
        return p
      }
    })
  if (parts.length === 0) return { page: "previews" }
  if (parts.length === 1) {
    if (parts[0] === "overview") return { page: "overview" }
    if (parts[0] === "shared") return { page: "shared" }
    if (parts[0] === "routing") return { page: "routing" }
    if (parts[0] === "data") return { page: "data" }
    if (parts[0] === "doctor") return { page: "doctor" }
    if (parts[0] === "activity") return { page: "activity" }
    if (parts[0] === "settings") return { page: "settings" }
  }
  if (parts[0] === "data" && parts.length === 2) return { page: "store", id: parts[1] }
  if (parts[0] === "shared" && parts.length === 4) return { page: "sharedService", provider: `${parts[1]}/${parts[2]}`, service: parts[3] }
  if (parts[0] === "p" && (parts.length === 3 || parts.length === 4)) {
    if (parts[3] === "remove") return { page: "remove", project: parts[1], slug: parts[2] }
    const tab = parts[3] ?? "services"
    if ((previewTabs as readonly string[]).includes(tab)) return { page: "preview", project: parts[1], slug: parts[2], tab: tab as PreviewTab }
  }
  return { page: "notfound" }
}
