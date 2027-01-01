// The likely range's words in Charts in a real browser (MEDI-654): "Try again" through Next.js's own
// server action, "How to read this", and the fit at 360 px and on a desktop, light and dark.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const CHARTS = "/forecast?latitude=37.8989&longitude=-107.7128&view=charts";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
const FAILED = "Couldn't load the likely range.";

const charts = (page: Page) => page.getByRole("region", { name: "Hour by hour" });
const explainer = (page: Page) =>
  charts(page).locator("details").filter({ hasText: "Medi collects 82 of those runs." });
const retry = (page: Page) => charts(page).getByRole("button", { name: "Try again" });

/** The parts this ticket wrote that are wider than their own box, whose text would be clipped. */
const clipped = (page: Page) =>
  charts(page).evaluate((section) =>
    [
      ...section.querySelectorAll<HTMLElement>(
        ".layer-controls, .layer-controls *, .how-to-read, .how-to-read *, .band-reading",
      ),
    ]
      .filter((part) => part.checkVisibility() && part.clientWidth > 0)
      .filter((part) => part.scrollWidth > part.clientWidth + 1)
      .map((part) => `${part.className || part.tagName}: ${part.textContent}`),
  );

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenTheRangeFailsIn_${colorScheme}_WhenTriedAgain_ThenOnlyItReloadsAndEveryWordFits`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    await keepInside(context, baseURL!);
    // A session of its own, because the stand-in counts its calls.
    const session = `no-range-${testInfo.testId}-${testInfo.repeatEachIndex}-${testInfo.retry}`;
    await context.addCookies([{ name: SESSION_COOKIE, value: session, url: baseURL! }]);
    await page.emulateMedia({ colorScheme });
    const presses: string[] = [];
    page.on("request", (request) => {
      if (request.method() === "POST") presses.push(request.url());
    });
    const fits = async (name: string) => {
      const wide = await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth,
      );
      expect.soft(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
      expect.soft(await clipped(page), `${name} clips`).toEqual([]);
      const file = `${name}${colorScheme === "dark" ? "-dark" : ""}-${testInfo.project.name}.png`;
      const saved = testInfo.outputPath(file);
      await charts(page).screenshot({ path: saved });
      mkdirSync(SCREENSHOTS, { recursive: true });
      copyFileSync(saved, join(SCREENSHOTS, file));
    };

    await page.goto(CHARTS);
    await expect(charts(page)).toContainText(FAILED);
    await fits("likely-range-failed");

    const stake = charts(page).getByRole("slider");
    await stake.fill("20");
    const hour = await stake.getAttribute("aria-valuetext");
    // The second answer fails too, late enough to press again while it is on its way.
    await retry(page).click();
    await expect(charts(page)).toContainText("Loading the likely range.");
    // Forced, because Playwright waits for a button that is off to come back on.
    await retry(page).click({ force: true });
    await expect(charts(page)).toContainText(FAILED);
    await expect(retry(page)).toBeFocused();
    expect(presses).toHaveLength(1);

    await page.keyboard.press("Enter");
    await expect(explainer(page)).toBeVisible();
    await expect(retry(page)).toHaveCount(0);
    await expect(page.getByRole("checkbox", { name: "Show the likely range" })).toBeFocused();
    await expect(page.getByLabel("Likely range based on")).toContainText("All model families");
    await expect(charts(page)).toContainText("Most likely");
    await expect(charts(page)).toContainText("Chance of snow by day");
    expect(presses).toHaveLength(2);
    expect(await stake.getAttribute("aria-valuetext")).toBe(hour);
    await expect(explainer(page)).toHaveAttribute("open");
    await fits("likely-range");

    // Back on the same device: closed, and it opens with a press.
    await page.reload();
    await expect(explainer(page)).toHaveCount(1);
    await expect(explainer(page)).not.toHaveAttribute("open");
    await explainer(page).locator("summary").click();
    await expect(explainer(page)).toContainText("where 8 in 10 land.");
    await expect(explainer(page)).toHaveAttribute("open");
  });
}
