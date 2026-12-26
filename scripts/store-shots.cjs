// Renders the popup with sample data at 1280x800 for the Chrome Web Store.
// Usage: PW=/path/to/node_modules/playwright node scripts/store-shots.cjs extension/dist build/store
// Needs Playwright with its Chrome for Testing (branded Chrome ignores --load-extension).
const { chromium } = require(process.env.PW);
const fs = require('fs'), os = require('os'), path = require('path');
const ext = process.argv[2], out = process.argv[3];
const now = new Date().toISOString();
const row = (id, state, cur, branch, mem) => {
  const [project, slug] = id.split('/');
  return { id, project, dir: `/Users/you/src/${project}/${slug}`, branch, commit: 'a1b2c3d', state, current: cur,
    urls: { web: `https://${slug}.${project}.localhost`, api: `https://api.${slug}.${project}.localhost` }, memory: mem };
};
const snap = {
  previews: [
    row('shop/main', 'running', false, 'main', '412MiB'),
    row('shop/checkout', 'running', true, 'feat/checkout', '398MiB'),
    row('shop/payments', 'sleeping', false, 'feat/payments', ''),
    row('sso/main', 'running', false, 'main', '640MiB'),
  ],
  hosts: [], routes: [],
};
(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'pvshots-'));
  const ctx = await chromium.launchPersistentContext(dir, {
    headless: false, viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1,
    args: ['--headless=new', '--use-mock-keychain', '--password-store=basic',
      `--disable-extensions-except=${ext}`, `--load-extension=${ext}`],
  });
  await ctx.route('https://preview.localhost/**', async (route) => {
    const u = new URL(route.request().url());
    if (u.pathname === '/api/events') {
      return route.fulfill({ status: 200, headers: { 'content-type': 'text/event-stream' },
        body: `event: snapshot\ndata: ${JSON.stringify(snap)}\n\n` });
    }
    if (u.pathname.startsWith('/api/previews') && !u.pathname.includes('/logs')) return route.fulfill({ json: snap });
    if (u.pathname === '/api/health') return route.fulfill({ json: { ok: true, version: '0.6.0' } });
    return route.fulfill({ json: {} });
  });
  const sw = ctx.serviceWorkers()[0] || await ctx.waitForEvent('serviceworker');
  const id = new URL(sw.url()).host;
  await sw.evaluate(() => chrome.storage.local.set({ token: 'demo', pairedId: 'demo' }));
  const page = await ctx.newPage();
  await page.goto(`chrome-extension://${id}/popup.html`);
  await page.waitForTimeout(1500);
  await page.addStyleTag({ content: `html{background:linear-gradient(135deg,#1f2937,#111827);min-height:100vh;display:flex;align-items:center;justify-content:center}body{box-shadow:0 20px 60px rgba(0,0,0,.5);border-radius:12px;overflow:hidden;zoom:1.6}` });
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(out, 'screenshot-1280x800.png') });
  // unpaired view
  await sw.evaluate(() => chrome.storage.local.remove('token'));
  await page.reload(); await page.waitForTimeout(800);
  await page.addStyleTag({ content: `html{background:linear-gradient(135deg,#1f2937,#111827);min-height:100vh;display:flex;align-items:center;justify-content:center}body{box-shadow:0 20px 60px rgba(0,0,0,.5);border-radius:12px;overflow:hidden;zoom:1.6}` });
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(out, 'screenshot-pair-1280x800.png') });
  await ctx.close();
  fs.rmSync(dir, { recursive: true, force: true });
})().catch((e) => { console.error(e); process.exit(1); });
