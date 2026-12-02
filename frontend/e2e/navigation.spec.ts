import { expect, test } from "@playwright/test";
import { login } from "./helpers";

test.describe("navigation", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  for (const [link, heading] of [
    ["Jobs", "Jobs"],
    ["Accounts", "Accounts"],
    ["Settings", "Settings"],
    ["Classrooms", "Classrooms"],
  ] as const) {
    test(`the ${link} page loads from the sidebar`, async ({ page }) => {
      await page.getByRole("navigation").first().getByRole("link", { name: link }).click();
      await expect(page).toHaveURL(new RegExp(`/${link.toLowerCase()}$`));
      await expect(page.getByRole("heading", { name: heading, level: 1 })).toBeVisible();
    });
  }

  test("an unknown route shows the not found page", async ({ page }) => {
    await page.goto("/no/such/page");
    await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();
    await page.getByRole("link", { name: "Go to classrooms" }).click();
    await expect(page.getByRole("heading", { name: "Classrooms" })).toBeVisible();
  });

  test("a setting stays after reload", async ({ page }) => {
    await page.goto("/settings");
    const field = page.getByLabel("Output cap (KB)");
    await expect(field).not.toHaveValue("");
    const before = await field.inputValue();
    const next = before === "321" ? "322" : "321";
    try {
      await field.fill(next);
      await page.getByRole("button", { name: "Save settings" }).click();
      await expect(page.getByText("Settings saved")).toBeVisible();
      await page.reload();
      await expect(page.getByLabel("Output cap (KB)")).toHaveValue(next);
    } finally {
      await page.getByLabel("Output cap (KB)").fill(before);
      await page.getByRole("button", { name: "Save settings" }).click();
      await expect(page.getByText("Settings saved").first()).toBeVisible();
    }
  });
});
