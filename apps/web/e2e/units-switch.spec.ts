// The footer's Inches and Metric switch in a real browser (MEDI-901): what only the browser and Next.js's
// own refresh show. Each test has a made-up session of its own, because the stand-in API keeps a
// session's units.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const FORECAST = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const ALERTS = "/notifications?area=red-mountain-pass";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

async function signIn(context: BrowserContext, info: TestInfo, name: string) {
  const baseURL = info.project.use.baseURL!;
  await keepInside(context, baseURL);
  const value = `${name}-${info.project.name}-${info.repeatEachIndex}-${info.retry}`;
  await context.addCookies([{ name: SESSION_COOKIE, value, url: baseURL }]);
  return value;
}

const group = (page: Page) => page.getByRole("group", { name: "Units" });
const button = (page: Page, name: "Inches" | "Metric") =>
  group(page).getByRole("button", { name, exact: true });
async function expectPressed(page: Page, name: "Inches" | "Metric") {
  const other = name === "Inches" ? "Metric" : "Inches";
  await expect(button(page, name)).toHaveAttribute("aria-pressed", "true");
  await expect(button(page, other)).toHaveAttribute("aria-pressed", "false");
}
/** A mark that is gone when the browser loads a new document. */
const mark = (page: Page) =>
  page.evaluate(() => void Object.assign(window, { sameDocument: true }));
const isMarked = (page: Page) => page.evaluate(() => "sameDocument" in window);

test("GivenTheForecast_WhenMetricIsChosenByKeyboard_ThenThePageChangesInPlaceAndItFollowsTheAccount", async ({
  page,
  context,
  browser,
  baseURL,
}, info) => {
  const session = await signIn(context, info, "units");
  await page.goto(FORECAST);
  const facts = page.locator(".head-facts:visible");
  await expect(facts).toContainText("11,018 ft");
  await expectPressed(page, "Inches");
  await mark(page);

  await button(page, "Inches").focus();
  await page.keyboard.press("Tab");
  await expect(button(page, "Metric")).toBeFocused();
  await page.keyboard.press("Space");
  await expectPressed(page, "Metric");
  await expect(facts).toContainText("3,358 m");
  await expect(page.locator("main")).not.toContainText("11,018 ft");
  await expect(group(page)).not.toHaveAttribute("aria-busy", "true");
  await expectPressed(page, "Metric");
  // The same document, with the keyboard where it was.
  expect(await isMarked(page)).toBe(true);
  await expect(button(page, "Metric")).toBeFocused();

  // Another device: a browser of its own, signed in to the same account.
  const other = await browser.newContext();
  await keepInside(other, baseURL!);
  await other.addCookies([{ name: SESSION_COOKIE, value: session, url: baseURL! }]);
  const there = await other.newPage();
  await there.goto(new URL("/areas", baseURL).href);
  await expectPressed(there, "Metric");
  // Visible: while the list streams in, the page holds it in a second, hidden main.
  await expect(there.locator("main:visible")).toContainText(" cm");
  await other.close();
});

test("GivenThePageBefore_WhenTheUnitsChangeAndBackIsPressed_ThenItIsInTheNewUnits", async ({
  page,
  context,
}, info) => {
  await signIn(context, info, "units-back");
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 37.8989, longitude: -107.7128 });
  await page.goto(ALERTS);
  const snow = page
    .getByRole("group", { name: "Snow in the next 24 hours", exact: true })
    .getByLabel("At least");
  await expect(snow.locator("option:checked")).toHaveText("6″");
  await mark(page);
  await page.getByRole("button", { name: "Use my location" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Red Mountain Pass");
  await button(page, "Metric").click();
  await expect(page.locator(".head-facts:visible")).toContainText("3,358 m");
  await page.goBack();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Alerts");
  expect(await isMarked(page)).toBe(true);
  await expect(snow.locator("option:checked")).toHaveText("15 cm");
  await expectPressed(page, "Metric");
});

test("GivenUnitsChangedInAnotherTab_WhenThisOneMovesToAnotherPage_ThenTheSwitchFollowsThePage", async ({
  page,
  context,
}, info) => {
  await signIn(context, info, "units-tabs");
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 37.8989, longitude: -107.7128 });
  await page.goto("/areas");
  await expectPressed(page, "Inches");
  const other = await context.newPage();
  await other.goto("/areas");
  await button(other, "Metric").click();
  await expect(other.locator("main:visible")).toContainText(" cm");
  await expect(group(other)).not.toHaveAttribute("aria-busy", "true");
  await other.close();

  await mark(page);
  // A move within the app, which keeps the layout and the footer in it. The menu's links don't.
  await page.getByRole("button", { name: "Use my location" }).click();
  await expect(page.locator(".head-facts:visible")).toContainText("3,358 m");
  expect(await isMarked(page)).toBe(true);
  await expectPressed(page, "Metric");
});

test("GivenAnAlertStillSaving_WhenTheUnitsChange_ThenTheListKeepsItAndReadsInMetric", async ({
  page,
  context,
}, info) => {
  await signIn(context, info, "units-alerts");
  await page.goto(ALERTS);
  const snow = page.getByRole("group", { name: "Snow in the next 24 hours", exact: true });
  await snow.getByLabel("Email").check();
  await snow.getByLabel("Phone").check();
  await button(page, "Metric").click();
  const row = page.locator("#alerts-red-mountain-pass:visible");
  await expect(row).toContainText("15 cm or more of snow in 24 hours");
  await expect(row.getByRole("status")).toHaveText("Saved.");
  await page.reload();
  await expect(snow.getByLabel("Email")).toBeChecked();
  await expect(snow.getByLabel("Phone")).toBeChecked();
  await expect(snow.locator("option:checked")).toHaveText("15 cm");
});

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenTheUnitsDontSave_In_${colorScheme}_ThenTheSwitchGoesBackSaysSoAndTheFooterFits`, async ({
    page,
    context,
  }, info) => {
    await signIn(context, info, "no-units-save");
    await page.emulateMedia({ colorScheme });
    await page.goto("/areas");
    await expectPressed(page, "Inches");
    await button(page, "Metric").click();
    const footer = page.locator("footer.shell-foot");
    await expect(footer.getByRole("alert")).toHaveText(
      "Your units didn't save. Try again in a few minutes.",
    );
    await expectPressed(page, "Inches");

    const fits = await footer.evaluate((foot) => ({
      sideways: document.documentElement.scrollWidth - innerWidth,
      outside: [...foot.querySelectorAll("button, a, p")]
        .filter((e) => {
          const { left, right } = e.getBoundingClientRect();
          return left < 0 || right > innerWidth;
        })
        .map((e) => e.textContent),
      heights: [...foot.querySelectorAll("button, a")].map((e) =>
        Math.round(e.getBoundingClientRect().height),
      ),
    }));
    expect(fits.sideways).toBeLessThanOrEqual(0);
    expect(fits.outside).toEqual([]);
    expect(Math.min(...fits.heights)).toBeGreaterThanOrEqual(44);
    await footer.scrollIntoViewIfNeeded();
    await page.evaluate(() => scrollTo(0, document.documentElement.scrollHeight));
    const name = `units-switch${colorScheme === "dark" ? "-dark" : ""}-${info.project.name}.png`;
    const saved = info.outputPath(name);
    await page.screenshot({ path: saved });
    mkdirSync(SCREENSHOTS, { recursive: true });
    copyFileSync(saved, join(SCREENSHOTS, name));
  });
}

test("GivenNoConnection_WhenUnitsAreChosen_ThenThePageStaysAndSaysItCouldntConfirm", async ({
  page,
  context,
}, info) => {
  await signIn(context, info, "units-offline");
  await page.goto("/areas");
  await expectPressed(page, "Inches");
  await context.setOffline(true);
  await button(page, "Metric").click();
  await expect(page.locator("footer.shell-foot").getByRole("alert")).toContainText(
    "Medi couldn't confirm",
  );
  await expectPressed(page, "Inches");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Areas");
});

test("GivenNobodySignedIn_WhenThePublicPagesOpen_ThenThereIsNoUnitsSwitch", async ({
  page,
  context,
  baseURL,
}) => {
  await keepInside(context, baseURL!);
  for (const path of ["/sign-in", "/welcome"]) {
    await page.goto(path);
    await expect(page.locator("h1")).toBeVisible();
    await expect(page.getByRole("group", { name: "Units", includeHidden: true })).toHaveCount(0);
  }
});
