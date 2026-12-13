import { expect, test } from "@playwright/test";
import { Allmend, login, person } from "./allmend";

// ADRs offline and offline-first: pages from the copy on the device (at once
// for Kopie zuerst, else while the server is unreachable), an outbox for the
// three offline forms, a visible error everywhere else.
const app = new Allmend(8191);

test.describe.configure({ mode: "serial" });
test.afterAll(async () => app.dispose());

test.beforeEach(async ({ page }) => {
  await app.start(); // a previous test may have stopped it
  await login(page, app);
});

type Page = import("@playwright/test").Page;
const outboxLink = (page: Page) => page.locator("[data-outbox]");
const chip = (page: Page) => page.locator("[data-kopie]");
/** tour saves a tour directly on the server, past the worker (another device). */
async function tour(page: Page, date: string, title: string): Promise<void> {
  // Following the redirect also takes the one-time message ("Gespeichert").
  const r = await page.request.post(`${app.url}/velo/touren`, { form: { date, km: "10", title } });
  expect(r.ok()).toBe(true);
}
/** reloadedByItself: the page replaced itself with a newer one (ADR offline-first). */
const reloadedByItself = (page: Page) => page.evaluate(() => Object.keys(sessionStorage).some((k) => k.startsWith("allmend-neu:")));

test("pages opened before are readable offline, others say so", async ({ page }) => {
  await page.goto(`${app.url}/velo`);
  await app.stop();

  await page.goto(`${app.url}/velo`);
  await expect(chip(page)).toContainText("Offline ·");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

  await page.goto(`${app.url}/finanzen`);
  await expect(page.getByRole("heading", { name: "Offline nicht verfügbar" })).toBeVisible();

  await page.goto(`${app.url}/schiffe`);
  await expect(page.getByText("Schiffe versenken braucht eine Verbindung.")).toBeVisible();
});

test("a tour entered offline is transferred once the server is back", async ({ page }) => {
  await page.goto(`${app.url}/velo/touren/neu`);
  await app.stop();

  await page.getByLabel("Datum").fill("2026-11-12");
  await page.getByLabel("Distanz (km)").fill("31.5");
  await page.getByLabel("Titel").fill("Offline-Runde");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(page.getByRole("heading", { name: "Offline gespeichert" })).toBeVisible();
  await expect(outboxLink(page)).toHaveText("1 nicht übertragen");

  await app.start();
  await page.goto(`${app.url}/velo/touren?jahr=2026`);
  await expect(outboxLink(page)).toBeHidden();
  // The transfer changed Velo: the page replaces itself.
  await expect(page.getByText("Offline-Runde")).toBeVisible();
});

test("a server that does not answer slows down only the first page", async ({ page }) => {
  await page.goto(`${app.url}/velo`);
  await page.goto(`${app.url}/velo/touren/neu`);
  await app.hang();

  // The first check waits until the server counts as unreachable …
  await page.goto(`${app.url}/velo`);
  await expect(chip(page)).toContainText("Offline ·", { timeout: 12_000 });

  // … after that, pages and offline forms answer from the device at once.
  const started = Date.now();
  await page.goto(`${app.url}/velo/touren/neu`);
  await expect(chip(page)).toContainText("Offline ·");
  await page.getByLabel("Datum").fill("2026-12-13");
  await page.getByLabel("Distanz (km)").fill("8");
  await page.getByLabel("Titel").fill("Funkloch-Runde");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(page.getByRole("heading", { name: "Offline gespeichert" })).toBeVisible();
  expect(Date.now() - started).toBeLessThan(4000);

  // Back online: the first page is current again and the tour is transferred.
  await app.start();
  await page.goto(`${app.url}/velo/touren?jahr=2026`);
  await expect(chip(page)).toBeHidden();
  await expect(outboxLink(page)).toBeHidden();
  await expect(page.getByText("Funkloch-Runde")).toBeVisible();
});

test("a Kopie-zuerst page shows the copy at once and replaces it with a newer one", async ({ page }) => {
  await tour(page, "2024-05-01", "Vorher");
  await page.goto(`${app.url}/velo/touren?jahr=2024`);
  await tour(page, "2024-06-01", "Andernorts erfasst"); // behind the worker's back

  await page.goto(`${app.url}/velo/touren?jahr=2024`);
  await expect(page.getByRole("link", { name: "Andernorts erfasst" })).toBeVisible();
  expect(await reloadedByItself(page)).toBe(true);
  await expect(chip(page)).toBeHidden();
});

test("a page with typed input is not replaced; the chip offers the newer one", async ({ page }) => {
  await page.goto(`${app.url}/velo/touren/neu`);
  await app.stop();
  await page.getByLabel("Datum").fill("2026-10-10");
  await page.getByLabel("Distanz (km)").fill("5");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(outboxLink(page)).toHaveText("1 nicht übertragen");

  await page.goto(`${app.url}/velo/touren/neu`);
  await page.getByLabel("Titel").fill("Halb ausgefüllt");
  // Back online: the transfer changes Velo, so this page is outdated.
  await app.start();
  await page.evaluate(() => dispatchEvent(new Event("online")));
  await expect(outboxLink(page)).toBeHidden();
  await expect(chip(page)).toHaveText("Neu – aktualisieren");
  await expect(page.getByLabel("Titel")).toHaveValue("Halb ausgefüllt");
  expect(await reloadedByItself(page)).toBe(false);
});

test("after saving, the list comes from the server", async ({ page }) => {
  await tour(page, "2023-05-01", "Vorher");
  await page.goto(`${app.url}/velo/touren?jahr=2023`);
  await page.goto(`${app.url}/velo/touren/neu`);
  await page.getByLabel("Datum").fill("2023-08-15");
  await page.getByLabel("Distanz (km)").fill("55");
  await page.getByLabel("Titel").fill("Gleich sichtbar");
  await page.getByRole("button", { name: "Speichern" }).click();
  await page.goto(`${app.url}/velo/touren?jahr=2023`);
  await expect(page.getByRole("link", { name: "Gleich sichtbar" })).toBeVisible();
  expect(await reloadedByItself(page)).toBe(false);
});

test("an entry saved offline shows in its list until it is transferred", async ({ page }) => {
  await tour(page, "2022-04-01", "Vorher");
  await page.goto(`${app.url}/velo/touren?jahr=2022`);
  await page.goto(`${app.url}/velo/touren/neu`);
  await app.stop();
  await page.getByLabel("Datum").fill("2022-05-01");
  await page.getByLabel("Distanz (km)").fill("21.5");
  await page.getByLabel("Titel").fill("Unterwegs erfasst");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(page.getByRole("heading", { name: "Offline gespeichert" })).toBeVisible();

  await page.goto(`${app.url}/velo/touren?jahr=2022`);
  const row = page.getByRole("row", { name: /Unterwegs erfasst/ });
  await expect(row).toContainText("noch nicht übertragen");
  await expect(row).toContainText("21,5");

  await app.start();
  await page.reload();
  await expect(outboxLink(page)).toBeHidden();
  await expect(page.getByRole("link", { name: "Unterwegs erfasst" })).toBeVisible();
  await expect(page.getByText("noch nicht übertragen")).toBeHidden();
});

test("an expense saved offline shows in its group until it is transferred", async ({ page }) => {
  const kim = await person(page, app, "kim@example.org", "Kim", ["ausgaben"]);
  const r = await page.request.post(`${app.url}/ausgaben`, { form: { name: "Unterwegs", person: kim }, maxRedirects: 0 });
  expect(r.status()).toBe(303);
  const group = (r.headers().location ?? "").split("?")[0];
  await page.request.get(`${app.url}${group}`); // takes the one-time message
  await page.goto(`${app.url}${group}`);
  await page.goto(`${app.url}${group}/neu`);
  await app.stop();
  await page.getByLabel("Datum").fill("2026-12-12");
  await page.getByLabel("Beschreibung").fill("Bergbeizli");
  await page.getByLabel("Betrag").fill("42.5");
  await page.locator("label", { hasText: "Auswärts essen" }).click();
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(page.getByRole("heading", { name: "Offline gespeichert" })).toBeVisible();

  // The group had no entries: its list appears just for the waiting one.
  await page.goto(`${app.url}${group}`);
  const row = page.getByRole("row", { name: /Bergbeizli/ });
  await expect(row).toContainText("noch nicht übertragen");
  await expect(row).toContainText("42,50 EUR");
  await expect(row).toContainText("12.12.2026");

  await app.start();
  await page.reload();
  await expect(outboxLink(page)).toBeHidden();
  await expect(page.getByRole("link", { name: "Bergbeizli" })).toBeVisible();
  await expect(page.getByText("noch nicht übertragen")).toBeHidden();
});

test("every start of the app renews the copies on the device", async ({ page, context }) => {
  await tour(page, "2021-03-01", "Vorher");
  await page.goto(`${app.url}/velo/touren?jahr=2021`);
  await tour(page, "2021-04-04", "Aufgefrischt");

  const started = await context.newPage(); // a new start: its own session
  await started.goto(`${app.url}/`);
  await expect
    .poll(() => started.evaluate(async (url) => (await (await caches.match(url))?.text()) ?? "", `${app.url}/velo/touren?jahr=2021`))
    .toContain("Aufgefrischt");
});

test("renewing the copies is marked as the worker's own request, no visit", async ({ page, context }) => {
  // Opening an Ausgaben group counts as a visit and moves the marks of what
  // others changed; the worker renewing its copies in the background must not.
  const url = `${app.url}/velo/touren?jahr=2021`;
  await tour(page, "2021-03-01", "Vorher");
  await page.goto(url);
  const renewals: string[] = [];
  context.on("request", async (req) => {
    if (req.serviceWorker() && req.url() === url) renewals.push((await req.allHeaders())["allmend-hintergrund"] ?? "");
  });
  const started = await context.newPage(); // a new start renews every copy
  await started.goto(`${app.url}/`);
  await expect.poll(() => renewals).toContain("1");
});

test("a form that needs a connection is not kept offline", async ({ page }) => {
  await page.goto(`${app.url}/velo/velos/neu`);
  await app.stop();
  await page.getByLabel("Name").fill("Rennvelo");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(page.getByRole("heading", { name: "Offline – Änderung nicht möglich" })).toBeVisible();
  await expect(outboxLink(page)).toBeHidden();
});

test("a stale offline change is rejected, shown and can be corrected", async ({ page }) => {
  const year = {
    year: "2025",
    car_dist_km: "7.6",
    train_dist_km: "15",
    bike_dist_km: "18",
  };
  expect((await page.request.post(`${app.url}/arbeitswege`, { form: year, maxRedirects: 0 })).status()).toBe(303);
  await page.goto(`${app.url}/arbeitswege/2025/bearbeiten`);
  await app.stop();
  await page.getByLabel("Arbeitstage Jan").fill("20");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(page.getByRole("heading", { name: "Offline gespeichert" })).toBeVisible();

  // Meanwhile someone else saves the year (version 1 → 2).
  await app.start();
  const other = await page.request.post(`${app.url}/arbeitswege/2025`, { form: { ...year, base: "1", workdays_1: "18" }, maxRedirects: 0 });
  expect(other.status()).toBe(303);

  await page.goto(`${app.url}/offline`);
  const item = page.locator(".outbox-item");
  await expect(item).toContainText("Arbeitswege 2025");
  await expect(item).toContainText("Vom Server abgelehnt (409)");
  await expect(outboxLink(page)).toHaveText("1 nicht übertragen (1 abgelehnt)");

  await item.getByRole("link", { name: "Antwort ansehen" }).click();
  await expect(page.getByRole("alert")).toContainText("inzwischen anderswo geändert");
  await page.getByRole("button", { name: "Speichern" }).click();
  await page.waitForURL(/\/arbeitswege\?jahr=2025/);

  await page.goto(`${app.url}/offline`);
  await expect(page.getByText("Alles übertragen.")).toBeVisible();
  await expect(outboxLink(page)).toBeHidden();
});

test("logout warns while entries are not transferred", async ({ page }) => {
  await page.goto(`${app.url}/velo/touren/neu`);
  await app.stop();
  await page.getByLabel("Datum").fill("2026-11-13");
  await page.getByLabel("Distanz (km)").fill("12");
  await page.getByRole("button", { name: "Speichern" }).click();
  await expect(outboxLink(page)).toHaveText("1 nicht übertragen");

  await page.locator(".user summary").click();
  await page.getByRole("button", { name: "Abmelden" }).click();
  await expect(page.getByRole("alert")).toContainText("gehen beim Abmelden verloren");

  // Discarding empties the outbox.
  await page.goto(`${app.url}/offline`);
  await page.getByRole("button", { name: "Verwerfen" }).click();
  await expect(page.getByText("Alles übertragen.")).toBeVisible();
});

test("logging out removes the offline copies", async ({ page }) => {
  await page.goto(`${app.url}/velo`);
  await page.locator(".user summary").click();
  await page.getByRole("button", { name: "Abmelden" }).click();
  await page.waitForURL(`${app.url}/`);
  expect(await page.evaluate(async () => (await caches.keys()).length)).toBe(0);
  await app.stop();
  await expect(page.goto(`${app.url}/velo`)).rejects.toThrow(/ERR_CONNECTION_REFUSED/);
});
