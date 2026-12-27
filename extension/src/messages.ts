import type { Snapshot } from "./lib/state";

export type Message =
  | { type: "page-info"; url: string }
  | { type: "tab-headers"; tabId: number }
  | {
      type: "set-header";
      tabId: number;
      host: string;
      header: { name: string; value: string; target: string } | null;
    }
  | { type: "snapshot"; snapshot: Snapshot }
  | { type: "refresh" }
  // Open the dashboard at path (e.g. /p/shop/checkout/logs), reusing a tab.
  | { type: "open-dashboard"; path?: string };

export function send<T = any>(msg: Message): Promise<T> {
  return chrome.runtime.sendMessage(msg).then((r: any) => {
    if (r && typeof r === "object" && "error" in r && r.error) throw new Error(r.error);
    return r as T;
  });
}
