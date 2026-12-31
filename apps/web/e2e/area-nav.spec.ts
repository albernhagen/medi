// The area page's sub nav on a phone (MEDI-741, docs/features/area-views.md): the Avalanche link's
// rating leaves room for all four links. Rogers Pass in the stand-in API is rated 3 Considerable
// today, the scale's longest word.
import { expect, test } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

for (const width of [390, 375, 360]) {
  test(`GivenA${width}PxPhoneAndConsiderableDanger_WhenTheAreaPageOpens_ThenAllFourLinksShowWhole`, async ({
    page,
    context,
    baseURL,
  }, testInfo) => {
    test.skip(testInfo.project.name !== "phone", "this test sets its own width, so once is enough");
    await page.setViewportSize({ width, height: 844 });
    await keepInside(context, baseURL!);
    await context.addCookies([{ name: SESSION_COOKIE, value: "browser-test", url: baseURL! }]);
    await page.goto("/forecast?latitude=51.3012&longitude=-117.5203");

    const nav = page.getByRole("navigation", { name: "Area sections" });
    // The rating streams in after the page. A browser may put a space before the hidden comma.
    const avalanche = nav.getByRole("link", { name: /^Avalanche ?, danger 3 Considerable$/ });
    await expect(avalanche).toBeVisible();
    await expect(nav.getByRole("link")).toHaveCount(4);
    await page.evaluate(() => document.fonts.ready);

    const fit = await nav.evaluate((bar) => {
      const row = bar.querySelector(".area-nav-row")!;
      const edge = row.getBoundingClientRect();
      const links = [...row.querySelectorAll("a")];
      return {
        cutOff: links
          .filter((link) => {
            const box = link.getBoundingClientRect();
            return box.left < edge.left - 0.5 || box.right > edge.right + 0.5;
          })
          .map((link) => link.textContent),
        sideways: row.scrollWidth - row.clientWidth,
        // What a link holds stays inside its own height.
        tooTall: links
          .filter((link) => link.scrollHeight > link.clientHeight)
          .map((link) => link.textContent),
      };
    });
    expect(fit).toEqual({ cutOff: [], sideways: 0, tooTall: [] });
  });
}
