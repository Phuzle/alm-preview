// Builds the unpacked extension into dist/: bundles the service worker and
// the page banner with esbuild, copies the manifest and icons
// (scripts/icons.cjs renders those), then builds the popup, a React page
// in the web/ workspace (web/vite.popup.config.ts), into the same folder.
// The popup needs bun; ALM_PREVIEW_SKIP_POPUP=1 leaves it out.
import * as esbuild from "esbuild";
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, rmSync } from "node:fs";

const watch = process.argv.includes("--watch");
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist", { recursive: true });
cpSync("manifest.json", "dist/manifest.json");
cpSync("icons", "dist/icons", { recursive: true });

const opts = {
  entryPoints: { background: "src/background.ts", banner: "src/banner.ts" },
  outdir: "dist",
  bundle: true,
  format: "iife",
  target: "chrome120",
  logLevel: "info",
};

if (!process.env.ALM_PREVIEW_SKIP_POPUP) {
  const run = (...args) => execFileSync("bun", args, { cwd: "../web", stdio: "inherit" });
  if (!existsSync("../web/node_modules")) run("install", "--frozen-lockfile");
  run("run", "build:popup");
  if (!existsSync("dist/popup.html")) throw new Error("the popup's build left no dist/popup.html");
}

if (watch) {
  await (await esbuild.context(opts)).watch();
} else {
  await esbuild.build(opts);
}
