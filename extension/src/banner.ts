// The optional thin page banner, on *.localhost pages of a preview. Off
// unless turned on in the popup. It asks the service worker; a content
// script can't call the API itself (it would send the page's Origin).

import { bannerText, type HostInfo, type Row, type TabHeader } from "./lib/state";
import { send } from "./messages";

interface PageInfo {
  show: boolean;
  info?: HostInfo;
  row?: Row;
  header?: TabHeader;
}

const ID = "alm-preview-banner";

async function render() {
  if (sessionStorage.getItem(ID + "-hidden")) return;
  let r: PageInfo;
  try {
    r = await send<PageInfo>({ type: "page-info", url: location.href });
  } catch {
    return;
  }
  document.getElementById(ID)?.remove();
  if (!r?.show || !r.info) return;

  const host = document.createElement("div");
  host.id = ID;
  const root = host.attachShadow({ mode: "closed" });
  root.innerHTML = `
    <style>
      .bar { position: fixed; left: 0; right: 0; bottom: 0; z-index: 2147483647;
        height: 20px; display: flex; align-items: center; gap: 8px; padding: 0 8px;
        font: 11px/20px ui-monospace, SFMono-Regular, Menlo, monospace;
        background: rgba(36, 41, 47, .88); color: #fff; }
      .bar.override { background: rgba(130, 80, 223, .92); }
      .text { flex: 1; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
      button { all: unset; cursor: pointer; padding: 0 4px; opacity: .8; }
      button:hover { opacity: 1; }
    </style>
    <div class="bar" part="bar"><span class="text"></span><button title="Hide for this tab">×</button></div>`;
  const bar = root.querySelector(".bar") as HTMLElement;
  if (r.header) bar.classList.add("override");
  (root.querySelector(".text") as HTMLElement).textContent = bannerText(r.info, r.row, r.header);
  (root.querySelector("button") as HTMLElement).onclick = () => {
    sessionStorage.setItem(ID + "-hidden", "1");
    host.remove();
  };
  document.documentElement.appendChild(host);
}

render();
chrome.storage.onChanged.addListener((c) => {
  if (c.banner || c.tabs) render();
});
