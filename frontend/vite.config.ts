import path from "node:path";
import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vitest/config";

const here = path.dirname(fileURLToPath(import.meta.url));
const backendPort = process.env.RCM_PORT ?? "7459";
const backend = `http://127.0.0.1:${backendPort}`;

// Dev only: the launch token exchange (/?t=<token>) must happen on the
// backend. This plugin forwards it, so the cookie is set for the Vite origin.
function rcmDevAuth(): Plugin {
  return {
    name: "rcm-dev-auth",
    apply: "serve",
    configureServer(server) {
      server.middlewares.use(async (req, res, next) => {
        const url = new URL(req.url ?? "/", "http://localhost");
        if (url.pathname !== "/" || !url.searchParams.has("t")) return next();
        try {
          const r = await fetch(
            `${backend}/?t=${encodeURIComponent(url.searchParams.get("t") ?? "")}`,
            {
              redirect: "manual",
              headers: { host: `127.0.0.1:${backendPort}` },
            },
          );
          const cookies = r.headers.getSetCookie();
          if (cookies.length > 0) res.setHeader("Set-Cookie", cookies);
          res.statusCode = r.status === 302 ? 302 : r.status;
          if (r.status === 302) res.setHeader("Location", "/");
          res.end(r.status === 302 ? "" : "launch token refused by the backend");
        } catch {
          res.statusCode = 502;
          res.end("backend is not running");
        }
      });
      server.httpServer?.once("listening", () => {
        const token = process.env.RCM_DEV_TOKEN;
        const port = server.config.server.port ?? 5173;
        if (token) console.log(`\n  open: http://localhost:${port}/?t=${token}\n`);
      });
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), rcmDevAuth()],
  resolve: { alias: { "@": path.resolve(here, "src") } },
  server: {
    host: "127.0.0.1",
    proxy: {
      // changeOrigin sets the Host header to the backend, which checks it.
      "/api": { target: backend, changeOrigin: true },
    },
  },
  build: {
    // The Go binary embeds this folder. `mise run build` re-creates .gitkeep.
    outDir: "../backend/internal/web/dist",
    emptyOutDir: true,
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test/setup.ts"],
    coverage: {
      provider: "v8",
      reporter: ["text", "lcov"],
      reportsDirectory: "coverage",
      include: ["src/**"],
      exclude: ["src/gen/**", "src/components/ui/**", "src/**/*.test.*", "src/test/**"],
    },
  },
});
