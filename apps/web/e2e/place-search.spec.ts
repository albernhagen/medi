// The header search box and the /search page in a real browser (MEDI-844): official places first, each
// kind under its heading, at 360 and 1280 px in light and dark.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { addHiddenCopy } from "./hidden-copy";
import { keepInside } from "./outside-hosts";

const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");
const MAP_DOWN = "Search of the wider map isn't working right now. Try again in a few minutes.";

const box = (page: Page) => page.getByRole("combobox", { name: "Search places" });
// Visible: React keeps a hidden copy of a part that streams in until it is in its place.
const results = (page: Page) => page.locator(".search-results:visible");
const group = (page: Page, name: string) => page.getByRole("group", { name, exact: true });

async function save(page: Page, name: string, testInfo: TestInfo) {
  const file = `${name}-${testInfo.project.name}.png`;
  const saved = testInfo.outputPath(file);
  await page.screenshot({ path: saved });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, file));
}

async function expectNoSidewaysScroll(page: Page) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(wide).toBeLessThanOrEqual(0);
}

const signIn = (page: Page, token: string, baseURL: string) =>
  page.context().addCookies([{ name: SESSION_COOKIE, value: token, url: baseURL }]);

test.beforeEach(async ({ page, context, baseURL }) => {
  await keepInside(context, baseURL!);
  await signIn(page, "place-search", baseURL!);
});

for (const colorScheme of ["light", "dark"] as const) {
  const suffix = colorScheme === "dark" ? "-dark" : "";
  test(`GivenBothKindsIn_${colorScheme}_ThenTwoLabelledGroupsAndTheKeysCrossThem`, async ({
    page,
  }, testInfo) => {
    await page.emulateMedia({ colorScheme });
    await page.goto("/search?q=pass");
    await expect(page.getByRole("heading", { level: 2 })).toHaveText([
      "Medi places",
      "Other map results",
    ]);
    await expectNoSidewaysScroll(page);
    await save(page, `place-search-page${suffix}`, testInfo);

    await box(page).pressSequentially("pass");
    await expect(group(page, "Medi places").getByRole("option")).toHaveCount(5);
    await expect(group(page, "Other map results").getByRole("option")).toHaveCount(3);
    for (const heading of ["Medi places", "Other map results"]) {
      await expect(page.locator(".place-search-group", { hasText: heading })).toBeVisible();
    }
    await expectNoSidewaysScroll(page);
    await save(page, `place-search${suffix}`, testInfo);

    // Six presses down: past the five official places to the map's first, which must be in sight.
    for (let press = 0; press < 6; press++) await box(page).press("ArrowDown");
    const highlighted = page.getByRole("option", { selected: true });
    await expect(highlighted).toHaveText(/^pass Trailhead/);
    await expect(box(page)).toHaveAttribute(
      "aria-activedescendant",
      (await highlighted.getAttribute("id"))!,
    );
    await expect(highlighted).toBeInViewport({ ratio: 1 });
    await box(page).press("ArrowDown");
    await box(page).press("ArrowDown");
    await expect(page.getByRole("option", { selected: true })).toBeInViewport({ ratio: 1 });
    await save(page, `place-search-last${suffix}`, testInfo);
    // Round to the first, whose heading comes back with it.
    await box(page).press("ArrowDown");
    await expect(page.locator(".place-search-group").first()).toBeInViewport({ ratio: 1 });
    await box(page).press("Enter");
    await expect(page).toHaveURL(
      /\/forecast\?latitude=37\.898&longitude=-107\.713&name=Red\+Mountain\+Pass/,
    );
  });

  test(`GivenTheMapSearchIsDownIn_${colorScheme}_ThenTheOfficialPlacesAndOneSentence`, async ({
    page,
    baseURL,
  }, testInfo) => {
    await signIn(page, "no-map-search", baseURL!);
    await page.emulateMedia({ colorScheme });
    await page.goto("/search?q=molas");
    await expect(results(page)).toContainText(MAP_DOWN);
    await save(page, `place-search-page-map-down${suffix}`, testInfo);
    await box(page).pressSequentially("molas");
    await expect(page.getByRole("option")).toHaveText([/^Molas Pass/]);
    await expect(page.locator(".place-search-popup")).toContainText(MAP_DOWN);
    await expectNoSidewaysScroll(page);
    await save(page, `place-search-map-down${suffix}`, testInfo);
  });
}

test("GivenAHiddenCopyOfTheResults_ThenTheTestsReadTheOneOnScreen", async ({ page, baseURL }) => {
  await signIn(page, "no-map-search", baseURL!);
  await page.goto("/search?q=molas");
  await expect(results(page)).toContainText(MAP_DOWN);
  await addHiddenCopy(results(page));
  await expect(results(page)).toContainText(MAP_DOWN);
});
