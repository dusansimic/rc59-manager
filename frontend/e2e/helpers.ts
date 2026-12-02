import { expect, type Page } from "@playwright/test";

export const token = process.env.RCM_DEV_TOKEN ?? "e2e-token";

/** Open the launch link: the server sets the session cookie and the app opens. */
export async function login(page: Page) {
  await page.goto(`/?t=${token}`);
  await expect(page.getByRole("heading", { name: "Classrooms" })).toBeVisible();
}

/** A name that is unique for this run and test (letters, digits and dashes). */
export function uniqueName(prefix: string) {
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
}
