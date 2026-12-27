// Renders the icon PNGs and store images from assets/*.svg.
// Usage: PW=/path/to/node_modules/playwright node scripts/icons.cjs
// Needs Playwright with its Chrome for Testing. Also writes a contact sheet
// to build/icons-contact-sheet.png for checking by eye.
const { chromium } = require(process.env.PW || 'playwright');
const fs = require('fs'), path = require('path');
process.chdir(path.join(__dirname, '..'));

const svg = (name) => fs.readFileSync(`assets/${name}.svg`, 'utf8');
const sized = (name, size, viewBox) => {
  let s = svg(name).replace(/ width="\d+" height="\d+">/, ` width="${size}" height="${size}">`);
  return viewBox ? s.replace(/viewBox="[^"]*"/, `viewBox="${viewBox}"`) : s;
};

const outputs = [
  ['extension/icons/16.png', sized('icon-16', 16)],
  ['extension/icons/32.png', sized('icon-16', 32)], // 16 px @2x in the toolbar
  ['extension/icons/48.png', sized('icon', 48, '16 16 96 96')], // no margin
  ['extension/icons/128.png', sized('icon', 128)],
  ['extension/store/icon-128.png', sized('icon', 128)],
];

const promo = `<div style="width:440px;height:280px;box-sizing:border-box;display:flex;flex-direction:column;align-items:center;justify-content:center;background:#1E1B4B;color:#fff;font-family:system-ui,sans-serif">
  ${sized('icon', 132, '16 16 96 96')}
  <div style="font-size:36px;font-weight:700;margin-top:24px;letter-spacing:-.5px">alm-preview</div>
  <div style="font-size:17px;margin-top:6px;color:#C7D2FE">One live preview per git worktree</div>
</div>`;

(async () => {
  const browser = await chromium.launch({ channel: 'chromium' });
  const shot = async (file, html, width, height, transparent) => {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    // A new page each time: a reused one can screenshot stale tiles.
    const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
    await page.setContent(`<style>html,body{margin:0}svg{display:block}</style>${html}`);
    await page.screenshot({ path: file, omitBackground: transparent, fullPage: true });
    await page.close();
  };
  for (const [file, s] of outputs) {
    const size = Number(s.match(/<svg[^>]* width="(\d+)"/)[1]);
    await shot(file, s, size, size, true);
  }
  await shot('extension/store/promo-440x280.png', promo, 440, 280, false);

  // Contact sheet: each PNG at 1x, and the small ones enlarged pixel by pixel.
  const img = (file, w, h = w) =>
    `<img width="${w}" height="${h}" style="image-rendering:pixelated" src="data:image/png;base64,${fs.readFileSync(file).toString('base64')}">`;
  const row = (bg, fg) => `<div style="display:flex;gap:28px;align-items:center;padding:24px;background:${bg};color:${fg};font:12px system-ui">
    ${[16, 32, 48, 128].map((n) => `<div style="text-align:center">${img(`extension/icons/${n}.png`, n)}<div>${n}</div></div>`).join('')}
    <div style="text-align:center">${img('extension/icons/16.png', 128)}<div>16 ×8</div></div>
    <div style="text-align:center">${img('extension/icons/32.png', 128)}<div>32 ×4</div></div>
    <div style="text-align:center">${img('extension/icons/48.png', 144)}<div>48 ×3</div></div>
  </div>`;
  const sheet = [['#ffffff', '#000'], ['#dee1e6', '#000'], ['#35363a', '#fff'], ['#202124', '#fff']]
    .map(([bg, fg]) => row(bg, fg)).join('') +
    `<div style="padding:24px;background:#888">${img('extension/store/promo-440x280.png', 440, 280)}</div>`;
  await shot('build/icons-contact-sheet.png', sheet, 860, 1040, false);
  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
