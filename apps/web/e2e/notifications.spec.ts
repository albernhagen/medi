// Turning on notifications in a real browser (MEDI-588): the switch, the service worker that shows a
// push, and signing out. Three things are stand-ins: the sign-up with the browser maker's push server,
// since the tests reach no outside service, and the permission and the drawing of a notification,
// which a browser with no window refuses. The browser is handed the push itself.
import { expect, test } from "@playwright/test";
import { SESSION_COOKIE } from "../app/sign-in/session";
import { keepInside } from "./outside-hosts";

test("GivenThePersonTurnsThemOn_WhenAPushComes_ThenItShowsNothingIsKeptAndSignOutEndsIt", async ({
  page,
  context,
  baseURL,
}, testInfo) => {
  await keepInside(context, baseURL!);
  test.setTimeout(60_000);
  const { project, repeatEachIndex, retry } = testInfo;
  // The stand-in API keeps devices by token until it stops.
  const value = `notifications-${project.name}-${repeatEachIndex}-${retry}`;
  await context.addCookies([{ name: SESSION_COOKIE, value, url: baseURL! }]);
  await page.addInitScript((endpoint) => {
    let permission = "default";
    try {
      permission = localStorage.getItem("test-permission") ?? permission;
    } catch {
      // The blank page before the first one has no storage.
    }
    Object.defineProperty(Notification, "permission", { get: () => permission });
    Notification.requestPermission = async () => {
      localStorage.setItem("test-permission", "granted");
      permission = "granted";
      return "granted";
    };
    const on = () => sessionStorage.getItem("test-subscribed") === "1";
    const subscription = {
      endpoint,
      options: { applicationServerKey: null },
      toJSON: () => ({ endpoint, keys: { p256dh: "p", auth: "a" } }),
      unsubscribe: async () => {
        sessionStorage.removeItem("test-subscribed");
        return true;
      },
    };
    Object.assign(PushManager.prototype, {
      getSubscription: async () => (on() ? subscription : null),
      subscribe: async () => {
        sessionStorage.setItem("test-subscribed", "1");
        return subscription;
      },
    });
  }, `https://web.push.apple.com/${value}`);

  await page.goto("/notifications?area=red-mountain-pass");
  const hint = page.locator("#alerts-phone-red-mountain-pass");
  await expect(page.locator("#alerts-phone-red-mountain-pass:visible")).toBeVisible();
  await page.getByRole("button", { name: "Turn on notifications" }).click();
  const devices = page.getByRole("region", { name: "This device" }).getByRole("listitem");
  await expect(devices).toHaveCount(1);
  await expect(devices).toContainText("(this device)");
  await expect(hint).toHaveCount(0);
  await page.getByRole("button", { name: "Send a test" }).click();
  await expect(page.getByText(/^Sent\./)).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("notifications-on.png"), fullPage: true });

  // The browser gives the real service worker the message the API would have sent.
  const [worker] = context.serviceWorkers();
  expect(worker!.url()).toBe(`${baseURL}/sw.js`);
  await worker!.evaluate(() => {
    const scope = globalThis as unknown as {
      registration: { showNotification: unknown };
      shown: unknown[];
    };
    scope.shown = [];
    scope.registration.showNotification = async (title: string, options: object) =>
      scope.shown.push({ title, ...options });
  });
  const browser = await context.newCDPSession(page);
  const registered = new Promise<string>((resolve) =>
    browser.on("ServiceWorker.workerRegistrationUpdated", ({ registrations }) => {
      const own = registrations.find(({ scopeURL }) => scopeURL === `${baseURL}/`);
      if (own) resolve(own.registrationId);
    }),
  );
  await browser.send("ServiceWorker.enable");
  const body = "Notifications work on this device.";
  const navigate = `${baseURL}/areas`;
  await browser.send("ServiceWorker.deliverPushMessage", {
    origin: baseURL!,
    registrationId: await registered,
    data: JSON.stringify({ web_push: 8030, notification: { title: "Medi", body, navigate } }),
  });
  await expect
    .poll(() => worker!.evaluate(() => (globalThis as unknown as { shown: unknown[] }).shown))
    .toEqual([{ title: "Medi", body, icon: "/app-icons/icon-192.png", data: { navigate } }]);

  // Signed-in pages were opened with the worker running, and none of them was kept.
  await page.goto("/areas");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Areas");
  const kept = await page.evaluate(async () => ({
    caches: await caches.keys(),
    databases: (await indexedDB.databases()).length,
  }));
  expect(kept).toEqual({ caches: [], databases: 0 });

  // Sign-out takes the device off the list, seen by signing in as the same person again.
  await page.goto("/sign-in");
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByText("You're signed out.")).toBeVisible();
  await context.addCookies([{ name: SESSION_COOKIE, value, url: baseURL! }]);
  await page.goto("/notifications");
  await expect(page.getByRole("button", { name: "Turn on notifications" })).toBeVisible();
  await expect(devices).toHaveCount(0);
});
