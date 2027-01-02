import { act } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { onPageUnits } from "../../components/account-units";
import type { UnitSystem } from "../../lib/units";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import type { ForecastState } from "./forecast";
import ForecastPage from "./page";

// What the forecast page tells the footer's units switch once it is on screen (MEDI-901).

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: (name: string) => ({ name, value: "token-1" }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));
// The screen's own effects need a real browser's layout; only what the page puts around it matters here.
vi.mock("./forecast-screen", () => ({
  ForecastScreen: ({ state }: { state: ForecastState }) => state.status,
}));

let page: FakePage;
let stop = () => {};
const heard = vi.fn<(units: UnitSystem) => void>();

beforeEach(async () => {
  page = await mountOnFakeDom();
  heard.mockReset();
  stop = onPageUnits(heard);
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  // A metric account; nothing else loads.
  vi.stubGlobal("fetch", (url: string) =>
    Promise.resolve(
      new URL(url).pathname === "/me"
        ? Response.json({ email: "skier@example.com", owner: false, units: "metric" })
        : new Response("{}", { status: 502 }),
    ),
  );
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  stop();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const open = async (latitude: string) => {
  const searchParams = Promise.resolve({ latitude, longitude: "-107.65840" });
  const drawn = await ForecastPage({ searchParams });
  await act(async () => page.root.render(drawn));
};

it("GivenAMetricAccount_WhenAPointsPageIsDrawn_ThenTheSwitchHearsMetric", async () => {
  await open("39.11539");
  expect(page.container.textContent).toBe("failed");
  expect(heard.mock.calls).toEqual([["metric"]]);
});

it("GivenAMetricAccount_WhenABadAddressIsDrawn_ThenTheSwitchHearsNothing", async () => {
  // The page doesn't read the units for it, so its inches aren't the account's.
  await open("x");
  expect(page.container.textContent).toBe("form");
  expect(heard).not.toHaveBeenCalled();
});
