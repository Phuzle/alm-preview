// The popup: pairing, the current tab's preview and backend, and every
// project's previews with their actions. Plain DOM; re-rendered from `ui`
// whenever something changes.

import { Api, ApiError, type DownResult } from "./lib/api";
import { readSSE } from "./lib/sse";
import {
  byProject,
  findHost,
  headerRules,
  health,
  hostnameOf,
  mergeMemory,
  publicURL,
  shortCommit,
  slugOf,
  switchTargets,
  SWITCH_HEADER,
  type HostInfo,
  type Row,
  type Snapshot,
  type TabHeader,
} from "./lib/state";
import { send } from "./messages";

interface Confirming {
  volumes: boolean;
  result?: DownResult;
  busy?: boolean;
}

const ui = {
  token: undefined as string | undefined,
  snap: undefined as Snapshot | undefined,
  error: "",
  live: false,
  busy: new Set<string>(), // preview IDs with an action running
  logs: new Map<string, string>(), // open log panels
  confirm: new Map<string, Confirming>(),
  messages: new Map<string, string>(),
  tab: undefined as chrome.tabs.Tab | undefined,
  tabHeaders: {} as Record<string, TabHeader>,
  banner: false,
};

const app = document.getElementById("app")!;
const conn = document.getElementById("conn")!;
let api = new Api(undefined);
let stream: AbortController | undefined;

// ---- tiny DOM helper ----

type Child = Node | string | null | undefined | false;
function h<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  props: Record<string, any> = {},
  ...children: (Child | Child[])[]
): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === false) continue;
    if (k.startsWith("on")) (el as any)[k] = v;
    else if (k === "class") el.className = v;
    else if (k in el && typeof v !== "string") (el as any)[k] = v;
    else el.setAttribute(k, String(v));
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c);
  }
  return el;
}

// ---- data ----

async function load(memory: boolean) {
  try {
    const s = await api.snapshot(memory);
    ui.snap = memory ? s : mergeMemory(s, ui.snap);
    ui.error = "";
    send({ type: "snapshot", snapshot: ui.snap }).catch(() => undefined);
  } catch (e) {
    handleError(e);
  }
  render();
}

function handleError(e: unknown) {
  if (e instanceof ApiError && e.status === 401) {
    // Revoked with `pv pair rm`, or never paired.
    ui.token = undefined;
    chrome.storage.local.remove("token");
    ui.error = "This browser isn't paired any more. Run `alm pv pair` for a new code.";
    stream?.abort();
    return;
  }
  ui.error = e instanceof Error ? e.message : String(e);
}

async function listen() {
  stream?.abort();
  const ctl = new AbortController();
  stream = ctl;
  while (!ctl.signal.aborted && ui.token) {
    try {
      const resp = await fetch(api.base + "/api/events", {
        headers: { Authorization: `Bearer ${ui.token}` },
        signal: ctl.signal,
        cache: "no-store",
      });
      if (resp.status === 401) {
        handleError(new ApiError("unpaired", 401));
        render();
        return;
      }
      if (!resp.ok || !resp.body) throw new Error(`${resp.status}`);
      ui.live = true;
      render();
      await readSSE(resp.body, (ev) => {
        if (ev.event === "snapshot") {
          ui.snap = mergeMemory(JSON.parse(ev.data), ui.snap);
          ui.error = "";
          send({ type: "snapshot", snapshot: ui.snap }).catch(() => undefined);
          render();
        } else if (ev.event === "error") {
          ui.error = JSON.parse(ev.data).error;
          render();
        }
      });
    } catch {
      // fall through to retry
    }
    ui.live = false;
    render();
    if (ctl.signal.aborted) return;
    await new Promise((r) => setTimeout(r, 3000));
  }
}

async function run(id: string, fn: () => Promise<string | void>) {
  ui.busy.add(id);
  ui.messages.delete(id);
  render();
  try {
    const msg = await fn();
    if (msg) ui.messages.set(id, msg);
  } catch (e) {
    handleError(e);
    ui.messages.set(id, ui.error);
    ui.error = "";
  }
  ui.busy.delete(id);
  render();
  load(false);
}

// ---- views ----

function render() {
  conn.textContent = !ui.token ? "not paired" : ui.live ? "● live" : "connecting…";
  conn.className = ui.live ? "small" : "muted small";
  const parts: Child[] = [];
  if (ui.error) parts.push(h("div", { class: "error" }, ui.error));
  if (!ui.token) {
    parts.push(pairView());
  } else if (ui.snap) {
    parts.push(tabView(), ...projectsView(), footerView());
  } else if (!ui.error) {
    parts.push(h("p", { class: "muted" }, "Loading…"));
  } else {
    parts.push(footerView());
  }
  app.replaceChildren(...(parts.filter(Boolean) as Node[]));
}

function pairView(): Node {
  const input = h("input", { type: "text", placeholder: "XXXX-XXXX", maxlength: "12", autofocus: true });
  const go = async () => {
    const code = input.value.trim();
    if (!code) return;
    try {
      const r = await new Api(undefined).pair(code, "Chrome");
      ui.token = r.token;
      await chrome.storage.local.set({ token: r.token, pairedId: r.id });
      api = new Api(r.token);
      ui.error = "";
      await load(true);
      listen();
    } catch (e) {
      ui.error = e instanceof Error ? e.message : String(e);
      render();
    }
  };
  // A handler set with onkeydown that returns false cancels the key, so this
  // must not return the comparison.
  input.onkeydown = (e) => {
    if (e.key === "Enter") go();
  };
  return h(
    "div",
    {},
    h("p", {}, "Pair this browser with alm-preview. In a terminal, run:"),
    h("p", {}, h("code", {}, "alm pv pair")),
    h("p", { class: "muted small" }, "and enter the code it prints. It works once, for five minutes."),
    h("div", { class: "pair" }, input, h("button", { class: "primary", onclick: go }, "Pair")),
  );
}

function tabView(): Child {
  const host = hostnameOf(ui.tab?.url);
  const info = findHost(ui.snap, host);
  if (!info || !ui.tab?.id) return null;
  const row = ui.snap!.previews.find((r) => r.id === info.id);
  const tabId = ui.tab.id;
  const active = ui.tabHeaders[info.host];
  const rules = headerRules(ui.snap, info.host);
  const targets = switchTargets(ui.snap, info);

  const choose = async (header: { name: string; value: string; target: string } | null) => {
    await send({ type: "set-header", tabId, host: info.host, header });
    ui.tabHeaders = await send({ type: "tab-headers", tabId });
    render();
    chrome.tabs.reload(tabId);
  };
  const addRule = async (target: Row) => {
    const value = slugOf(target.id);
    await run(info.id, async () => {
      await api.addHeaderRule({
        id: info.id,
        service: info.current ? undefined : info.service,
        current: info.current || undefined,
        to: target.id,
        header: `${SWITCH_HEADER}: ${value}`,
      });
      await choose({ name: SWITCH_HEADER, value, target: target.id });
    });
  };

  const radios: Child[] = [];
  if (rules.length) {
    radios.push(
      h(
        "label",
        {},
        h("input", { type: "radio", name: "be", checked: !active, onchange: () => choose(null) }),
        ` ${info.id} (default)`,
      ),
    );
    for (const r of rules) {
      const on = active && active.name.toLowerCase() === r.header!.name.toLowerCase() && active.value === r.header!.value;
      radios.push(
        h(
          "label",
          {},
          h("input", {
            type: "radio",
            name: "be",
            checked: Boolean(on),
            onchange: () => choose({ name: r.header!.name, value: r.header!.value, target: r.target }),
          }),
          ` ${r.target}.${r.target_service} `,
          h("span", { class: "muted small" }, `${r.header!.name}: ${r.header!.value}`),
          r.live ? null : h("span", { class: "tag" }, "not live"),
        ),
      );
    }
  }
  // A header this tab sends whose rule is gone: let it be cleared.
  if (active && !rules.some((r) => r.header!.value === active.value && r.header!.name.toLowerCase() === active.name.toLowerCase())) {
    radios.push(
      h("p", { class: "error small" }, `This tab sends ${active.name}: ${active.value}, but that rule is gone. `,
        h("a", { onclick: () => choose(null) }, "Stop sending it")),
    );
  }

  return h(
    "div",
    {},
    h("h2", {}, "This tab"),
    h(
      "div",
      { class: "card tab" },
      h(
        "div",
        { class: "row-head" },
        h("span", { class: `dot ${health(row?.state ?? "")}` }),
        h("span", { class: "name" }, info.id),
        h("span", { class: "muted" }, info.service),
        h("span", { class: "grow" }),
        info.current ? h("span", { class: "tag current" }, `${info.project}.localhost`) : null,
        active ? h("span", { class: "tag override" }, `→ ${slugOf(active.target)}`) : null,
      ),
      row ? h("div", { class: "meta" }, [row.branch, shortCommit(row.commit)].filter(Boolean).join(" · ")) : null,
      rules.length || targets.length
        ? h(
            "div",
            { class: "switch" },
            h("div", { class: "small muted" }, "Backend for this tab only:"),
            ...radios,
            targets.length
              ? h(
                  "div",
                  { class: "small" },
                  "Add: ",
                  ...targets.map((t) =>
                    h("button", { onclick: () => addRule(t), disabled: ui.busy.has(info.id) }, slugOf(t.id)),
                  ),
                )
              : null,
            h(
              "p",
              { class: "note" },
              `For a shared frontend: this tab sends a ${SWITCH_HEADER} header to ${info.host} and alm's proxy picks the backend. ` +
                `Cookies, logins and storage on ${info.host} are still shared with every tab, whichever backend answers; ` +
                `for separate logins use each preview's own address.`,
            ),
          )
        : null,
      ui.messages.get(info.id) ? h("div", { class: "note" }, ui.messages.get(info.id)) : null,
    ),
  );
}

function projectsView(): Child[] {
  const groups = byProject(ui.snap!.previews);
  if (!groups.length) {
    return [h("p", { class: "muted" }, "No previews yet. Run ", h("code", {}, "alm pv up"), " in a checkout with a manifest.")];
  }
  return groups.flatMap((g) => [h("h2", {}, g.project), ...g.rows.map(previewCard)]);
}

function previewCard(r: Row): Node {
  const busy = ui.busy.has(r.id);
  const url = publicURL(r);
  const st = health(r.state);
  const down = r.state.startsWith("down");
  const stopped = st === "off";
  const sleeping = r.state.startsWith("sleeping");
  const btn = (label: string, onclick: () => void, extra: Record<string, any> = {}) =>
    h("button", { onclick, disabled: busy || extra.disabled, class: extra.class, title: extra.title }, label);

  const actions = h(
    "div",
    { class: "actions" },
    url ? btn("Open", () => chrome.tabs.create({ url })) : null,
    url ? btn("Copy URL", () => copy(r.id, url)) : null,
    !r.current && !down ? btn("Use", () => run(r.id, () => api.action(r.id, "use").then((x) => x.message))) : null,
    !down && !stopped && !sleeping ? btn("Sleep", () => run(r.id, () => api.action(r.id, "sleep").then((x) => x.message)), { title: "Stop it; opening its address starts it again" }) : null,
    !down && !stopped ? btn("Stop", () => run(r.id, () => api.action(r.id, "stop").then((x) => x.message))) : null,
    sleeping ? btn("Wake", () => run(r.id, () => api.action(r.id, "wake").then((x) => x.message))) : null,
    !down && stopped && !sleeping ? btn("Start", () => run(r.id, () => api.action(r.id, "start").then((x) => x.message))) : null,
    btn(ui.logs.has(r.id) ? "Hide logs" : "Logs", () => toggleLogs(r.id)),
    btn("Remove…", () => {
      ui.confirm.has(r.id) ? ui.confirm.delete(r.id) : ui.confirm.set(r.id, { volumes: down });
      render();
    }, { class: "danger" }),
  );

  return h(
    "div",
    { class: "card" },
    h(
      "div",
      { class: "row-head" },
      h("span", { class: `dot ${st}`, title: r.state }),
      h("span", { class: "name" }, slugOf(r.id)),
      h("span", { class: "muted small" }, r.state),
      h("span", { class: "grow" }),
      r.memory ? h("span", { class: "muted small" }, r.memory) : null,
      r.current ? h("span", { class: "tag current", title: `https://${r.project}.localhost shows it` }, "current") : null,
    ),
    h(
      "div",
      { class: "meta" },
      [r.branch, shortCommit(r.commit)].filter(Boolean).join(" · ") || "no git info",
      r.folder_missing ? " · folder gone" : "",
    ),
    actions,
    busy ? h("div", { class: "note" }, "Working…") : null,
    ui.messages.get(r.id) ? h("div", { class: "note" }, ui.messages.get(r.id)) : null,
    ui.logs.has(r.id) ? h("pre", { class: "logs mono" }, ui.logs.get(r.id) || "…") : null,
    ui.confirm.has(r.id) ? confirmView(r) : null,
  );
}

function confirmView(r: Row): Node {
  const c = ui.confirm.get(r.id)!;
  const list = async () => {
    try {
      c.result = await api.down(r.id, c.volumes);
    } catch (e) {
      handleError(e);
    }
    c.busy = false;
    render();
  };
  if (!c.result && !c.busy) {
    c.busy = true;
    queueMicrotask(list);
  }
  const items = c.result?.deletions.flatMap((d) => d.items) ?? [];
  return h(
    "div",
    { class: "confirm" },
    h(
      "label",
      { class: "small" },
      h("input", {
        type: "checkbox",
        checked: c.volumes,
        onchange: (e: Event) => {
          c.volumes = (e.target as HTMLInputElement).checked;
          c.result = undefined;
          render();
        },
      }),
      " Also delete its data (volumes and images)",
    ),
    c.busy || !c.result
      ? h("div", { class: "note" }, "Listing what goes…")
      : h(
          "div",
          {},
          h("div", { class: "small" }, items.length ? "This removes:" : "Nothing left in Docker or alm; only its record goes."),
          h(
            "ul",
            { class: "mono small" },
            ...items.map((it) => h("li", {}, `${it.kind} ${it.name}${it.size ? ` (${it.size})` : ""}`)),
          ),
          c.volumes ? null : h("div", { class: "note" }, "Volumes and images are kept."),
          h(
            "div",
            { class: "actions", style: "margin-left:0" },
            h(
              "button",
              {
                class: "danger primary",
                onclick: () =>
                  run(r.id, async () => {
                    const res = await api.down(r.id, c.volumes, c.result!.token);
                    ui.confirm.delete(r.id);
                    return res.message;
                  }),
              },
              `Remove ${items.length ? `these ${items.length}` : "it"}`,
            ),
            h("button", { onclick: () => (ui.confirm.delete(r.id), render()) }, "Cancel"),
          ),
        ),
  );
}

function footerView(): Node {
  return h(
    "footer",
    { class: "small" },
    h(
      "label",
      {},
      h("input", {
        type: "checkbox",
        checked: ui.banner,
        onchange: async (e: Event) => {
          ui.banner = (e.target as HTMLInputElement).checked;
          await chrome.storage.local.set({ banner: ui.banner });
        },
      }),
      "Page banner",
    ),
    h("a", { onclick: () => load(true) }, "Refresh"),
    h("span", { style: "flex:1" }),
    h(
      "a",
      {
        onclick: async () => {
          try {
            await api.unpair();
          } catch {
            // revoke locally anyway
          }
          stream?.abort();
          await chrome.storage.local.remove("token");
          ui.token = undefined;
          ui.snap = undefined;
          render();
        },
      },
      "Unpair",
    ),
  );
}

async function toggleLogs(id: string) {
  if (ui.logs.has(id)) {
    ui.logs.delete(id);
    render();
    return;
  }
  ui.logs.set(id, "");
  render();
  try {
    ui.logs.set(id, (await api.logs(id, 40)).text || "(no output)");
  } catch (e) {
    ui.logs.set(id, e instanceof Error ? e.message : String(e));
  }
  render();
}

async function copy(id: string, url: string) {
  await navigator.clipboard.writeText(url);
  ui.messages.set(id, `Copied ${url}`);
  render();
}

// ---- start ----

async function main() {
  const stored = await chrome.storage.local.get(["token", "banner"]);
  ui.token = stored.token as string | undefined;
  ui.banner = Boolean(stored.banner);
  api = new Api(ui.token);
  // ?tab=ID picks the tab (for testing the popup in a tab of its own).
  const want = Number(new URLSearchParams(location.search).get("tab"));
  ui.tab = want
    ? await chrome.tabs.get(want).catch(() => undefined)
    : (await chrome.tabs.query({ active: true, currentWindow: true }))[0];
  if (ui.tab?.id) ui.tabHeaders = await send({ type: "tab-headers", tabId: ui.tab.id }).catch(() => ({}));
  render();
  if (ui.token) {
    await load(true);
    listen();
  }
}

main();
