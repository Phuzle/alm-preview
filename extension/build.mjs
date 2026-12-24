// Builds the unpacked extension into dist/: bundles the TypeScript with
// esbuild, copies the manifest, HTML and CSS, and draws the icons.
import * as esbuild from "esbuild";
import { cpSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { deflateSync } from "node:zlib";

const watch = process.argv.includes("--watch");
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist/icons", { recursive: true });
cpSync("manifest.json", "dist/manifest.json");
cpSync("src/popup.html", "dist/popup.html");
cpSync("src/popup.css", "dist/popup.css");
for (const size of [16, 32, 48, 128]) writeFileSync(`dist/icons/${size}.png`, icon(size));

const opts = {
  entryPoints: { background: "src/background.ts", popup: "src/popup.ts", banner: "src/banner.ts" },
  outdir: "dist",
  bundle: true,
  format: "iife",
  target: "chrome120",
  logLevel: "info",
};
if (watch) {
  await (await esbuild.context(opts)).watch();
} else {
  await esbuild.build(opts);
}

// icon draws a rounded square with a "p" cut out, as a PNG, without
// image libraries.
function icon(n) {
  const px = Buffer.alloc(n * n * 4);
  const r = n * 0.22;
  const inside = (x, y) => {
    const cx = Math.min(Math.max(x, r), n - r), cy = Math.min(Math.max(y, r), n - r);
    return (x - cx) ** 2 + (y - cy) ** 2 <= r * r;
  };
  // the letter: a bowl and a stem, in units of n
  const letter = (x, y) => {
    const u = x / n, v = y / n;
    const stem = u > 0.3 && u < 0.42 && v > 0.28 && v < 0.82;
    const d = Math.hypot(u - 0.52, v - 0.45);
    const bowl = d < 0.2 && d > 0.09 && u > 0.36;
    return stem || bowl;
  };
  for (let y = 0; y < n; y++) {
    for (let x = 0; x < n; x++) {
      const i = (y * n + x) * 4;
      if (!inside(x + 0.5, y + 0.5)) continue;
      const on = letter(x + 0.5, y + 0.5);
      px[i] = on ? 255 : 0x09; px[i + 1] = on ? 255 : 0x69; px[i + 2] = on ? 255 : 0xda; px[i + 3] = 255;
    }
  }
  const raw = Buffer.alloc((n * 4 + 1) * n);
  for (let y = 0; y < n; y++) px.copy(raw, y * (n * 4 + 1) + 1, y * n * 4, (y + 1) * n * 4);
  const chunk = (type, data) => {
    const len = Buffer.alloc(4); len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type), data]);
    const crc = Buffer.alloc(4); crc.writeUInt32BE(crc32(td));
    return Buffer.concat([len, td, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(n, 0); ihdr.writeUInt32BE(n, 4); ihdr[8] = 8; ihdr[9] = 6;
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ihdr), chunk("IDAT", deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}

function crc32(buf) {
  let c = ~0;
  for (const b of buf) {
    c ^= b;
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
  }
  return ~c >>> 0;
}
