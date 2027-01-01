// The pages the installed app keeps for when there is no connection (MEDI-651), in a real browser with
// the real service worker. The browser's network is switched off for the offline part. What the worker
// does on a slow network, and with each kind of answer, is in lib/kept-pages-worker.test.ts.
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const FORECAST = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";

/** A session token that names an account, as far as the web server reads it. The stand-in takes any. */
const token = (account: string) =>
  `e30.${Buffer.from(JSON.stringify({ sub: account })).toString("base64url")}.e30`;

const signIn = (context: BrowserContext, baseURL: string, account: string) =>
  context.addCookies([{ name: SESSION_COOKIE, value: token(account), url: baseURL }]);

/** The kept pages' keys in the browser's store. */
const kept = (page: Page) =>
  page.evaluate(async () => {
    if (!(await caches.has("medi-kept-1"))) return [];
    const requests = await (await caches.open("medi-kept-1")).keys();
    return requests
      .map(({ url }) => new URL(url).pathname)
      .filter((path) => /^\/kept\/(areas|forecast)/.test(path))
      .sort();
  });

/** When the kept Areas page's data was loaded, in ms. */
const areasLoadedAt = (page: Page) =>
  page.evaluate(async () => {
    const answer = await caches.match("/kept/areas");
    return (JSON.parse(answer!.headers.get("x-kept")!) as { loadedAt: number }).loadedAt;
  });

const OVERVIEW = "/kept/forecast/red-mountain-pass/overview";

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await context.addInitScript(() => {
    Object.defineProperty(navigator, "standalone", { get: () => true });
    // A machine with no network card says it is offline although it reaches this test's server.
    Object.defineProperty(navigator, "onLine", { get: () => true });
  });
});

test("GivenPagesLoadedInTheApp_WhenTheConnectionGoes_ThenTheirCopiesShowUntilSignOut", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const picture = (name: string) =>
    page.screenshot({ path: testInfo.outputPath(`${name}.png`), fullPage: true });
  await signIn(context, baseURL!, `offline-${testInfo.project.name}`);

  await page.goto("/areas");
  await expect.poll(() => kept(page)).toEqual(["/kept/areas"]);
  // Refresh loads data and no page; the copy follows it.
  const first = await areasLoadedAt(page);
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect.poll(() => areasLoadedAt(page)).toBeGreaterThan(first);
  await page.getByRole("link", { name: "Red Mountain Pass", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Red Mountain Pass");
  await expect(page.locator(".kept-banner")).toHaveCount(0);
  await expect.poll(() => kept(page)).toEqual(["/kept/areas", OVERVIEW]);
  await picture("live-overview");
  // A view opened inside the page is kept as well.
  await page.getByRole("navigation", { name: "Area sections" }).getByText("Avalanche").click();
  await expect(page).toHaveURL(/view=avalanche/);
  await expect
    .poll(() => kept(page))
    .toEqual(["/kept/areas", "/kept/forecast/red-mountain-pass/avalanche", OVERVIEW]);
  await page.getByRole("link", { name: "Charts" }).click();
  await expect(page).toHaveURL(/view=charts/);
  await expect
    .poll(() => kept(page))
    .toEqual(expect.arrayContaining(["/kept/forecast/red-mountain-pass/charts"]));

  await context.setOffline(true);
  const banner = page.getByRole("status").filter({ hasText: "No connection." });
  await page.goto("/areas");
  await expect(banner).toHaveText(
    /^No connection\. Showing the forecast loaded (Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d+:\d\d [AP]M\. ?.*Try again$/,
  );
  await expect(page.locator(".areas-table .danger-chip").first()).toBeAttached();
  await page.getByRole("button", { name: "Safety" }).click();
  await expect(page.locator(".areas-table:visible")).toHaveAttribute("data-group", "safety");
  await picture("kept-areas");
  await page.getByRole("link", { name: "Red Mountain Pass", exact: true }).click();
  await expect(banner).toBeVisible();
  await expect(page.locator("#avalanche .danger-chip").first()).toBeVisible();
  expect(await page.evaluate(() => document.fonts.check("16px sofia"))).toBe(true);
  await picture("kept-overview");
  await page
    .getByRole("link", { name: /^Avalanche/ })
    .first()
    .click();
  await expect(banner).toBeVisible();
  await expect(page.locator(".danger-block").first()).toBeVisible();
  await picture("kept-avalanche");
  const width = await page.evaluate(() => [
    document.documentElement.scrollWidth,
    window.innerWidth,
  ]);
  expect(width[0]).toBeLessThanOrEqual(width[1]!);

  await page.getByRole("link", { name: "Charts" }).click();
  await expect(banner).toBeVisible();
  await picture("kept-charts");

  // Not opened before: Medi's own page, not the browser's.
  await page.getByRole("link", { name: "Snowpack", exact: true }).click();
  await expect(page.getByText("was not loaded on this device before")).toBeVisible();
  await picture("not-kept");
  await page.goto("/forecast");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Red Mountain Pass");

  // The avalanche forecast's time passes: at once on an open page, and before a new one shows.
  await page.goto(FORECAST);
  await page.evaluate(async () => {
    const store = await caches.open("medi-kept-1");
    for (const request of await store.keys()) {
      if (!/\/kept\/(areas|forecast)/.test(request.url)) continue;
      const answer = (await store.match(request))!;
      const copy = JSON.parse(
        (await answer.text()).replaceAll(/"until":"[^"]*"/g, '"until":"2026-01-01T00:00:00Z"'),
      ) as object;
      await store.put(request, new Response(JSON.stringify(copy), { headers: answer.headers }));
    }
    for (const part of document.querySelectorAll<HTMLElement>("[data-valid-until]")) {
      part.dataset.validUntil = "2026-01-01T00:00:00Z";
    }
    document.dispatchEvent(new Event("visibilitychange"));
  });
  const noDanger = async () => {
    await expect(page.getByText(/^No new avalanche forecast since/).first()).toBeAttached();
    const danger = "[class*='danger-swatch'], [class*='danger-1'], .danger-chip, .danger-block";
    await expect(page.locator(danger)).toHaveCount(0);
    await expect(page.locator(".ai-paragraph")).toHaveCount(0);
    expect((await page.locator("body").innerText()).toLowerCase()).not.toContain("expired");
  };
  await noDanger();
  await page.goto(FORECAST);
  await noDanger();
  await picture("kept-overview-ended");
  await page.goto(`${FORECAST}&view=avalanche`);
  await noDanger();
  await expect(page.locator(".ai-suggestions")).toHaveCount(0);
  await expect(page.locator("#avalanche-text")).toHaveCount(0);
  await picture("kept-avalanche-ended");
  await page.goto("/areas");
  await noDanger();
  await picture("kept-areas-ended");
  expect(errors).toEqual([]);

  // The connection is back: the live page by itself. The event is sent here, because a machine
  // with no network card never sends its own.
  await context.setOffline(false);
  await expect(async () => {
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    await expect(page.locator(".kept-banner")).toHaveCount(0, { timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
  await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();

  await page.goto("/sign-in");
  expect(await kept(page)).not.toEqual([]);
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByText("You're signed out.")).toBeVisible();
  await expect.poll(() => kept(page)).toEqual([]);
  await context.setOffline(true);
  await page.goto("/areas");
  await expect(page.getByText("was not loaded on this device before")).toBeVisible();
});

test("GivenAnotherAccount_WhenAnyPageOpens_ThenTheFirstOnesPagesAreGone", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  const name = testInfo.project.name;
  await signIn(context, baseURL!, `first-${name}`);
  await page.goto(FORECAST);
  await expect.poll(() => kept(page)).toEqual([OVERVIEW]);
  await signIn(context, baseURL!, `second-${name}`);
  await page.goto("/notifications");
  expect(await kept(page)).toEqual([]);

  // A session that ended: gone before the sign-in page shows.
  await page.goto("/areas");
  await expect.poll(() => kept(page)).toEqual(["/kept/areas"]);
  await context.clearCookies();
  await page.goto("/areas");
  await expect(page).toHaveURL(/\/sign-in\?next=/);
  expect(await kept(page)).toEqual([]);
});
