/// <reference lib="dom" />
// A stand-in for the chrome.* the popup uses (src/popup/ext.ts), so the real
// popup runs on the dev server against the mock API (mock/popup.html). The
// tab it is opened on is ?url=; dashboard links open in a new tab.

const params = new URLSearchParams(location.search)
const data: Record<string, unknown> = { token: "mock-token", apiBase: "" }
const headers: Record<string, { host: string; name: string; value: string; target: string; ruleId: number }> = {}

const chromeStub = {
  storage: {
    local: {
      get: async (keys: string[]) => Object.fromEntries(keys.filter((k) => k in data).map((k) => [k, data[k]])),
      set: async (v: Record<string, unknown>) => void Object.assign(data, v),
      remove: async (k: string) => void delete data[k],
    },
  },
  tabs: {
    query: async () => [{ id: 1, url: params.get("url") ?? "https://checkout.shop.localhost/" }],
    get: async () => ({ id: 1, url: params.get("url") ?? "https://checkout.shop.localhost/" }),
    reload: () => undefined,
    create: async ({ url }: { url: string }) => void window.open(url, "_blank"),
  },
  runtime: {
    getManifest: () => ({ version: "dev" }),
    sendMessage: async (m: { type: string; host?: string; header?: { name: string; value: string; target: string } | null; path?: string }) => {
      if (m.type === "tab-headers") return headers
      if (m.type === "set-header" && m.host) {
        if (m.header) headers[m.host] = { host: m.host, ...m.header, ruleId: 1 }
        else delete headers[m.host]
        return {}
      }
      if (m.type === "open-dashboard") {
        window.open(m.path ?? "/", "_blank")
        return {}
      }
      return {}
    },
  },
}

;(globalThis as { chrome?: unknown }).chrome = chromeStub
window.close = () => undefined
