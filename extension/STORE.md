# Chrome Web Store listing

What to enter in the developer dashboard for the alm-preview extension. The
package is `alm-preview-webstore.zip` from a release (the same build as
`alm-preview-extension.zip`, without `"key"`, which the store refuses).
Screenshots: `scripts/store-shots.cjs` (Playwright) writes them to `build/store/`.
The icons and these images come from `assets/*.svg`; redraw them with
`PW=/path/to/node_modules/playwright node scripts/icons.cjs`.

## Package

- Store icon: `extension/store/icon-128.png` (96x96 art, 16 px transparent
  padding; the same image as the manifest's 128 icon)
- Small promo tile: `extension/store/promo-440x280.png`
- Visibility: **Unlisted**
- Category: Developer Tools
- Language: English

## Description

Short (from the manifest): Your alm-preview stacks: open, switch, start and
stop previews, and pick a tab's backend.

Long:

```
alm-preview runs one copy of a project's Docker Compose stack per git worktree, each at its own https://*.localhost address, through the alm dev-tool manager. This extension is its control panel in the browser.

• See every preview: branch, commit, state, memory, and which one is current
• Open, start, stop, sleep, wake and remove previews
• Make a preview the project's current one (https://PROJECT.localhost)
• Pick which backend answers a tab: a per-tab header, so two tabs on the same address can show different previews
• A badge and an optional banner on preview pages

It talks only to the alm-preview service on your own machine (https://preview.localhost, 127.0.0.1). Pair it once with `alm pv pair`. It needs alm and the alm-preview plugin: https://github.com/phuzle/alm-preview

Nothing leaves your computer: no analytics, no remote servers.
```

## Privacy practices

- **Single purpose:** Manage the local alm-preview development stacks running
  on this computer and choose which local preview answers a tab.
- **storage:** Keeps the pairing token for the local alm-preview service and
  the user's banner setting.
- **declarativeNetRequestWithHostAccess:** Adds a header to requests from one
  tab to a `*.localhost` address, so that tab is answered by the preview the
  user picked.
- **scripting:** Before reusing an open tab of the local dashboard at
  https://preview.localhost, checks that the tab has no open dialog or
  unsaved input, so opening the dashboard from the popup never throws away
  the user's work. Only runs on that local dashboard; nothing is sent
  anywhere.
- **Host permissions (`https://*.localhost/*`, `http://*.localhost/*`):** The
  previews and the local service live at `*.localhost` addresses on this
  computer; the extension reads their state from https://preview.localhost and
  shows a banner on preview pages.
- **Content script (banner on `*.localhost`):** Shows which preview answered
  the page. Same host permissions; nothing is read from the page.
- **Remote code:** No. All code is in the package.
- **Data usage:** collects none of the listed categories. Certify: not sold,
  not used for unrelated purposes, not used for credit.
- **Privacy policy URL:**
  https://github.com/phuzle/alm-preview/blob/main/extension/PRIVACY.md

## After the first upload

The store assigns its own extension ID. Put it in
`internal/api/api.go` (`StoreExtensionID`) so the local API accepts it, and
set the repository variables `CWS_PUBLISHER_ID` and `CWS_ITEM_ID`, and the
secrets `CWS_CLIENT_ID`, `CWS_CLIENT_SECRET` and `CWS_REFRESH_TOKEN`, so each
GitHub release is uploaded and submitted for review by the release workflow.
