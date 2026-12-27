// Builds the unpacked extension into dist/: bundles the TypeScript with
// esbuild, copies the manifest, HTML, CSS and icons (scripts/icons.cjs renders those).
import * as esbuild from "esbuild";
import { cpSync, mkdirSync, rmSync } from "node:fs";

const watch = process.argv.includes("--watch");
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist", { recursive: true });
cpSync("manifest.json", "dist/manifest.json");
cpSync("src/popup.html", "dist/popup.html");
cpSync("src/popup.css", "dist/popup.css");
cpSync("icons", "dist/icons", { recursive: true });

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
