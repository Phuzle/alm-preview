// The local API client. The token lives in chrome.storage.local; callers
// pass it in, so this file has no chrome.* and can be tested.

import type { Row, RuleRow, Snapshot } from "./state";

export const API_BASE = "https://preview.localhost";

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
  ) {
    super(message);
  }
}

export interface Item {
  kind: string;
  name: string;
  size?: string;
}

export interface Deletion {
  id: string;
  volumes: boolean;
  items: Item[];
}

export interface DownResult {
  done: boolean;
  deletions: Deletion[];
  token?: string;
  message: string;
}

type Fetch = typeof fetch;

export class Api {
  constructor(
    public token: string | undefined,
    private fetchImpl: Fetch = (...a) => fetch(...a),
    public base = API_BASE,
  ) {}

  async call<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    const headers: Record<string, string> = {};
    if (this.token) headers.Authorization = `Bearer ${this.token}`;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    let resp: Response;
    try {
      resp = await this.fetchImpl(this.base + path, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
        signal,
        cache: "no-store",
      });
    } catch (e) {
      throw new ApiError(
        `Can't reach ${this.base}. Is the plugin's API service running? (alm plugins ls; its log is logs/api.log)`,
        0,
      );
    }
    const text = await resp.text();
    let data: any;
    try {
      data = text ? JSON.parse(text) : {};
    } catch {
      data = { error: text };
    }
    if (!resp.ok) throw new ApiError(data?.error || `${resp.status} ${resp.statusText}`, resp.status);
    return data as T;
  }

  health() {
    // extension: the version of the unpacked copy alm-preview keeps, if any
    return this.call<{ ok: boolean; version: string; extension?: string }>("GET", "/api/health");
  }
  pair(code: string, name: string) {
    return this.call<{ id: string; name: string; token: string }>("POST", "/api/pair", { code, name });
  }
  unpair() {
    return this.call("DELETE", "/api/pair");
  }
  snapshot(memory = false) {
    return this.call<Snapshot>("GET", `/api/previews${memory ? "?memory=1" : ""}`);
  }
  logs(id: string, tail = 40) {
    return this.call<{ text: string }>("GET", `/api/previews/${id}/logs?tail=${tail}`);
  }
  action(id: string, action: "start" | "stop" | "use" | "sleep" | "wake") {
    return this.call<{ message: string }>("POST", `/api/previews/${id}/${action}`);
  }
  down(id: string, volumes: boolean, token?: string) {
    return this.call<DownResult>("POST", `/api/previews/${id}/down`, { volumes, token });
  }
  addHeaderRule(o: { id: string; service?: string; current?: boolean; to: string; header: string }) {
    return this.call<{ rule: RuleRow }>("POST", "/api/routes", o);
  }
  settings() {
    // The dashboard's settings; the extension uses banner.
    return this.call<{ banner?: boolean }>("GET", "/api/settings");
  }
  removeRules(rules: string[]) {
    return this.call("POST", "/api/routes/remove", { rules });
  }
}

export type { Row };
