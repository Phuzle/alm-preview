import path from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, type PluginOption } from "vite"

// The API this dev server sends /api to: the service on this machine.
const api = process.env.ALM_PREVIEW_API ?? "https://preview.localhost"

export default defineConfig(async () => {
  const plugins: PluginOption[] = [react(), tailwindcss()]
  // MOCK=1 answers /api from web/mock instead (rare states included).
  if (process.env.MOCK) {
    const { mockApi } = await import("./mock/server.ts")
    plugins.push(mockApi())
  }
  return {
    plugins,
    resolve: { alias: { "@": path.resolve(import.meta.dirname, "src") } },
    build: {
      outDir: "dist/app",
      emptyOutDir: true,
      // The app only; the extension's popup is built by
      // vite.popup.config.ts (into extension/dist), sharing src/lib and
      // src/components.
      rollupOptions: { input: { app: path.resolve(import.meta.dirname, "index.html") } },
    },
    server: {
      port: 5173,
      proxy: process.env.MOCK
        ? undefined
        : Object.fromEntries(
            ["/api", "/login", "/theme.js"].map((p) => [
              p,
              {
                target: api,
                changeOrigin: true,
                secure: false,
                // The API wants its own Origin on changes; the dev page's
                // origin is localhost.
                configure: (proxy: { on: (e: string, fn: (req: { getHeader(n: string): unknown; setHeader(n: string, v: string): void }) => void) => void }) =>
                  proxy.on("proxyReq", (req) => {
                    if (req.getHeader("origin")) req.setHeader("origin", "https://preview.localhost")
                  }),
              },
            ]),
          ),
    },
  }
})
