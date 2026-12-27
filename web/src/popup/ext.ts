/// <reference types="chrome" />
// The popup's side of the extension: its token and settings in
// chrome.storage, the tab it was opened on, and messages to the service
// worker (extension/src/background.ts), which owns per-tab headers and
// opens the dashboard.

import type { Snapshot } from "@/lib/api-types"
import type { TabHeader } from "./logic"

export const API = "https://preview.localhost"

export interface Stored {
  token?: string
  banner?: boolean
  /** How long each preview took to wake last time, in seconds. */
  wakeTimes?: Record<string, number>
  /** For testing against a mock API (e.g. http://localhost:5173); never set by the popup. */
  apiBase?: string
}

export const stored = () => chrome.storage.local.get(["token", "banner", "wakeTimes", "apiBase"]) as Promise<Stored>
export const store = (v: Partial<Stored>) => chrome.storage.local.set(v)
export const forget = (k: keyof Stored) => chrome.storage.local.remove(k)

type Message =
  | { type: "tab-headers"; tabId: number }
  | { type: "set-header"; tabId: number; host: string; header: { name: string; value: string; target: string } | null }
  | { type: "snapshot"; snapshot: Snapshot }
  | { type: "open-dashboard"; path?: string }

export async function send<T = unknown>(msg: Message): Promise<T> {
  const r = await chrome.runtime.sendMessage(msg)
  if (r && typeof r === "object" && "error" in r && r.error) throw new Error(String(r.error))
  return r as T
}

/** The tab the popup is about; ?tab=ID picks one (the popup opened in a tab of its own, for tests). */
export async function currentTab(): Promise<chrome.tabs.Tab | undefined> {
  const want = Number(new URLSearchParams(location.search).get("tab"))
  if (want) return chrome.tabs.get(want).catch(() => undefined)
  return (await chrome.tabs.query({ active: true, currentWindow: true }))[0]
}

export const tabHeaders = (tabId: number) => send<Record<string, TabHeader>>({ type: "tab-headers", tabId }).catch(() => ({}) as Record<string, TabHeader>)

/** Opens the dashboard at an exact path, reusing an open dashboard tab, and closes the popup. */
export async function openDashboard(path = "/") {
  await send({ type: "open-dashboard", path }).catch(() => chrome.tabs.create({ url: API + path }))
  window.close()
}

export const version = () => chrome.runtime.getManifest().version
