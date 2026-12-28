// The API client: same-origin fetch with the session cookie. Every query is
// keyed by its API path, so the event stream's "stale" paths map straight to
// queries to refetch.

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

/** Where requests go and with what. The app leaves this as is (same origin,
 * session cookie); the extension's popup sets the API's address and its
 * bearer token. */
export const apiOptions: { base: string; token?: string } = { base: "" }

function init(extra: Record<string, string>): RequestInit {
  const headers: Record<string, string> = { Accept: "application/json", ...extra }
  if (apiOptions.token) headers.Authorization = `Bearer ${apiOptions.token}`
  return { credentials: apiOptions.token ? "omit" : "same-origin", headers, cache: "no-store" }
}

async function parse(res: Response): Promise<unknown> {
  const text = await res.text()
  let body: unknown
  try {
    body = text ? JSON.parse(text) : undefined
  } catch {
    body = undefined
  }
  if (!res.ok) {
    const msg = (body as { error?: string } | undefined)?.error ?? `${res.status} ${res.statusText}`
    throw new ApiError(res.status, msg)
  }
  return body
}

export async function apiGet<T>(path: string, signal?: AbortSignal): Promise<T> {
  let res: Response
  try {
    res = await fetch(apiOptions.base + path, { ...init({}), signal })
  } catch (e) {
    if ((e as Error).name === "AbortError") throw e
    throw new ApiError(0, "the API doesn't answer")
  }
  return (await parse(res)) as T
}

export async function apiSend<T>(method: "POST" | "PUT" | "DELETE", path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(apiOptions.base + path, {
      ...init({ "Content-Type": "application/json" }),
      method,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, "the API doesn't answer")
  }
  return (await parse(res)) as T
}

/** The path of one preview's API, from its ID "project/slug". */
export const previewPath = (id: string) => `/api/previews/${id.split("/").map(encodeURIComponent).join("/")}`

/** The app's own address of one preview. */
export const pagePath = (id: string, tab?: "logs" | "data" | "hooks" | "settings") =>
  `/p/${id.split("/").map(encodeURIComponent).join("/")}${tab ? `/${tab}` : ""}`
