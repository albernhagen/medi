// The daily email's areas table (MEDI-767), drawn from the emails the Go tests save
// (apps/api/internal/digest/testdata, kept current by TestTheBrowserTestsEmailsAreWhatTheTemplateWrites). Each is
// drawn as it is and without its style sheet, as Gmail shows it for some accounts. It needs no page of the
// web app, and sets its own widths, so it runs in the phone project only.
import { readFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";

const email = (units: string) =>
  readFileSync(
    new URL(`../../api/internal/digest/testdata/email-${units}.html`, import.meta.url),
    "utf8",
  );
const withoutStyles = (html: string) => {
  const bare = html.replace(/<style>[\s\S]*?<\/style>/, "");
  expect(bare).not.toBe(html);
  return bare;
};
/** The email in one font, so a runner whose own fonts are narrow still tries wide ones. */
const inFont = (html: string, font: string) => {
  const other = html.replace(/font-family:[^;]*;/, `font-family:${font};`);
  expect(other).not.toBe(html);
  return other;
};
// The email's own fonts, Arial (or Liberation Sans, as wide) and DejaVu Sans, wider than any mail app's.
const fonts = [undefined, "Arial,'Liberation Sans'", "'DejaVu Sans'"];

test.skip(({ viewport }) => viewport?.width !== 360, "the tests set their own width");

async function open(page: Page, html: string, width: number) {
  await page.setViewportSize({ width, height: 800 });
  await page.setContent(html);
}

/** Nothing scrolls or reaches past the screen's right edge, and no text is under design.md's 14 px. */
async function expectFits(page: Page) {
  const { tooWide, tooSmall } = await page.evaluate(() => {
    const shown = [...document.querySelectorAll("body *")].filter((e) => e.getClientRects().length);
    const name = (e: Element) => `${e.tagName} ${e.textContent?.trim().slice(0, 40)}`;
    return {
      tooWide: [document.documentElement, ...shown]
        .filter((e) =>
          e === document.documentElement
            ? e.scrollWidth > innerWidth
            : e.getBoundingClientRect().right > innerWidth,
        )
        .map(name),
      tooSmall: shown.filter((e) => parseFloat(getComputedStyle(e).fontSize) < 14).map(name),
    };
  });
  expect(tooWide).toEqual([]);
  expect(tooSmall).toEqual([]);
}

/** The visible lines of an area's row, as a reader sees them, and where its cells are. */
async function rowOf(page: Page, name: string) {
  const row = page
    .locator("table tr")
    .filter({ has: page.getByRole("link", { name, exact: true }) });
  const cells = await row
    .locator("td")
    .evaluateAll((all) => all.map((cell) => ({ ...cell.getBoundingClientRect().toJSON() })));
  const text = (await row.innerText()).replaceAll(" ", " ");
  return { text, cells: cells as DOMRect[] };
}

for (const units of ["inches", "metric"]) {
  const snow = {
    inches: "24 h 0.3″ · 3 d 6″ · 7 d 20″ · 14 d 30″",
    metric: "24 h 0.9 cm · 3 d 14 cm · 7 d 51 cm · 14 d 76 cm",
  }[units]!;
  const wind = { inches: "14 mph, gusts 32 W at 2 PM", metric: "23 km/h, gusts 51 W at 2 PM" }[
    units
  ]!;

  for (const styles of ["kept", "dropped"]) {
    const html = () => (styles === "kept" ? email(units) : withoutStyles(email(units)));

    test(`GivenTheEmailIn_${units}_WithItsStyles_${styles}_WhenOnAPhone_ThenEachAreaIsABlockThatFits`, async ({
      page,
    }, testInfo) => {
      for (const width of [320, 360, 479]) {
        await open(page, html(), width);
        await expectFits(page);
        await expect(page.getByText("Area and danger")).toBeHidden();
        const { text, cells } = await rowOf(page, "Wolf Creek Pass");
        // The name and danger, the snow under them, then the wind and the notes.
        const words = text.replace(/\s+/g, " ").trim();
        expect(words).toBe(
          `Wolf Creek Pass · Today 4 High · Tomorrow – · Warning ${snow} Wind ${wind} Rain possible Thu afternoon`,
        );
        expect(cells).toHaveLength(6);
        expect(cells[1]!.top).toBeGreaterThanOrEqual(cells[0]!.bottom - 1);
        expect(cells[5]!.top).toBeGreaterThanOrEqual(cells[4]!.bottom - 1);
      }
      await page.setViewportSize({ width: 360, height: 800 });
      await page.screenshot({
        path: testInfo.outputPath(`daily-email-${units}-${styles}.png`),
        fullPage: true,
      });
    });
  }

  test(`GivenTheEmailIn_${units}_WhenTheScreenIsWide_ThenTheTableHasColumns`, async ({
    page,
  }, testInfo) => {
    for (const font of fonts) {
      await open(page, font ? inFont(email(units), font) : email(units), 480);
      await expectFits(page);
    }
    for (const width of [480, 600, 1280]) {
      await open(page, email(units), width);
      await expectFits(page);
      await expect(page.getByRole("columnheader")).toHaveText([
        "Area and danger",
        "24 h",
        "3 days",
        "7 days",
        "14 days",
        "Wind today, notes",
      ]);
      const headings = await page
        .getByRole("columnheader")
        .evaluateAll((all) => all.map((cell) => cell.getBoundingClientRect().left));
      const { text, cells } = await rowOf(page, "Wolf Creek Pass");
      expect(cells.map((cell) => cell.left)).toEqual(headings);
      expect(new Set(cells.map((cell) => cell.top)).size).toBe(1);
      // The headings name the periods, so the cells don't, and the likely range shows.
      expect(text).not.toContain("24 h");
      expect(text).toContain(units === "inches" ? "10–30″" : "25–76 cm");
      await page.screenshot({
        path: testInfo.outputPath(`daily-email-${units}-${width}.png`),
        fullPage: true,
      });
    }
  });
}
