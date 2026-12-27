// The app's addresses. Every page, tab and filter has one, so the popup,
// the banner and the CLI can link straight to it.

export type Route =
  | { page: "previews" }
  | { page: "preview"; project: string; slug: string; tab: "overview" | "logs" | "settings" }
  | { page: "remove"; project: string; slug: string }
  | { page: "shared" }
  | { page: "activity" }
  | { page: "settings" }
  | { page: "notfound" }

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
    if (parts[0] === "shared") return { page: "shared" }
    if (parts[0] === "activity") return { page: "activity" }
    if (parts[0] === "settings") return { page: "settings" }
  }
  if (parts[0] === "p" && (parts.length === 3 || parts.length === 4)) {
    if (parts[3] === "remove") return { page: "remove", project: parts[1], slug: parts[2] }
    const tab = parts[3] ?? "overview"
    if (tab === "overview" || tab === "logs" || tab === "settings") return { page: "preview", project: parts[1], slug: parts[2], tab }
  }
  return { page: "notfound" }
}
