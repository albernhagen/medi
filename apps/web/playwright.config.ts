// Browser tests (MEDI-523, docs/features/browser-tests.md): the main screens in Chromium at a phone
// and a desktop size, against a stand-in for the Go API. The platform's `e2e` check runs this in CI.
import { defineConfig } from "@playwright/test";
import { STAND_IN_PORT } from "./e2e/stand-in-api";

const PORT = 3198;
const baseURL = `http://127.0.0.1:${PORT}`;

export default defineConfig({
  testDir: "./e2e",
  testMatch: "*.spec.ts",
  globalSetup: "./e2e/stand-in-api.ts",
  fullyParallel: true,
  workers: 4,
  // The whole run, build included, has 5 minutes.
  globalTimeout: 5 * 60_000,
  timeout: 60_000,
  expect: { timeout: 15_000 },
  reporter: "list",
  use: {
    browserName: "chromium",
    baseURL,
    trace: "off",
    // Only this machine resolves, so a request the tests don't know about can't leave it.
    launchOptions: { args: ["--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"] },
  },
  // Sizes only, not `isMobile`: a phone browser widens innerWidth to fit a page that is too wide,
  // which would hide the sideways scroll the tests look for.
  projects: [
    { name: "phone", use: { viewport: { width: 360, height: 800 } } },
    { name: "desktop", use: { viewport: { width: 1280, height: 900 } } },
  ],
  webServer: {
    command: `pnpm run build && pnpm run start --hostname 127.0.0.1 --port ${PORT}`,
    url: `${baseURL}/sign-in`,
    timeout: 4 * 60_000,
    env: {
      NEXT_TELEMETRY_DISABLED: "1",
      MEDI_APP_ENVIRONMENT: "local",
      MEDI_API_URL: `http://127.0.0.1:${STAND_IN_PORT}`,
      // Placeholders that make the sign-in page show the Google button, as on the deployed site.
      // No test presses it, so they are never sent anywhere.
      FIREBASE_AUTH_EMULATOR_HOST: "",
      MEDI_PUBLIC_URL: baseURL,
      MEDI_GOOGLE_CLIENTID: "e2e",
      MEDI_GOOGLE_CLIENTSECRET: "e2e",
      MEDI_FIREBASE_APIKEY: "e2e",
    },
  },
});
