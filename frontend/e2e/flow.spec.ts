import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createConnection } from "node:net";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import { expect, type Page, test } from "@playwright/test";

// End-to-end flow against the fake classroom (mise run testenv:up).

const hostsFile = join(import.meta.dirname, "..", "..", ".dev", "testhosts.json");
const token = process.env.RCM_DEV_TOKEN ?? "e2e-token";
const shots = process.env.RCM_E2E_SHOTS;

interface TestHosts {
  hosts: { name: string; host: string; port: number }[];
}
const env: TestHosts | null = existsSync(hostsFile)
  ? (JSON.parse(readFileSync(hostsFile, "utf8")) as TestHosts)
  : null;

const hostName = (i: number) => env!.hosts[i]!.name;
const docker = (...args: string[]) => execFileSync("docker", args, { encoding: "utf8" });
const inHost = (i: number, script: string) => docker("exec", hostName(i), "sh", "-c", script);

// sshd sends its banner when it is ready (the docker proxy accepts earlier).
const reachable = (port: number) =>
  new Promise<boolean>((resolve) => {
    const s = createConnection({ host: "127.0.0.1", port });
    s.setTimeout(2000, () => s.destroy());
    s.on("data", (d) => {
      s.destroy();
      resolve(d.toString().startsWith("SSH-"));
    });
    s.on("error", () => resolve(false));
    s.on("close", () => resolve(false));
  });

async function waitReachable(port: number) {
  await expect.poll(() => reachable(port), { timeout: 30_000 }).toBe(true);
}

async function shot(page: Page, name: string) {
  if (shots) await page.screenshot({ path: join(shots, `${name}.png`) });
}

async function selectAllAndOpenTab(page: Page, tab: string) {
  await page.getByRole("button", { name: "All", exact: true }).click();
  await page.getByRole("tab", { name: tab }).click();
}

/** Wait for the job summary of the classroom page to show a finished job. */
async function jobDone(page: Page, text: RegExp) {
  await expect(page.getByText(text)).toBeVisible({ timeout: 60_000 });
}

test.describe("fake classroom", () => {
  test.skip(env === null, "the fake classroom is not running: mise run testenv:up");

  test("push, collect, run, clean, verify, retry, status", async ({ page }) => {
    const name = `rcm-e2e-${Date.now()}`;
    const src = join(homedir(), name);
    const collectRoot = mkdtempSync(join(tmpdir(), "rcm-e2e-collect-"));
    mkdirSync(src);
    writeFileSync(join(src, "a.txt"), "hello\n");
    mkdirSync(join(src, "sub"));
    writeFileSync(join(src, "sub", "b.txt"), "world\n");

    try {
      // Open the launch link.
      await page.goto(`/?t=${token}`);
      await expect(page.getByRole("heading", { name: "Classrooms" })).toBeVisible();

      // Collect folder in a temp dir.
      const settings = await page.request.post("/api/rcm.v1.SettingsService/GetSettings", {
        data: {},
      });
      expect(settings.ok()).toBeTruthy();
      const cur = (await settings.json()).settings;
      const upd = await page.request.post("/api/rcm.v1.SettingsService/UpdateSettings", {
        data: { settings: { ...cur, collectRoot } },
      });
      expect(upd.ok()).toBeTruthy();

      await page.getByRole("link", { name: /TEST/ }).first().click();
      await expect(page.getByText("3 online", { exact: true })).toBeVisible({ timeout: 30_000 });
      await shot(page, "01-classroom");

      // Push.
      await selectAllAndOpenTab(page, "Push");
      await page.getByRole("button", { name: "Browse..." }).click();
      await page.getByRole("button", { name: "Home", exact: true }).click();
      await page.getByRole("checkbox", { name: `Select ${name}` }).click();
      await page.getByRole("button", { name: /^Use 1 item/ }).click();
      await page.getByRole("button", { name: /^Push on 3 hosts/ }).click();
      // Locked: the unlock dialog opens.
      await page.getByLabel("Password").fill("teacher");
      await shot(page, "02-unlock");
      await page.getByRole("button", { name: "Unlock", exact: true }).click();
      await jobDone(page, /3\/3 ok/);
      await shot(page, "03-push-done");
      for (let i = 0; i < 3; i++) {
        expect(
          inHost(
            i,
            `stat -c '%U %n' /home/student/Desktop/${name}/a.txt /home/student/Desktop/${name}/sub/b.txt`,
          ),
        ).toBe(
          `student /home/student/Desktop/${name}/a.txt\nstudent /home/student/Desktop/${name}/sub/b.txt\n`,
        );
      }
      await page.getByRole("button", { name: "Clear" }).click();

      // Collect.
      await page.getByRole("tab", { name: "Collect" }).click();
      await page.locator("#col-src").fill(`{home}/Desktop/${name}`);
      await page.getByRole("button", { name: /^Collect on 3 hosts/ }).click();
      await jobDone(page, /3\/3 ok/);
      const folder = (await page.getByTestId("collect-path").innerText()).trim();
      await shot(page, "04-collect-done");
      expect(folder.startsWith(join(collectRoot, "TEST"))).toBe(true);
      for (const h of env!.hosts) {
        expect(readFileSync(join(folder, h.name, name, "a.txt"), "utf8")).toBe("hello\n");
        expect(readFileSync(join(folder, h.name, name, "sub", "b.txt"), "utf8")).toBe("world\n");
      }
      await page.getByRole("button", { name: "Clear" }).click();

      // Run whoami as the target user.
      await page.getByRole("tab", { name: "Run" }).click();
      await page.locator("#run-cmd").fill("whoami");
      await page.locator("#run-as").click();
      await page.getByRole("option", { name: /Target account/ }).click();
      await page.getByRole("button", { name: /^Run on 3 hosts/ }).click();
      await jobDone(page, /3\/3 ok/);
      await page.getByRole("link", { name: "Details" }).click();
      await page.getByRole("row", { name: new RegExp(hostName(0)) }).click();
      await expect(page.getByText("student", { exact: true }).first()).toBeVisible();
      await shot(page, "05-run-output");
      await page.keyboard.press("Escape");
      await page.goBack();
      await page.getByRole("button", { name: "Clear" }).click();

      // Clean: dry run, then delete after typing the classroom name.
      await page.getByRole("tab", { name: "Clean" }).click();
      await page.locator("#clean-path").fill(`{home}/Desktop/${name}`);
      await page.getByRole("button", { name: /^Dry run on 3 hosts/ }).click();
      await expect(page.getByText("Dry run done")).toBeVisible({ timeout: 60_000 });
      // 3 items under the folder: a.txt, sub, sub/b.txt (the count comes from the host).
      await expect(page.getByText(/3 entries|2 entries/).first()).toBeVisible();
      await shot(page, "06-clean-dry");
      expect(inHost(0, `ls -A /home/student/Desktop/${name} | wc -l`).trim()).toBe("2");
      await page.getByRole("button", { name: /^Delete on 3 hosts/ }).click();
      const confirm = page.getByRole("button", { name: "Delete", exact: true });
      await expect(confirm).toBeDisabled();
      await page.getByLabel(/Type/).fill("TEST");
      await confirm.click();
      // The summary of the dry run is still shown, so check the hosts.
      for (let i = 0; i < 3; i++) {
        await expect
          .poll(() => inHost(i, `ls -A /home/student/Desktop/${name} | wc -l`).trim(), {
            timeout: 60_000,
          })
          .toBe("0");
      }
      await jobDone(page, /3\/3 ok/);
      await page.getByRole("button", { name: "Clear" }).click();

      // Verify.
      await page.getByRole("tab", { name: "Verify" }).click();
      await page.getByRole("button", { name: /^Verify on 3 hosts/ }).click();
      await jobDone(page, /3\/3 ok/);
      await page.getByRole("button", { name: "Clear" }).click();

      // A stopped host: status turns offline, the job fails on it, retry works after the start.
      const last = env!.hosts[2]!;
      docker("stop", "-t", "1", last.name);
      try {
        await expect(page.getByText("2 online", { exact: true })).toBeVisible({ timeout: 40_000 });
        await shot(page, "07-offline");
        await page.getByRole("tab", { name: "Verify" }).click();
        await page.getByRole("button", { name: /^Verify on 3 hosts/ }).click();
        await jobDone(page, /2\/3 ok/);
        await expect(page.getByText(/1 failed/).first()).toBeVisible();
        await shot(page, "08-one-failed");
        docker("start", last.name);
        await waitReachable(last.port);
        await page.getByRole("link", { name: "Details" }).click();
        await page.getByRole("button", { name: /Retry failed/ }).click();
        await expect(page.getByText("1/1 ok").first()).toBeVisible({
          timeout: 60_000,
        });
        await shot(page, "09-retry-ok");
      } finally {
        docker("start", last.name);
      }
    } finally {
      rmSync(src, { recursive: true, force: true });
      rmSync(collectRoot, { recursive: true, force: true });
      for (let i = 0; i < (env?.hosts.length ?? 0); i++) {
        try {
          inHost(i, `rm -rf /home/student/Desktop/${name}`);
        } catch {
          // The container can be stopped.
        }
      }
    }
  });
});
