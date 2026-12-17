import { expect, test } from "@playwright/test";
import { Allmend, login } from "./allmend";

// Phones: wide tables keep their row headers while scrolling right (short
// form, with a legend); the Arbeitswege form shows one month at a time.
const app = new Allmend(8193);

test.describe.configure({ mode: "serial" });
test.use({ viewport: { width: 390, height: 844 } });
test.afterAll(async () => app.dispose());

test.beforeEach(async ({ page }) => {
  await app.start();
  await login(page, app);
});

const year = { year: "2025", car_dist_km: "6", train_dist_km: "32", bike_dist_km: "9" };

test("Arbeitswege form: one month at a time, all months are saved", async ({ page }) => {
  expect((await page.request.post(`${app.url}/arbeitswege`, { form: { ...year, workdays_0: "21" }, maxRedirects: 0 })).status()).toBe(303);
  await page.goto(`${app.url}/arbeitswege/2025/bearbeiten`);

  // Not the current year: January first; the other months are hidden.
  await expect(page.getByLabel("Arbeitstage Jan")).toHaveValue("21");
  await expect(page.getByLabel("Arbeitstage Mai")).toBeHidden();

  await page.locator('label[for="aw-m4"]').click();
  await expect(page.getByLabel("Arbeitstage Jan")).toBeHidden();
  await page.getByLabel("Arbeitstage Mai").fill("19");
  await page.getByLabel("Homeoffice Mai").fill("19");
  await page.getByRole("button", { name: "Speichern" }).click();
  await page.waitForURL(/\/arbeitswege\?jahr=2025/);

  const rows = page.locator("table.months tbody tr");
  // Jan kept although hidden while saving, May saved; the month radios are not submitted.
  await expect(rows.first().locator("td").nth(0)).toHaveText("21");
  await expect(rows.first().locator("td").nth(4)).toHaveText("19");
});

test("Arbeitswege overview: row headers stay and show their short form", async ({ page }) => {
  await page.goto(`${app.url}/arbeitswege?jahr=2025`);
  const wrap = page.locator(".table-wrap");
  const head = page.locator("table.months tbody th").first();
  await expect(head.locator(".lbl-short")).toHaveText("Arb.");
  await expect(head.locator(".lbl-short")).toBeVisible();
  await expect(head.locator(".lbl-long")).toBeHidden();
  await expect(page.locator(".lbl-legend")).toContainText("Arb. = Arbeitstage");

  const before = await head.boundingBox();
  await wrap.evaluate((e) => {
    e.scrollLeft = 400;
  });
  expect(await wrap.evaluate((e) => e.scrollLeft)).toBeGreaterThan(0);
  expect((await head.boundingBox())?.x).toBe(before?.x);
});
