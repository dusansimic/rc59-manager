import { expect, test } from "@playwright/test";
import { login, token } from "./helpers";

test.describe("auth", () => {
  test("without the launch token the API is refused and no data is shown", async ({ page }) => {
    await page.goto("/classrooms");
    // The page loads, but the API refuses it: the app shows the error, no classrooms.
    await expect(page.getByText(/unauthenticated/i).first()).toBeVisible();
    await expect(page.getByText("No classrooms yet.")).toBeHidden();
    await expect(page.getByRole("link", { name: /TEST/ })).toBeHidden();

    const res = await page.request.post("/api/rcm.v1.ClassroomService/ListClassrooms", {
      data: {},
    });
    expect(res.status()).toBe(401);
  });

  test("a wrong launch token is refused", async ({ page }) => {
    const res = await page.goto(`/?t=${token}-wrong`);
    expect(res?.status()).toBe(403);
    await expect(page.getByText("invalid launch token")).toBeVisible();
    const api = await page.request.post("/api/rcm.v1.ClassroomService/ListClassrooms", {
      data: {},
    });
    expect(api.status()).toBe(401);
  });

  test("a valid launch token opens the app with the session bar", async ({ page }) => {
    await login(page);
    await expect(page).toHaveURL(/\/classrooms$/);
    await expect(page.getByRole("button", { name: "Lock", exact: true })).toBeVisible();
    await expect(page.getByText(/: locked$/).first()).toBeVisible();
    const res = await page.request.post("/api/rcm.v1.ClassroomService/ListClassrooms", {
      data: {},
    });
    expect(res.ok()).toBeTruthy();
  });

  test("the Lock button is disabled while no account is unlocked", async ({ page }) => {
    await login(page);
    await expect(page.getByRole("button", { name: "Lock", exact: true })).toBeDisabled();
  });
});
