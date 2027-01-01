// History in a real browser (MEDI-701): the range switch through Next.js's own server action, the range in the
// address, and the strips' fit at 360 px and on a desktop, light and dark.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const US = "/forecast?latitude=37.8989&longitude=-107.7128";
const CANADA = "/forecast?latitude=51.3012&longitude=-117.5203&view=history";
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

// By role, which leaves out the hidden copy React keeps of a part that streams in.
const section = (page: Page) => page.getByRole("region", { name: "History" });
const range = (page: Page, name: string) => section(page).getByRole("button", { name });
/** One danger row's cells. */
const cells = (page: Page) =>
  section(page).getByRole("group", { name: "Danger, Alpine" }).getByRole("img");

test.beforeEach(async ({ context, baseURL }) => {
  await keepInside(context, baseURL!);
  await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
});

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenHistoryIn_${colorScheme}_WhenTheRangeChanges_ThenTheStripsFitAndTheAddressKeepsIt`, async ({
    page,
  }, testInfo) => {
    await page.emulateMedia({ colorScheme });
    await page.goto(US);
    await page
      .getByRole("navigation", { name: "Area sections" })
      .getByRole("link", { name: "History" })
      .click();
    const phone = testInfo.project.name === "phone";

    const fits = async (name: string) => {
      const wide = await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth,
      );
      expect(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
      // No day's label runs into the next one or out of the panel.
      const overlaps = await section(page).evaluate((found) => {
        const labels = [...found.querySelectorAll(".history-axis .history-days > * > *")]
          .map((label) => {
            const words = document.createRange();
            words.selectNodeContents(label);
            return { text: label.textContent, ...words.getBoundingClientRect().toJSON() };
          })
          .filter(({ width }) => width > 0);
        const panel = found.querySelector(".history-field")!.getBoundingClientRect();
        return labels.flatMap((a, i) => [
          ...(a.left < panel.left || a.right > panel.right ? [`${a.text} leaves the panel`] : []),
          ...labels
            .slice(i + 1)
            .filter(
              (b) => b.left < a.right && a.left < b.right && b.top < a.bottom && a.top < b.bottom,
            )
            .map((b) => `${a.text} over ${b.text}`),
        ]);
      });
      expect(overlaps).toEqual([]);
      const file = `${name}${colorScheme === "dark" ? "-dark" : ""}-${testInfo.project.name}.png`;
      const saved = testInfo.outputPath(file);
      await section(page).screenshot({ path: saved });
      mkdirSync(SCREENSHOTS, { recursive: true });
      copyFileSync(saved, join(SCREENSHOTS, file));
    };

    await expect(cells(page)).toHaveCount(7);
    await expect(range(page, "7 days")).toHaveAttribute("aria-pressed", "true");
    await expect(cells(page).last().getByText("3")).toBeVisible();
    for (const name of ["7 days", "30 days", "Season"]) {
      expect((await range(page, name).boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }
    await fits("history-7");

    await range(page, "30 days").click();
    await expect(cells(page)).toHaveCount(30);
    await expect(page).toHaveURL(/[?&]history=30(&|$)/);
    // The numbers show from 26 px a day.
    await expect(cells(page).last().getByText("3")).toBeVisible({ visible: !phone });
    await fits("history-30");

    await range(page, "Season").click();
    await expect(page).toHaveURL(/[?&]history=season(&|$)/);
    await expect.poll(() => cells(page).count()).toBeGreaterThan(0);
    await expect(section(page).getByRole("row").nth(1)).toContainText("Oct 1");
    await fits("history-season");

    await page.reload();
    await expect(range(page, "Season")).toHaveAttribute("aria-pressed", "true");
    await expect(section(page).getByRole("row").nth(1)).toContainText("Oct 1");

    // Away to another view and back.
    await page.getByRole("link", { name: "Snowpack", exact: true }).click();
    await expect(page.getByRole("region", { name: "Snowpack this season" })).toBeVisible();
    await page.goBack();
    await expect(range(page, "Season")).toHaveAttribute("aria-pressed", "true");
  });
}

test("GivenARangePressed_WhenAnotherViewOpensAndBackIsPressed_ThenTheRangeStays", async ({
  page,
}) => {
  await page.goto(`${US}&view=history`);
  await expect(cells(page)).toHaveCount(7);
  await range(page, "30 days").click();
  await expect(cells(page)).toHaveCount(30);
  await page.getByRole("link", { name: "Snowpack", exact: true }).click();
  await expect(page.getByRole("region", { name: "Snowpack this season" })).toBeVisible();
  await page.goBack();
  await expect(range(page, "30 days")).toHaveAttribute("aria-pressed", "true");
  await expect(cells(page)).toHaveCount(30);
});

test("GivenACanadianAreasSeason_ThenItsUnratedStartIsOutlinedAndNamed", async ({
  page,
}, testInfo) => {
  await page.goto(`${CANADA}&history=season`);
  await expect(section(page).getByRole("link", { name: "Parks Canada" })).toBeVisible();
  await expect(cells(page).filter({ hasText: "3" })).not.toHaveCount(0);
  await expect(section(page)).toContainText("No forecast saved, or no rating");
  const early = section(page).getByRole("img", { name: /Alpine: early season, no rating$/ });
  await expect(early.first()).toHaveClass(/history-empty/);
  await section(page).screenshot({ path: testInfo.outputPath("history-canada-season.png") });
});
