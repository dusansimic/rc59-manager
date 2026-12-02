import { expect, test } from "@playwright/test";
import { login, uniqueName } from "./helpers";

test("create a classroom, add, edit and remove a host, delete the classroom", async ({ page }) => {
  const name = uniqueName("e2e-room");
  const renamed = `${name}-x`;
  const host = uniqueName("pc");
  await login(page);

  // Create: the app opens the hosts page of the new classroom.
  await page.getByRole("button", { name: "New classroom" }).click();
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("heading", { name })).toBeVisible();
  await expect(page).toHaveURL(/\/classrooms\/\d+\/hosts$/);
  await expect(page.getByText("No hosts.")).toBeVisible();

  // Add a host that does not exist.
  await page.getByRole("button", { name: "Add host" }).click();
  await page.getByLabel("Hostname").fill(host);
  await page.getByLabel("Address").fill("127.0.0.1");
  await page.getByLabel("Port").fill("1");
  await page.getByLabel("Label", { exact: true }).fill("front");
  await page.getByRole("button", { name: "Save" }).click();
  const row = page.getByRole("row", { name: new RegExp(host) });
  await expect(row).toBeVisible();
  await expect(row).toContainText("front");
  await expect(page.getByText("1 hosts")).toBeVisible();

  // Edit the host.
  await row.getByRole("button", { name: "Edit" }).click();
  await page.getByLabel("Label", { exact: true }).fill("back");
  await page.getByLabel("Port").fill("2");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(row).toContainText("back");
  await expect(row.getByRole("cell", { name: "2", exact: true })).toBeVisible();

  // Wrong values are refused.
  await row.getByRole("button", { name: "Edit" }).click();
  await page.getByLabel("Port").fill("70000");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("1 to 65535")).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();

  // Remove the host.
  await page.getByRole("checkbox", { name: `Select ${host}` }).click();
  await page.getByRole("button", { name: /^Delete 1 selected/ }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(row).toBeHidden();
  await expect(page.getByText("No hosts.")).toBeVisible();

  // Rename the classroom.
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByLabel("Name", { exact: true }).fill(renamed);
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("heading", { name: renamed })).toBeVisible();

  // Delete the classroom with the confirm dialog (cancel first).
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
  const confirm = page.getByRole("alertdialog");
  await expect(confirm).toContainText(`Delete classroom "${renamed}"?`);
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("heading", { name: renamed })).toBeVisible();

  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(page).toHaveURL(/\/classrooms$/);
  await expect(page.getByRole("heading", { name: "Classrooms" })).toBeVisible();
  await expect(page.getByRole("link", { name: new RegExp(renamed) })).toBeHidden();
});

test("a classroom without a name is refused", async ({ page }) => {
  await login(page);
  await page.getByRole("button", { name: "New classroom" }).click();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Required")).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toBeHidden();
});
