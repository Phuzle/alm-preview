import path from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

// The extension's popup: a second entry sharing src/lib and src/components
// with the app. Built straight into the extension (extension/build.mjs runs
// this after bundling the service worker and banner), with relative paths,
// no inline scripts and no remote code, as MV3 wants.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": path.resolve(import.meta.dirname, "src") } },
  base: "./",
  publicDir: "popup-public",
  build: {
    outDir: process.env.POPUP_OUT ?? path.resolve(import.meta.dirname, "../extension/dist"),
    emptyOutDir: false,
    assetsDir: "popup-assets",
    modulePreload: { polyfill: false },
    target: "chrome120",
    rollupOptions: { input: { popup: path.resolve(import.meta.dirname, "popup.html") } },
  },
})
