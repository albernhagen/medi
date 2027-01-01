// The choice of models on the charts, kept with the account (MEDI-428): what only a real browser shows,
// which are the page before its scripts run, a second device, Back, and a save with no connection.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

/** An account of the test's own: the stand-in API keeps a choice by token until it stops. */
const account = (name: string, { project, repeatEachIndex, retry }: TestInfo) =>
  `${name}-${project.name}-${repeatEachIndex}-${retry}`;

async function signIn(context: BrowserContext, url: string, value: string) {
  await keepInside(context, url);
  await context.addCookies([{ name: SESSION_COOKIE, value, url }]);
}

async function openCharts(page: Page) {
  await page.goto(`${AREA}&view=charts`);
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
}

const box = (page: Page, model: string) =>
  page.getByRole("checkbox", { name: `${model} line`, exact: true });
const lines = (page: Page, model: string) =>
  page.locator(`.field-hours:visible .plot .line.model-${model}`);
const notSaved = (page: Page) => page.locator(".key-failure:visible");
/** Waits until a press is saved: the server action's answer. */
const saving = (page: Page) =>
  page.waitForResponse((r) => r.request().method() === "POST" && r.url().includes("/forecast"));

test("GivenAModelSwitchedOff_WhenAnotherDeviceOpensCharts_ThenItsLineIsNeverDrawn", async ({
  page,
  context,
  baseURL,
  browser,
}, testInfo) => {
  const token = account("models", testInfo);
  await signIn(context, baseURL!, token);
  await openCharts(page);
  await expect(lines(page, "ecmwf").first()).toBeAttached();
  const saved = saving(page);
  await box(page, "ECMWF").uncheck();
  await expect(lines(page, "ecmwf")).toHaveCount(0);
  await saved;
  await expect(notSaved(page)).toHaveCount(0);

  // The other device's page before any script runs is the first thing its reader sees.
  const other = await browser.newContext({ javaScriptEnabled: false });
  await signIn(other, baseURL!, token);
  const still = await other.newPage();
  const html = await (await still.goto(`${AREA}&view=charts`))!.text();
  expect(html).not.toContain('class="line model-ecmwf" d=');
  expect(html).toContain('class="line model-gfs" d=');
  await other.close();

  // Back to a page the browser kept, which the server drew before the next change.
  await page.reload();
  await expect(box(page, "ECMWF")).not.toBeChecked();
  const again = saving(page);
  await page.getByRole("button", { name: "Show all" }).click();
  await again;
  await page.getByRole("link", { name: "Overview" }).click();
  await expect(page).toHaveURL(/view=overview/);
  await page.goBack();
  await expect(box(page, "ECMWF")).toBeChecked();
});

test("GivenASaveThatFails_ThenTheLineStaysOffAndThePageSaysItWasNotSaved", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await signIn(context, baseURL!, account("models-fail", testInfo));
  await openCharts(page);
  await box(page, "ECMWF").uncheck();
  await expect(notSaved(page)).toHaveText(/^Not saved to your account\./);
  await expect(lines(page, "ecmwf")).toHaveCount(0);
  const wide = () => document.documentElement.scrollWidth - document.documentElement.clientWidth;
  expect(await page.evaluate(wide), "the page scrolls sideways").toBe(0);
  const name = `chart-models-not-saved-${testInfo.project.name}`;
  await page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(testInfo.outputPath(`${name}.png`), join(SCREENSHOTS, `${name}.png`));
});

test("GivenNoConnection_WhenAModelIsSwitchedOff_ThenTheLineGoesAndThePageSaysItWasNotSaved", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await signIn(context, baseURL!, account("models-offline", testInfo));
  await openCharts(page);
  await context.setOffline(true);
  await box(page, "ECMWF").uncheck();
  await expect(notSaved(page)).toHaveText(/^Not saved to your account\./);
  await expect(lines(page, "ecmwf")).toHaveCount(0);
  await context.setOffline(false);
  await box(page, "GFS").uncheck();
  await expect(notSaved(page)).toHaveCount(0);
});
