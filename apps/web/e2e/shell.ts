import type { Page } from "@playwright/test";

/** Switches the active business through the switcher at the top of the sidebar (A-03). */
export async function chooseBusiness(page: Page, businessId: string): Promise<void> {
  await page
    .getByRole("button", { name: /^Ganti usaha/ })
    .first()
    .click();
  await page.locator(`[data-business-id="${businessId}"]`).click();
}
