// The forecast page for an account that uses metric, in a real browser (MEDI-898): what only the layout
// and Next.js's own navigation show. Metric's words are longer than inches' ("gusts 51 km/h"), so every
// view is checked at both widths, in both units. The stand-in API reads the units from the token.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

async function signIn(context: BrowserContext, baseURL: string, token: string) {
  await keepInside(context, baseURL);
  await context.addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL }]);
}

async function settle(page: Page) {
  await expect(page.getByText(/^Loading\b/)).toHaveCount(0);
  await page.evaluate(() => document.fonts.ready);
}

/** Writes the widest amounts of a big, cold storm in the phone's rows, which the stand-in's has not. */
const widest = (page: Page) =>
  page.evaluate(() => {
    for (const snow of document.querySelectorAll(".day-card-snow:not(.day-card-none)")) {
      snow.querySelector("[aria-hidden]")!.textContent = "48–122 cm";
    }
    for (const temps of document.querySelectorAll(".day-card-temps [aria-hidden]")) {
      temps.textContent = "-12° / -24°";
    }
    for (const cell of document.querySelectorAll(
      ".snow-table:not(.station-table) td [aria-hidden]",
    )) {
      cell.textContent = cell.closest(".water-cell") ? "112 mm" : "112 cm";
    }
  });

/** What doesn't fit: the page's sideways scroll, text wider than its box, and labels over each other. */
const misfits = (page: Page) =>
  page.evaluate(() => {
    const main = document.querySelector("main")!;
    const words = (e: Element) => e.textContent.trim().slice(0, 60);
    const shown = (e: Element) => e.checkVisibility({ visibilityProperty: true });
    const found: string[] = [];
    const extra = document.documentElement.scrollWidth - innerWidth;
    if (extra > 0) found.push(`the page scrolls ${extra} px sideways`);
    const walker = document.createTreeWalker(main, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const text = walker.currentNode;
      let box = text.parentElement!;
      const scroller = (e: Element): boolean =>
        e !== main &&
        (/auto|scroll/.test(getComputedStyle(e).overflowX) || scroller(e.parentElement!));
      // Not the charts, which are next, nor text only for screen readers.
      if (!text.textContent!.trim() || !shown(box)) continue;
      if (box.closest("svg, .visually-hidden, .chart-window, .day-band, .chance-cells")) continue;
      // Nor what a finger scrolls sideways, or the slider's name, which a phone doesn't draw.
      if (scroller(box) || box.closest(".row-slider .row-heading")) continue;
      while (getComputedStyle(box).display.startsWith("inline") && box !== main) {
        box = box.parentElement!;
      }
      const range = document.createRange();
      range.selectNodeContents(text);
      const edge = Math.min(innerWidth, box.getBoundingClientRect().right);
      const past = range.getBoundingClientRect().right - edge;
      if (past > 1) found.push(`${Math.round(past)} px past its box: ${words(box)}`);
    }
    for (const plot of main.querySelectorAll(".plot")) {
      const box = plot.getBoundingClientRect();
      const labels = [...plot.querySelectorAll("svg text")]
        .filter((label) => shown(label) && !label.matches(".end-label, .solid-label"))
        .map((label) => ({ text: words(label), at: label.getBoundingClientRect() }))
        // Only what is on the screen: a phone's charts run on past its edge.
        .filter(({ at }) => at.right > box.left && at.left < box.right);
      labels.forEach((a, i) => {
        if (a.at.left < box.left - 1 || a.at.right > box.right + 1) found.push(`off: ${a.text}`);
        for (const b of labels.slice(i + 1)) {
          const across = Math.min(a.at.right, b.at.right) - Math.max(a.at.left, b.at.left);
          const down = Math.min(a.at.bottom, b.at.bottom) - Math.max(a.at.top, b.at.top);
          // A line of text has 3 px of air above and below its letters.
          if (across > 1 && down > 6) found.push(`over each other: ${a.text}, ${b.text}`);
        }
      });
    }
    return found;
  });

const IMPERIAL = /\d″|°F|\d (ft|mph|mi|miles?|inches)\b/;
/** The page's words, without the name the account gave its other elevation. */
const mainText = async (page: Page) =>
  (await page.locator("main").innerText()).replaceAll("1,500 ft up", "");

for (const [units, colorScheme, token] of [
  ["metric", "light", "metric"],
  ["metric", "dark", "metric"],
  ["inches", "light", "browser-test"],
] as const) {
  for (const view of ["overview", "charts", "snowpack", "avalanche", "history"]) {
    test(`GivenTheView_${view}_In_${units}_${colorScheme}_WhenOpened_ThenEveryLabelFits`, async ({
      page,
      context,
      baseURL,
    }, testInfo) => {
      await signIn(context, baseURL!, `${token}-${view}-${testInfo.project.name}`);
      await page.emulateMedia({ colorScheme });
      await page.goto(`${AREA}&view=${view}`);
      await settle(page);
      await expect(page.locator(".head-facts:visible")).toContainText(
        units === "metric" ? "3,358 m" : "11,018 ft",
      );
      if (view === "charts") {
        await page.getByRole("button", { name: /^Snow depth/ }).click();
        const chance = units === "metric" ? "15 cm or more" : "6″ or more";
        await expect(page.locator(".chance-label", { hasText: chance }).first()).toBeVisible();
        await expect(page.locator(".freezing-label", { hasText: "Freezing," }).first()).toHaveText(
          units === "metric" ? "Freezing, 0°C" : "Freezing, 32°F",
        );
      }
      const looks = `${units}${colorScheme === "dark" ? "-dark" : ""}`;
      const name = `forecast-${view}-${looks}-${testInfo.project.name}.png`;
      const saved = testInfo.outputPath(name);
      await page.screenshot({ path: saved, fullPage: true });
      mkdirSync(SCREENSHOTS, { recursive: true });
      copyFileSync(saved, join(SCREENSHOTS, name));
      expect(await misfits(page)).toEqual([]);
      if (units === "metric") {
        await widest(page);
        expect(await misfits(page)).toEqual([]);
      }
    });
  }
}

test("GivenMetric_WhenTheViewTheElevationOrTheStationChanges_ThenThePageStaysInMetric", async ({
  page,
  context,
  baseURL,
}) => {
  await signIn(context, baseURL!, `metric-switches-${test.info().project.name}`);
  await page.goto(AREA);
  await settle(page);
  const facts = page.locator(".head-facts:visible");
  await expect(facts).toContainText("3,358 m");
  const sections = page.getByRole("navigation", { name: "Area sections" });
  await sections.getByRole("link", { name: /^Charts/ }).click();
  await expect(page.locator(".freezing-label:visible").first()).toHaveText("Freezing, 0°C");
  await page
    .getByRole("group", { name: "Charts at" })
    .getByRole("button", { name: "3,815 metres" })
    .click();
  // The address keeps whole feet.
  await expect(page).toHaveURL(/elevation=12518/);
  await expect(facts).toContainText("3,815 m");
  await page.getByText("How to read this").first().click();
  await page.getByRole("button", { name: "Make default for 3,815 metres" }).click();
  await expect(page.getByText("3,815 m is now the default.")).toBeVisible();
  expect(await mainText(page)).not.toMatch(IMPERIAL);
  // One more answer for a press on the page, worded on the server.
  await sections.getByRole("link", { name: /^Avalanche/ }).click();
  await page.getByRole("button", { name: "30 days", exact: true }).click();
  const reports = page.locator("#recent-avalanches:visible");
  await expect(reports).toContainText("within 50 km in the last 30 days");
  expect(await reports.innerText()).not.toMatch(IMPERIAL);
  await page.reload();
  await settle(page);
  await expect(facts).toContainText("3,815 m");
});
