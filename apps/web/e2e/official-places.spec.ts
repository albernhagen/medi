// The first-area screen in a real browser (MEDI-845): the official places' list, filter and map, the
// Save sheet from a row and from a pin, and the way to any other place, at 360 and 1280 px in light
// and dark.
import { copyFileSync, mkdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";
import { scrollToMap } from "./scroll-to-map";

const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
// The file the stand-in API answers the official places from. Each place starts with "- id:".
const PLACES_FILE = join(import.meta.dirname, "../../api/internal/officialplaces/places.yaml");
const LISTED = (readFileSync(PLACES_FILE, "utf8").match(/^- id:/gm) ?? []).length;

const filter = (page: Page) => page.getByRole("textbox", { name: "Filter by name" });
const row = (page: Page, name: RegExp) =>
  page.locator(".official-list").getByRole("button", { name });
const sheet = (page: Page) => page.getByRole("dialog", { name: "Save this area" });
// While a map streams in, the page can hold a second, hidden copy of it.
const visibleMap = (page: Page) => page.locator(".map-frame:visible");
const openStates = (page: Page) => page.locator(".official-groups details[open]");

/** The page must not scroll sideways, and what can be pressed or typed in is at least 44 px tall. */
async function expectFits(page: Page, when: string) {
  const { wide, short } = await page.evaluate(() => ({
    wide: document.documentElement.scrollWidth - window.innerWidth,
    short: [
      ...document.querySelectorAll<HTMLElement>(
        "main :is(button, input:not([type=checkbox]), label:has(input), summary, .button-quiet)",
      ),
    ]
      .filter((control) => control.checkVisibility() && !control.closest(".base-map"))
      .filter((control) => control.offsetHeight < 44)
      .map((control) => `${control.innerText}: ${control.offsetHeight} px`),
  }));
  expect.soft(wide, `${when} scrolls sideways`).toBeLessThanOrEqual(0);
  expect.soft(short, `${when} has controls under 44 px`).toEqual([]);
}

async function save(page: Page, name: string, testInfo: TestInfo, fullPage = true) {
  const file = `${name}-${testInfo.project.name}.png`;
  const saved = testInfo.outputPath(file);
  await page.screenshot({ path: saved, fullPage });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, file));
}

const signIn = (page: Page, token: string, baseURL: string) =>
  page.context().addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL }]);

test.beforeEach(async ({ page, context, baseURL }) => {
  await keepInside(context, baseURL!);
  await signIn(page, "no-areas", baseURL!);
});

for (const colorScheme of ["light", "dark"] as const) {
  const suffix = colorScheme === "dark" ? "-dark" : "";
  test(`GivenNoAreasIn_${colorScheme}_ThenTheListFilterMapAndSheetWorkAndFit`, async ({
    page,
  }, testInfo) => {
    const phone = testInfo.project.name === "phone";
    const errors: string[] = [];
    page.on("console", (message) => message.type() === "error" && errors.push(message.text()));
    await page.emulateMedia({ colorScheme });
    await page.goto("/areas");

    // A phone starts with the nine states and provinces closed, a wider screen with them open.
    await expect(page.locator(".official-groups details")).toHaveCount(9);
    await expect(openStates(page)).toHaveCount(phone ? 0 : 9);
    const frame = visibleMap(page);
    await expect(frame).toHaveCount(1);
    expect(await scrollToMap(frame)).toBe(true);
    await expect(frame).toHaveAttribute("data-base", "ready");
    await page.evaluate(() => window.scrollTo(0, 0));
    await expectFits(page, "the first-area screen");
    await save(page, `first-area${suffix}`, testInfo);

    // By another name of Molas Pass. None of this asks the web server for anything.
    const asked: string[] = [];
    page.on("request", (request) => asked.push(request.url()));
    await filter(page).pressSequentially("molas divide");
    await expect(page.getByText("1 place matches.")).toBeVisible();
    await expect(row(page, /^Molas Pass Pass, 10,910 ft$/)).toBeVisible();
    await expect(openStates(page)).toHaveCount(1);
    expect(asked).toEqual([]);
    await expectFits(page, "the filtered list");
    await save(page, `first-area-filter${suffix}`, testInfo);

    await row(page, /^Molas Pass/).click();
    await expect(sheet(page).getByLabel("Name")).toHaveValue("Molas Pass");
    await expect(sheet(page)).toContainText("10,910 ft, the place's own elevation");
    await expect(sheet(page)).toContainText("Official Medi place");
    await expect(sheet(page).getByRole("radio")).toHaveCount(0);
    expect(asked).toEqual([]);
    await expectFits(page, "the sheet");
    await save(page, `first-area-sheet${suffix}`, testInfo, false);
    await sheet(page).getByRole("button", { name: "Cancel" }).click();
    await expect(sheet(page)).toHaveCount(0);
    await expect(row(page, /^Molas Pass/)).toBeFocused();

    await filter(page).fill("zzz");
    await expect(page.getByText('No place on the list matches "zzz".')).toBeVisible();
    await filter(page).fill("");
    await expect(openStates(page)).toHaveCount(phone ? 0 : 9);
    expect(errors).toEqual([]);
  });
}

test("GivenTheMap_WhenAPinIsPressed_ThenItsSheetOpens_AndAnEmptySpotDoesNothing", async ({
  page,
}) => {
  await page.goto("/areas");
  const frame = visibleMap(page);
  await expect(frame).toHaveCount(1);
  expect(await scrollToMap(frame)).toBe(true);
  await expect(frame).toHaveAttribute("data-base", "ready");
  const box = (await frame.boundingBox())!;
  await page.mouse.click(box.x + 20, box.y + box.height / 2);
  await page.waitForTimeout(500);
  await expect(page.getByRole("region", { name: "Selected place" })).toHaveCount(0);
  await expect(sheet(page)).toHaveCount(0);
  // The base map draws its pins, so there is no element to press: the cursor says where one is.
  const canvas = frame.locator("canvas");
  await expect
    .poll(async () => {
      for (let y = 0.35; y < 0.9; y += 0.02) {
        await page.mouse.move(box.x + box.width * 0.62, box.y + box.height * y);
        if ((await canvas.evaluate((c) => c.style.cursor)) === "pointer") return true;
      }
      return false;
    })
    .toBe(true);
  await page.mouse.down();
  await page.mouse.up();
  await expect(sheet(page)).toBeVisible();
  await expect(sheet(page)).toContainText("the place's own elevation");
});

test("GivenSomewhereElse_WhenPressed_ThenTheSearchAndTheMapPinAreThere_AndTheListIsOnePressBack", async ({
  page,
}, testInfo) => {
  await page.goto("/areas");
  await page.getByRole("link", { name: /^Somewhere else\?/ }).click();
  await expect(page.getByRole("combobox", { name: "Find a place" })).toBeVisible();
  await expect(page.getByText("Or press any spot on the map below to save it.")).toBeVisible();
  const frame = visibleMap(page);
  await expect(frame).toHaveCount(1);
  expect(await scrollToMap(frame)).toBe(true);
  await expect(frame).toHaveAttribute("data-base", "ready");
  await expectFits(page, "the search for another place");
  await frame.click({ position: { x: 60, y: 60 } });
  await expect(page.getByRole("region", { name: "Selected place" })).toBeVisible();
  await save(page, "first-area-custom", testInfo);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(sheet(page)).toContainText("Your own custom place.");
  await expect(sheet(page)).toContainText("Medi's owner may see the name and a rough location.");
  await sheet(page).getByRole("button", { name: "Cancel" }).click();
  await page.getByRole("link", { name: "Back to Medi's list of places" }).click();
  await expect(filter(page)).toBeVisible();
});

test("GivenTheListDoesntLoad_WhenAreasOpens_ThenTheSearchBoxAndOneSentence", async ({
  page,
  baseURL,
}, testInfo) => {
  await signIn(page, "no-areas-no-list", baseURL!);
  await page.goto("/areas");
  await expect(page.getByText("Medi's list of places didn't load")).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Find a place" })).toBeVisible();
  await expect(filter(page)).toHaveCount(0);
  await expectFits(page, "the page without the list");
  await save(page, "first-area-no-list", testInfo);
});

test("GivenNoWebGl_WhenAreasOpens_ThenTheListWorksAndTabPassesThePinsBy", async ({ page }) => {
  await page.addInitScript(() => {
    HTMLCanvasElement.prototype.getContext = () => null;
  });
  await page.goto("/areas");
  const frame = visibleMap(page);
  await expect(frame).toHaveCount(1);
  expect(await scrollToMap(frame)).toBe(true);
  await expect(frame).toHaveAttribute("data-base", "failed");
  await expect(frame.locator("svg [role=button]")).toHaveCount(LISTED);
  await expect(frame.locator('svg [role=button][tabindex="0"]')).toHaveCount(0);
  await filter(page).fill("alta");
  await row(page, /^Alta /)
    .first()
    .click();
  await expect(sheet(page)).toBeVisible();
});
