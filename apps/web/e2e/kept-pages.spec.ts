// The installed app with no signal, in a real browser with the real service worker (MEDI-651): the
// Areas page and a forecast loaded before still open, with their age, and signing out deletes them.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

/** An ID token as proxy.ts reads it: only the account's id, with no signature. */
function tokenFor(sub: string): string {
  const part = (value: object) => Buffer.from(JSON.stringify(value)).toString("base64url");
  return `${part({ alg: "none" })}.${part({ sub })}.x`;
}

const signIn = (context: BrowserContext, baseURL: string, sub: string) =>
  context.addCookies([{ name: SESSION_COOKIE, value: tokenFor(sub), url: baseURL }]);

const keptAddresses = (page: Page) =>
  page.evaluate(async () => {
    const store = (await caches.has("medi-pages")) ? await caches.open("medi-pages") : null;
    return ((await store?.keys()) ?? []).map(({ url }) => new URL(url).search || "areas").sort();
  });

const banner = (page: Page) => page.locator(".kept-banner");
const LOADED = (words: string) =>
  new RegExp(`^No connection\\. Showing the ${words} loaded [A-Z][a-z]{2} \\d+:\\d{2} [AP]M\\.$`);

/** Opens Medi as its installed app does, twice: the worker is there from the second page on. */
async function openInstalled(page: Page) {
  await page.addInitScript(() => Object.assign(navigator, { standalone: true }));
  await page.goto("/areas");
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
    if (navigator.serviceWorker.controller) return;
    await new Promise((done) =>
      navigator.serviceWorker.addEventListener("controllerchange", done, { once: true }),
    );
  });
  await page.goto("/areas");
  await expect.poll(() => keptAddresses(page)).toEqual(["areas"]);
}

test("GivenPagesLoadedBefore_WhenThereIsNoSignal_ThenTheyOpenWithTheirAgeAndSignOutDeletesThem", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await keepInside(context, baseURL!);
  const mismatches: string[] = [];
  page.on("console", (message) => {
    if (/hydrat|#418|#423|#425/i.test(message.text())) mismatches.push(message.text());
  });
  page.on("pageerror", (error) => mismatches.push(error.message));
  await signIn(context, baseURL!, "kept-1");
  await openInstalled(page);
  await page.getByRole("link", { name: "Red Mountain Pass", exact: true }).first().click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Red Mountain Pass");
  await expect.poll(() => keptAddresses(page)).toHaveLength(2);
  await expect(banner(page)).toBeEmpty();

  await context.setOffline(true);
  await page.goto("/areas");
  await expect(banner(page)).toHaveText(LOADED("forecasts"));
  await expect(page.locator(".areas-table .danger-chip").first()).toBeVisible();
  await page
    .getByRole("button", { name: /more elevation/ })
    .first()
    .click();
  await expect(page.locator(".areas-table .area-elevation").first()).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("kept-areas.png"), fullPage: true });

  // From the kept Areas page to the kept forecast, asked for at another of its views.
  await page.getByRole("link", { name: "Red Mountain Pass", exact: true }).first().click();
  await expect(banner(page)).toHaveText(LOADED("forecast"));
  await expect(page.locator(".forecast-top [class*='danger-swatch-']").first()).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("kept-forecast.png"), fullPage: true });
  await page.goto(`${page.url()}&view=charts`);
  await expect(banner(page)).toHaveText(LOADED("forecast"));
  expect(page.url()).not.toContain("view=charts");

  // Past the forecast's valid time: no rating, no colour, and since when there is no new one.
  await page.clock.setFixedTime(new Date(Date.now() + 5 * 24 * 60 * 60 * 1000));
  await page.reload();
  await expect(page.getByText(/^No new avalanche forecast since /).first()).toBeVisible();
  await expect(page.locator("main :is([class*='danger-swatch-'], .ai-paragraph)")).toHaveCount(0);
  await expect(page.getByText(/expired/i)).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("kept-forecast-over.png"), fullPage: true });
  await page.goto("/areas");
  await expect(page.getByText(/^No new avalanche forecast since /).first()).toBeVisible();
  await expect(page.locator(".areas-table [class*='danger-swatch-']")).toHaveCount(0);
  await expect(page.getByText(/expired/i)).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("kept-areas-over.png"), fullPage: true });

  // A page that wasn't loaded before.
  await page.goto("/forecast?latitude=51.3&longitude=-117.5&area=rogers-pass");
  await expect(page.getByText(/wasn't loaded on this device before/)).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("not-loaded.png"), fullPage: true });
  expect(mismatches).toEqual([]);

  await context.setOffline(false);
  await page.goto("/areas");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Areas");
  await expect(banner(page)).toBeEmpty();
  await page.goto("/sign-in");
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByText("You're signed out.")).toBeVisible();
  expect(await keptAddresses(page)).toEqual([]);
});

test("GivenAKeptPage_WhenAnotherAccountOrNoSessionOpensMedi_ThenItIsGone", async ({
  page,
  context,
  baseURL,
}) => {
  await keepInside(context, baseURL!);
  await signIn(context, baseURL!, "kept-2");
  await openInstalled(page);
  await page.getByRole("link", { name: "Red Mountain Pass", exact: true }).first().click();
  await expect.poll(() => keptAddresses(page)).toHaveLength(2);

  await signIn(context, baseURL!, "kept-3");
  await page.goto("/areas");
  // Only the new account's own page is there.
  await expect.poll(() => keptAddresses(page)).toEqual(["areas"]);

  // The proxy sends a visitor with no session on to sign-in.
  await context.clearCookies();
  await page.goto("/areas");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Sign in");
  expect(await keptAddresses(page)).toEqual([]);
});
