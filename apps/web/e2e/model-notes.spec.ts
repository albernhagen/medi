// A saved area's notes on the models in a real browser (MEDI-429): the saves through Next.js's own server
// actions, the Back button, and the section's fit at 360 px and on a desktop, light and dark. The stand-in
// API keeps notes by session, so every test has one of its own.
import { copyFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

const AREA = "/forecast?latitude=37.8989&longitude=-107.7128&area=red-mountain-pass";
const HISTORY = `${AREA}&view=history`;
const SCREENSHOTS = join(import.meta.dirname, "..", "e2e-screenshots");

const section = (page: Page) => page.getByRole("region", { name: "Your notes on the models" });
const notes = (page: Page) => section(page).getByRole("listitem");
const status = (page: Page) => section(page).getByRole("status");

async function signIn(context: BrowserContext, baseURL: string, name: string) {
  const { project, repeatEachIndex, retry } = test.info();
  const value = `${name}-${project.name}-${repeatEachIndex}-${retry}`;
  await keepInside(context, baseURL);
  await context.addCookies([{ name: SESSION_COOKIE, value, url: baseURL }]);
}

/** Nothing scrolls sideways, every control is 44 px tall, and a screenshot of the section. */
async function fits(page: Page, name: string) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
  const controls = section(page).locator("button, input, select, textarea").locator("visible=true");
  for (const control of await controls.all()) {
    expect((await control.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  }
  const file = `${name}-${test.info().project.name}.png`;
  const saved = test.info().outputPath(file);
  await section(page).screenshot({ path: saved });
  mkdirSync(SCREENSHOTS, { recursive: true });
  copyFileSync(saved, join(SCREENSHOTS, file));
}

for (const colorScheme of ["light", "dark"] as const) {
  const dark = colorScheme === "dark" ? "-dark" : "";
  test(`GivenNotesIn_${colorScheme}_WhenOneIsAddedAndOneDeleted_ThenTheListFollowsAndBackKeepsIt`, async ({
    page,
    context,
    baseURL,
  }) => {
    await signIn(context, baseURL!, `notes-${colorScheme}`);
    await page.emulateMedia({ colorScheme });
    await page.goto(HISTORY);
    await expect(notes(page)).toHaveCount(2);
    await expect(notes(page).first()).toContainText("Tue, Feb 10, 2026");
    await fits(page, `model-notes${dark}`);

    await section(page).getByRole("button", { name: "Add a note" }).click();
    await expect(section(page).getByLabel("Date")).toBeFocused();
    const today = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Denver" }).format();
    await expect(section(page).getByLabel("Date")).toHaveValue(today);
    await section(page).getByLabel("Date").fill("2026-02-01");
    await section(page).getByRole("button", { name: "Save note" }).click();
    await expect(section(page).getByRole("alert")).toHaveText(
      "Choose the model the note is about.",
    );
    await section(page).getByLabel("Model").selectOption("NBM");
    await section(page).getByLabel("Note", { exact: true }).fill("<b>Spot on</b>");
    await fits(page, `model-notes-form${dark}`);
    await section(page).getByRole("button", { name: "Save note" }).click();
    await expect(status(page)).toHaveText("Saved the note.");
    await expect(notes(page)).toHaveCount(3);
    await expect(notes(page).nth(1)).toContainText("NBM<b>Spot on</b>");

    await notes(page).first().getByRole("button", { name: "Delete" }).click();
    await expect(notes(page).first()).toContainText("Delete this note? This can't be undone.");
    await notes(page)
      .first()
      .getByRole("button", { name: /^Delete the ECMWF note/ })
      .click();
    await expect(status(page)).toHaveText("Deleted the note.");
    await expect(notes(page)).toHaveCount(2);

    // Next.js shows the page as it first came, without asking the server.
    const tabs = page.getByRole("navigation", { name: "Area sections" });
    await tabs.getByRole("link", { name: "Snowpack" }).click();
    await expect(page.locator("#season-snowpack")).toBeVisible();
    await page.goBack();
    await expect(notes(page)).toHaveCount(2);
    await expect(notes(page).first()).toContainText("<b>Spot on</b>");
    await page.reload();
    await expect(notes(page)).toHaveCount(2);
    await expect(section(page)).not.toContainText("Saw 9, got 14.");
  });
}

test("GivenNoNotes_ThenOneSentenceAndTheFormIsOpen", async ({ page, context, baseURL }) => {
  await signIn(context, baseURL!, "no-notes");
  await page.goto(HISTORY);
  await expect(section(page)).toContainText("You have no notes for this area yet.");
  await expect(section(page).getByRole("button", { name: "Save note" })).toBeVisible();
  await expect(section(page).getByRole("button", { name: "Cancel" })).toHaveCount(0);
  await fits(page, "model-notes-none");
});

test("GivenTheSaveFails_ThenTheWordsStayWithTheReason", async ({ page, context, baseURL }) => {
  await signIn(context, baseURL!, "notes-fail");
  await page.goto(HISTORY);
  await section(page).getByRole("button", { name: "Add a note" }).click();
  await section(page).getByLabel("Model").selectOption("GFS");
  await section(page).getByLabel("Note", { exact: true }).fill("Too warm again");
  await section(page).getByRole("button", { name: "Save note" }).click();
  await expect(section(page).getByRole("alert")).toHaveText(
    "The note didn't save. Try again in a few minutes.",
  );
  await expect(section(page).getByLabel("Note", { exact: true })).toHaveValue("Too warm again");
});
