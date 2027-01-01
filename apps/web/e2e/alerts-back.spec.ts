// Coming back to the Alerts page with the browser's Back button (MEDI-585). Next.js then shows the
// page as it was first loaded, without asking the server, which only a real browser can show.
import { expect, test } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

test("GivenASavedAlert_WhenTheUserLeavesAndPressesBack_ThenItStillShowsAndTheNextSaveKeepsIt", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await keepInside(context, baseURL!);
  // A new token for each run, repeats and retries too: the stand-in API keeps saves by token until it
  // stops, and this test needs to start from the choices nobody has changed.
  const { project, repeatEachIndex, retry } = testInfo;
  const value = `alerts-back-${project.name}-${repeatEachIndex}-${retry}`;
  await context.addCookies([{ name: SESSION_COOKIE, value, url: baseURL! }]);
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 37.8989, longitude: -107.7128 });
  const alert = (name: string) => page.getByRole("group", { name, exact: true });
  const weather = alert("Weather warning").getByLabel("Phone");
  const forecast = alert("New avalanche forecast").getByLabel("Email");
  const status = page.locator("#alerts-red-mountain-pass:visible [role=status]");

  await page.goto("/notifications?area=red-mountain-pass");
  await weather.check();
  await expect(status).toHaveText("Saved.");

  // An in-app navigation: this mark is gone if the browser loads a new document.
  await page.evaluate(() => Object.assign(window, { sameDocument: true }));
  await page.getByRole("button", { name: "Use my location" }).click();
  await expect(page).toHaveURL(/\/forecast\?/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Red Mountain Pass");
  await page.goBack();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Alerts");
  expect(await page.evaluate(() => "sameDocument" in window)).toBe(true);
  await expect(weather).toBeChecked();

  await forecast.check();
  await expect(status).toHaveText("Saved.");
  await page.reload();
  await expect(weather).toBeChecked();
  await expect(forecast).toBeChecked();
});
