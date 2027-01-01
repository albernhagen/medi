// The install note on a phone's Areas page in a real browser with touch (MEDI-752,
// docs/features/install-as-app.md): below the saved areas, and gone after Dismiss without the page
// jumping to the top. screens.spec.ts has no touch screen, so the note never shows there.
import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

test.use({ viewport: { width: 360, height: 640 }, hasTouch: true });

for (const colorScheme of ["light", "dark"] as const) {
  test(`GivenAPhoneIn_${colorScheme}_WhenTheInstallNoteIsDismissed_ThenThePageStaysWhereItWas`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    // The size and touch set above are the same in both projects, so it runs in one.
    test.skip(testInfo.project.name !== "phone", "phone only");
    await keepInside(context, baseURL!);
    await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
    await page.emulateMedia({ colorScheme });
    await page.goto("/areas");
    await expect(page.getByText(/^Loading\b/)).toHaveCount(0);

    const note = page.getByRole("region", { name: "Put Medi on your home screen" });
    await expect(note).toBeVisible();
    // Below the table, and the last thing in the page's content.
    const table = (await page.locator(".areas-table-wrap:visible").boundingBox())!;
    expect((await note.boundingBox())!.y).toBeGreaterThan(table.y + table.height);
    expect(await page.locator("main > :last-child").getAttribute("class")).toBe("install-note");
    const width = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(width, "the page scrolls sideways").toBeLessThanOrEqual(360);

    const folder = join(import.meta.dirname, "..", "e2e-screenshots");
    mkdirSync(folder, { recursive: true });
    const theme = colorScheme === "dark" ? "-dark" : "";
    await page.screenshot({ path: join(folder, `install-note${theme}-phone.png`), fullPage: true });

    const dismiss = note.getByRole("button", { name: "Dismiss" });
    await dismiss.scrollIntoViewIfNeeded();
    await dismiss.click();
    await expect(note).toHaveCount(0);
    await expect(page.getByRole("heading", { level: 1 })).toBeFocused();
    expect(await page.evaluate(() => window.scrollY), "scrolled to the top").toBeGreaterThan(0);

    await page.reload();
    await expect(
      page.getByRole("contentinfo").getByText("Install Medi on this phone"),
    ).toBeVisible();
    await expect(note).toHaveCount(0);
  });
}
