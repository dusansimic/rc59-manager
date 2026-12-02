import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig } from "@playwright/test";

// Needs: `mise run build` and `mise run testenv:up` (the task test:e2e does both).
// The server uses a new empty database and the dev token from mise.local.toml.
const port = process.env.RCM_PORT ?? "15117";
const token = process.env.RCM_DEV_TOKEN ?? "e2e-token";
const db = join(mkdtempSync(join(tmpdir(), "rcm-e2e-")), "rc59.db");

export default defineConfig({
  testDir: "./e2e",
  timeout: 180_000,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [["github"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    viewport: { width: 1300, height: 900 },
    trace: process.env.CI ? "retain-on-failure" : "off",
  },
  webServer: {
    command: `dist/rc59-manager-linux-amd64 --dev --dev-seed --no-open --db ${db} --listen 127.0.0.1:${port}`,
    cwd: "..",
    port: Number(port),
    env: { RCM_DEV_TOKEN: token },
    reuseExistingServer: false,
    timeout: 20_000,
  },
});
