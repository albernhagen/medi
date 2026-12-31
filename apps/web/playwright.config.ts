// Browser tests of the main screens (docs/features/browser-tests.md). It builds the web app once and
// serves that build, with a stand-in for the Go API, so a run needs no Docker, account or network.
import { defineConfig } from "@playwright/test";

const HOST = "127.0.0.1";
const WEB_URL = `http://${HOST}:3100`;
const API_URL = `http://${HOST}:3101`;

// Every setting that can point the web server at another service is set here, so a value in the
// shell can't. The Google ones are placeholders: with them the sign-in page shows the deployed
// site's button, which no test presses.
const WEB_ENV = {
  MEDI_API_URL: API_URL,
  MEDI_API_AUDIENCE: "",
  MEDI_APP_ENVIRONMENT: "local",
  FIREBASE_AUTH_EMULATOR_HOST: "",
  // The area page's sub nav has all seven tabs with it (area-nav.spec.ts).
  MEDI_ACCURACY_ENABLED: "true",
  MEDI_PUBLIC_URL: WEB_URL,
  MEDI_GOOGLE_CLIENTID: "placeholder",
  MEDI_GOOGLE_CLIENTSECRET: "placeholder",
  MEDI_FIREBASE_APIKEY: "placeholder",
  NEXT_TELEMETRY_DISABLED: "1",
};

export default defineConfig({
  testDir: "e2e",
  // Vitest runs the *.test.* files beside the spec.
  testMatch: "**/*.spec.ts",
  forbidOnly: Boolean(process.env.CI),
  fullyParallel: true,
  workers: 4,
  retries: 0,
  reporter: "list",
  // Longer than every wait in screens.spec.ts together (four of 20 s, two of 10 s and one of 5 s), so a
  // screen that fails them all still gets its screenshot.
  timeout: 150_000,
  expect: { timeout: 20_000 },
  use: {
    baseURL: WEB_URL,
    browserName: "chromium",
    locale: "en-US",
    timezoneId: "America/Denver",
    trace: "off",
  },
  // Not Playwright's `isMobile`: a phone browser widens its window to fit a page that is too wide,
  // which would hide the sideways scroll the tests look for.
  projects: [
    { name: "phone", use: { viewport: { width: 360, height: 800 } } },
    { name: "desktop", use: { viewport: { width: 1280, height: 900 } } },
  ],
  webServer: [
    {
      name: "stand-in API",
      command: "node e2e/stand-in-api.mjs 3101",
      url: `${API_URL}/health`,
      reuseExistingServer: false,
    },
    {
      name: "web app",
      command: `pnpm run build && pnpm exec next start --hostname ${HOST} --port 3100`,
      url: `${WEB_URL}/sign-in`,
      env: WEB_ENV,
      timeout: 4 * 60_000,
      reuseExistingServer: false,
    },
  ],
});
