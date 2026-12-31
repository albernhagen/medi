import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, describe, expect, it, vi } from "vitest";
import { lookUpNearbyAction, stationDepthAction } from "./actions";
import { depthBody, placesBody, stationsBody, zonesBody } from "./nearby-sample";
import ForecastPage from "./page";
import { sampleForecast } from "./sample";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

// Grand Mesa, a US point in the sample.
const input = { latitude: "39.11539", longitude: "-107.65840" };
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");
const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};
const never = () => new Promise<Response>(() => {});

afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

type Route = () => Promise<Response>;

/** The API, with each nearby route's answer replaced by `routes`. Returns the paths asked for. */
function stubApi(routes: Record<string, Route> = {}, countryCode = "us") {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  const forecast = sampleForecast();
  const answers: Record<string, Route> = {
    "/weather/forecast": () => reply({ ...forecast, point: { ...forecast.point, countryCode } }),
    "/snow/stations": () => reply(stationsBody()),
    "/places/around": () => reply(placesBody()),
    "/avalanche/zones": () => reply(zonesBody()),
    "/areas": () => reply({ areas: [] }),
    ...routes,
  };
  const urls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string) => {
      urls.push(url);
      return (answers[new URL(url).pathname] ?? (() => reply({ code: "source_failed" }, 502)))();
    }),
  );
  vi.spyOn(console, "error").mockImplementation(() => {});
  return urls;
}

async function render(
  routes: Record<string, Route> = {},
  {
    countryCode = "us",
    finish = streamed,
  }: { countryCode?: string; finish?: (node: ReactNode) => Promise<string> | string } = {},
) {
  // The stations' "today" is the page's own clock at the point.
  vi.useFakeTimers({ now: new Date("2026-12-29T19:00:00Z"), toFake: ["Date"] });
  const urls = stubApi(routes, countryCode);
  const page = await finish(
    await ForecastPage({ searchParams: Promise.resolve({ ...input, view: "snowpack" }) }),
  );
  return { page, text: plain(page), urls };
}

describe("the forecast page's nearby stations and places (MEDI-306)", () => {
  it("GivenAUsPoint_WhenItsForecastOpens_ThenAMapOfThePointItsZoneStationsAndPlaces", async () => {
    const { page, text } = await render();
    expect(text).toContain("Nearby stations and places");
    expect(page).toContain('<section id="nearby-map" class="areas-map"');
    // The point is marked, and its zone filled with its danger colour.
    expect(page).toMatch(/class="map-area map-area-chosen" role="img" aria-label="Grand Mesa"/);
    expect(page).toContain('class="map-zone danger-3"');
    expect(page).toContain('aria-label="Invented Mesa SNOTEL, 44 inches of snow: go to its row"');
    expect(page).toContain('aria-label="Quiet Park SNOTEL, no depth reading: go to its row"');
    expect(page.match(/<rect class="map-pin"/g)).toHaveLength(3);
    expect(page).toContain('aria-label="Invented Peak, peak: show its danger"');
    expect(page.match(/class="map-pin map-pin-place"/g)).toHaveLength(2);
  });

  it("GivenStationsInRange_ThenTheTableListsThemNearestFirstWithEveryMeasurement", async () => {
    const { page } = await render();
    const rows = page.split(/<tr id="station-/).slice(1);
    expect(rows).toHaveLength(3);
    const first = plain(rows[0]!);
    expect(first).toContain("Invented Mesa SNOTEL");
    expect(first).toContain("10,000 ft, 2.4 miles away");
    for (const value of ["44″", "3″", "5″", "9″", "12.4″", "14°F"]) expect(first).toContain(value);
    expect(first).toContain("Reading from Wed, Dec 30, 1:00 AM MST");
    expect(rows[0]).toContain('<time dateTime="2026-12-30T08:00:00Z">');
    const second = plain(rows[1]!);
    expect(second).toContain("Reading from Sun, Dec 27");
    expect(second).toContain("New, 24 hours—no data");
    expect(second).toContain("-4°F");
    const third = plain(rows[2]!);
    expect(third).toContain("Depth—no data");
    expect(third).not.toMatch(/Depth0/);
    expect(plain(page)).toContain("New snow is the rise in the measured depth");
  });

  it("GivenNearbyPlaces_ThenEachHasItsElevationDistanceDirectionAndASaveButton", async () => {
    const { page, text } = await render();
    expect(text).toContain("Peak, 11,234 ft, 1.4 miles northeast");
    // An unknown elevation is left out, never 0.
    expect(text).toContain("Pass, 4.5 miles south");
    expect(page).toContain('aria-label="Save Invented Peak"');
    expect(page).toContain(
      'href="/forecast?latitude=39.13&amp;longitude=-107.64&amp;name=Invented+Peak"',
    );
  });

  it("GivenAPlaceAlreadySaved_ThenItSaysSavedAndItsPinIsTheAreas", async () => {
    const area = {
      id: "a1",
      name: "My peak",
      latitude: 39.13,
      longitude: -107.64,
      placeName: "",
      createdAt: "2026-12-26T09:00:00Z",
    };
    const { page, text } = await render({ "/areas": () => reply({ areas: [area] }) });
    expect(page).not.toContain('aria-label="Save Invented Peak"');
    expect(page).toContain('aria-label="Save Sample Pass"');
    expect(text).toContain("1.4 miles northeastSaved");
    expect(page).toContain('aria-label="My peak, saved: show its danger"');
    expect(page.match(/class="map-pin map-pin-place"/g)).toHaveLength(1);
  });

  it("GivenThePageOpens_ThenOneForecastRequestOnePlacesRequestAndNoDepthChart", async () => {
    const { page, urls } = await render();
    const asked = (path: string) => urls.filter((url) => new URL(url).pathname === path);
    expect(asked("/weather/forecast")).toHaveLength(1);
    expect(asked("/places/around")).toHaveLength(1);
    expect(asked("/snow/stations")).toHaveLength(1);
    expect(asked("/snow/depth")).toEqual([]);
    // The single "Measured snow depth" section is gone; the charts open from the rows.
    expect(plain(page)).not.toContain("Measured snow depth");
    expect(page).toContain('aria-expanded="false"');
  });

  it("GivenNoStationInRange_ThenOneSentenceInTheTablesPlaceAndTheMapAndPlacesStillShow", async () => {
    const { page, text } = await render(
      { "/snow/stations": () => reply({ stations: [], unavailable: [], sources: [] }) },
      { countryCode: "ca" },
    );
    expect(text).toContain(
      "No snow station is within 15 miles of this point, so there are no measurements to show.",
    );
    expect(page).not.toContain("station-table");
    expect(page).toContain('id="nearby-map"');
    expect(text).toContain("Invented Peak");
  });

  it("GivenABritishColumbiaStation_ThenItsLicenceShowsAndItsRowOpensNoChart", async () => {
    const [first] = stationsBody().stations;
    const bc = {
      ...first,
      id: "2B08P",
      name: "St. Leon Creek",
      network: "BC snow station",
      url: "https://open.canada.ca/data/en/dataset/abc",
    };
    const attribution = "Contains information licensed under the Open Government Licence.";
    const { page, text } = await render({
      "/snow/stations": () =>
        reply({
          stations: [bc],
          sources: [{ network: "BC snow station", attribution, status: "ok" }],
        }),
    });
    expect(text).toContain("St. Leon Creek BC snow station");
    expect(text).toContain(attribution);
    expect(page.split('<tr id="station-2B08P"')[1]).not.toMatch(/^.*?aria-expanded.*?<\/tr>/);
    expect(text).not.toContain("Select a station for its last 30 days");
  });

  it.each([
    ["/snow/stations", "The nearby snow stations didn't answer.", "Invented Peak"],
    ["/places/around", "The nearby places didn't load.", "Invented Mesa SNOTEL"],
    ["/avalanche/zones", "Avalanche danger isn't available right now", "Invented Mesa SNOTEL"],
  ])("Given%sFails_ThenItsPartSaysSoAndTheRestShows", async (path, sentence, rest) => {
    const { page, text } = await render({ [path]: () => reply({}, 502) });
    expect(text).toContain(sentence);
    expect(text).toContain(rest);
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(page).toContain('id="nearby-map"');
  });

  it("GivenNothingNearbyHasAnswered_ThenTheForecastRendersWithoutWaiting", async () => {
    const { page, text } = await render(
      { "/snow/stations": never, "/places/around": never, "/avalanche/zones": never },
      { finish: (node) => renderToStaticMarkup(node) },
    );
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("Loading the nearby snow stations.");
    expect(text).toContain("Loading the nearby places.");
    expect(text).toContain("Loading the map.");
  });

  it("GivenThePage_ThenTheSectionIsAfterTheModelTableAndBeforeTheSources", async () => {
    const { page } = await render();
    const at = (id: string) => page.indexOf(id);
    expect(at('id="by-model-heading"')).toBeLessThan(at('id="nearby"'));
    expect(at('id="nearby"')).toBeLessThan(at('id="sources"'));
  });
});

describe("what a press asks (MEDI-306)", () => {
  it("GivenAStation_ThenOneDepthRequestAtItsOwnPlace", async () => {
    const urls = stubApi({ "/snow/depth": () => reply(depthBody()) });
    const result = await stationDepthAction(input, 39.15, -107.6584);
    expect(result).toMatchObject({ ok: true, depth: { station: { id: "1234" } } });
    expect(urls).toEqual(["http://api:8080/snow/depth?latitude=39.15&longitude=-107.6584"]);
  });

  it("GivenAPlace_ThenOneLookup", async () => {
    const urls = stubApi({
      "/location/forecast-point": () =>
        reply({ location: { name: "Mesa Lakes" }, elevation: { feet: 10318 } }),
    });
    expect(await lookUpNearbyAction(input, 39.05, -108.06)).toEqual({
      ok: true,
      place: { name: "Mesa Lakes", elevationFeet: 10318 },
    });
    expect(urls).toHaveLength(1);
  });

  it.each([
    ["text", "39.1", -107],
    ["out of range", 91, -107],
    ["nothing", undefined, undefined],
  ])("GivenAPointThatIs %s_ThenNoRequest", async (_name, latitude, longitude) => {
    const urls = stubApi();
    expect(await stationDepthAction(input, latitude, longitude)).toEqual({
      ok: false,
      failure: "unavailable",
    });
    expect(await lookUpNearbyAction(input, latitude, longitude)).toEqual({
      ok: false,
      failure: "unavailable",
    });
    expect(urls).toEqual([]);
  });

  it("GivenNoSession_ThenGoesToSignInAndBackToTheForecast", async () => {
    session.token = null;
    const urls = stubApi();
    await expect(stationDepthAction(input, 39.15, -107.6584)).rejects.toMatchObject({
      digest: expect.stringContaining(encodeURIComponent("/forecast?latitude=39.11539")),
    });
    expect(urls).toEqual([]);
  });
});
