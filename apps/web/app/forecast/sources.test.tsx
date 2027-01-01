import { renderToStaticMarkup } from "react-dom/server";
import type { ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";
import { toApiAvalancheForecast, toApiTownForecast } from "../../lib/medi-api-client";
import type { ApiAvalancheForecast } from "./avalanche-forecast";
import type { ApiDiscussion, ApiForecast, ForecastState } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import type { ApiAccuracyStation, ApiForecastAccuracy } from "./forecast-accuracy";
import type { NearbyStation, NearbyStationsResult } from "./nearby";
import { sampleAvalancheBody, sampleForecast, sampleTownForecastBody } from "./sample";
import {
  avalancheLinks,
  caicLinks,
  discussionLinks,
  forecastSourceLinks,
  inRegion,
  moreForecasts,
  sourceLink,
  stationLinks,
  townLinks,
  type OutsideForecaster,
  type SourceLink,
} from "./sources";
import { MoreForecasts, SourceLine } from "./sources-view";
import { buildForecastView } from "./view";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const forecast = sampleForecast();
const ready: ForecastState = {
  status: "ready",
  input: { latitude: "39.11539", longitude: "-107.65840" },
  forecast,
} as ForecastState;
const NOW = new Date("2026-02-20T00:30:00Z");

const discussion: ApiDiscussion = {
  officeId: "GJT",
  officeName: "Grand Junction",
  productName: "Area Forecast Discussion",
  issuedAt: "2026-02-19T20:25:00Z",
  text: ".KEY MESSAGES...\nSnow tonight.",
  url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
};

const avalanche = (change: Partial<ApiAvalancheForecast> = {}): ApiAvalancheForecast => ({
  ...toApiAvalancheForecast(sampleAvalancheBody())!,
  ...change,
});

const station = {
  id: "682:CO:SNTL",
  name: "Mesa Lakes",
  elevation: 10_000,
  distance: 3,
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=682",
};
const nearbyStation = (change: Partial<NearbyStation> = {}) =>
  ({ ...station, network: "SNOTEL", ...change }) as NearbyStation;
const nearby = (...stations: NearbyStation[]): NearbyStationsResult => ({
  ok: true,
  stations,
  unavailable: [],
  sourceFailed: false,
  attributions: [],
});
const accuracyAt = (s: ApiAccuracyStation): ApiForecastAccuracy =>
  ({
    station: s,
    from: "2026-01-01",
    to: "2026-02-19",
    models: [],
  }) as unknown as ApiForecastAccuracy;

/** Every href in the markup. */
const hrefs = (html: string) => [...html.matchAll(/href="([^"]*)"/g)].map((m) => m[1]!);

describe("sourceLink", () => {
  it("GivenAnHttpsUrl_WhenMadeALink_ThenItsTextNamesTheDestinationAndItsSite", () => {
    expect(sourceLink("Grand Mesa forecast", "https://www.example.org/zone/1")).toEqual({
      text: "Grand Mesa forecast, example.org",
      url: "https://www.example.org/zone/1",
    });
  });

  it.each([
    ["http", "http://example.org/"],
    ["javascript", "javascript:alert(1)"],
    ["a relative path", "/forecast"],
    ["not a string", 42],
    ["null", null],
  ])("GivenA%sUrl_WhenMadeALink_ThenNoLink", (_name, url) => {
    expect(sourceLink("A source", url)).toBeNull();
  });
});

describe("forecastSourceLinks", () => {
  it("GivenTheModelsShown_WhenListed_ThenEachLinksToItsOpenMeteoPage", () => {
    const { models } = forecastSourceLinks(forecast, []);
    expect(models.map((m) => m.text)).toEqual(
      forecast.models.map((m) => `${m.name} model, open-meteo.com`),
    );
    expect(models.find((m) => m.text.startsWith("ECMWF"))?.url).toBe(
      "https://open-meteo.com/en/docs/ecmwf-api",
    );
    expect(models.find((m) => m.text.startsWith("GEM"))?.url).toBe(
      "https://open-meteo.com/en/docs/gem-api",
    );
  });

  it("GivenAModelLeftOutOfTheForecast_WhenListed_ThenItHasNoLink", () => {
    const one: ApiForecast = { ...forecast, models: forecast.models.slice(0, 1) };
    expect(forecastSourceLinks(one, []).models).toHaveLength(1);
  });

  it("GivenThePoint_WhenListed_ThenLinksOpenMeteosForecastForItsLatitudeAndLongitude", () => {
    const { openMeteoPoint } = forecastSourceLinks(forecast, []);
    const url = new URL(openMeteoPoint!.url);
    expect(url.origin + url.pathname).toBe("https://open-meteo.com/en/docs");
    expect(url.searchParams.get("latitude")).toBe(String(forecast.point.latitude));
    expect(url.searchParams.get("longitude")).toBe(String(forecast.point.longitude));
  });

  it("GivenWhereTheElevationCameFrom_WhenListed_ThenLinksThatSource", () => {
    expect(forecastSourceLinks(forecast, []).elevation?.url).toBe(
      "https://apps.nationalmap.gov/epqs/",
    );
    const fallback = { ...forecast, point: { ...forecast.point, elevationSource: "open-meteo" } };
    expect(forecastSourceLinks(fallback as ApiForecast, []).elevation?.url).toBe(
      "https://open-meteo.com/en/docs/elevation-api",
    );
  });
});

describe("moreForecasts", () => {
  const colorado = { latitude: 39.1, longitude: -107.7, state: "Colorado", countryCode: "us" };
  const utah = { latitude: 40.6, longitude: -111.6, state: "Utah", countryCode: "us" };
  const list: OutsideForecaster[] = [
    {
      name: "Colorado videos",
      url: "https://video.example.org/colorado",
      region: { kind: "states", countryCode: "US", states: ["Colorado"] },
    },
    {
      name: "Wasatch blog",
      url: "https://blog.example.org/",
      region: { kind: "box", south: 40, west: -112, north: 41, east: -111 },
    },
    {
      name: "Not https",
      url: "http://plain.example.org/",
      region: { kind: "states", countryCode: "us", states: ["Colorado"] },
    },
  ];

  it("GivenAPointInsideAnEntrysRegion_WhenListed_ThenShowsItsLink", () => {
    expect(moreForecasts(list, colorado)).toEqual([
      { text: "Colorado videos, video.example.org", url: "https://video.example.org/colorado" },
    ]);
    expect(moreForecasts(list, utah).map((l) => l.text)).toEqual([
      "Wasatch blog, blog.example.org",
    ]);
  });

  it("GivenAPointOutsideEveryRegion_WhenListed_ThenShowsNothing", () => {
    const bc = { latitude: 51, longitude: -118, state: "British Columbia", countryCode: "ca" };
    expect(moreForecasts(list, bc)).toEqual([]);
  });

  it("GivenAStateListForAnotherCountry_WhenThePointSharesTheName_ThenItIsNotInTheRegion", () => {
    const region = { kind: "states", countryCode: "ca", states: ["Colorado"] } as const;
    expect(inRegion(region, colorado)).toBe(false);
  });

  it("GivenAnEntry_WhenItsRegionHoldsThePoint_ThenTheSourcesShowItUnderMoreForecasts", () => {
    const view = buildForecastView(forecast, NOW);
    const more = moreForecasts(list, forecast.point);
    const html = renderToStaticMarkup(<MoreForecasts links={more} />);
    expect(view.sourceLinks.more).toEqual([]);
    expect(html).toContain('<h3 id="more-forecasts-heading">More forecasts</h3>');
    expect(html).toContain(
      '<a href="https://video.example.org/colorado" rel="noreferrer">Colorado videos, video.example.org</a>',
    );
    expect(renderToStaticMarkup(<MoreForecasts links={[]} />)).toBe("");
  });
});

describe("streamed sources", () => {
  it("GivenTheWeatherOfficesDiscussion_WhenListed_ThenLinksItsAfdAndThePointsForecastPage", () => {
    const links = discussionLinks(ready, { ok: true, discussion });
    expect(links[0]).toEqual({
      text: "National Weather Service GJT forecast discussion, forecast.weather.gov",
      url: discussion.url,
    });
    const point = new URL(links[1]!.url);
    expect(point.origin + point.pathname).toBe("https://forecast.weather.gov/MapClick.php");
    expect(point.searchParams.get("lat")).toBe(String(forecast.point.latitude));
  });

  it("GivenTheDiscussionFailed_WhenListed_ThenNoWeatherOfficeLinks", () => {
    expect(discussionLinks(ready, { ok: false, failure: "unavailable" })).toEqual([]);
    expect(discussionLinks(ready, null)).toEqual([]);
  });

  it("GivenAnAvalancheForecast_WhenListed_ThenLinksTheZonesForecastThenTheCentersHome", () => {
    const f = avalanche({
      zone: { name: "Grand Mesa", url: null },
      forecastUrl: "https://avalanche.state.co.us/?zone=grand-mesa",
      center: {
        id: "CAIC",
        name: "Colorado Avalanche Information Center",
        url: "https://avalanche.state.co.us/",
      },
    });
    expect(avalancheLinks({ ok: true, forecast: f })).toEqual([
      {
        text: "Colorado Avalanche Information Center forecast for Grand Mesa, avalanche.state.co.us",
        url: "https://avalanche.state.co.us/?zone=grand-mesa",
      },
      {
        text: "Colorado Avalanche Information Center home page, avalanche.state.co.us",
        url: "https://avalanche.state.co.us/",
      },
    ]);
  });

  it("GivenAnHttpForecastUrl_WhenListed_ThenOnlyTheHttpsHomePageIsLinked", () => {
    const f = avalanche({ forecastUrl: "http://example.org/forecast" });
    expect(avalancheLinks({ ok: true, forecast: f }).map((l) => l.url)).not.toContain(
      "http://example.org/forecast",
    );
  });

  it("GivenNoAvalancheForecast_WhenListed_ThenNoAvalancheLinks", () => {
    expect(avalancheLinks(null)).toEqual([]);
    expect(avalancheLinks({ ok: false, failure: "no_zone" } as never)).toEqual([]);
  });

  it("GivenACaicPoint_WhenListed_ThenLinksTheRegionalDiscussion", () => {
    expect(caicLinks({ ok: false })).toEqual([
      {
        text: "CAIC Regional Discussion, avalanche.state.co.us",
        url: "https://avalanche.state.co.us/",
      },
    ]);
    expect(caicLinks(null)).toEqual([]);
  });

  it("GivenATownForecast_WhenListed_ThenLinksEnvironmentCanadasPageForTheTown", () => {
    const townForecast = toApiTownForecast(sampleTownForecastBody())!;
    const links = townLinks({ ok: true, townForecast });
    const town = townForecast.town.status === "ok" ? townForecast.town.town : null;
    expect(links[0]).toEqual({
      text: `Environment Canada forecast for ${town!.name}, ${new URL(town!.url).hostname.replace(/^www\./, "")}`,
      url: town!.url,
    });
    expect(townLinks(null)).toEqual([]);
  });

  it("GivenAMeasuredSnowStation_WhenListed_ThenLinksTheStationsOwnPageOnce", () => {
    const links = stationLinks(nearby(nearbyStation()), {
      ok: true,
      accuracy: accuracyAt({ ...station, network: "SNOTEL" }),
    });
    expect(links).toEqual([
      { text: "Mesa Lakes SNOTEL station, wcc.sc.egov.usda.gov", url: station.url },
    ]);
  });

  it("GivenABritishColumbiaStation_WhenListed_ThenLinksItsPage", () => {
    const bc = {
      ...station,
      name: "Mount Abbott",
      url: "https://open.canada.ca/data/en/dataset/abc",
      network: "BC snow station" as const,
    };
    expect(stationLinks(null, { ok: true, accuracy: accuracyAt(bc) })).toEqual([
      { text: "Mount Abbott BC snow station, open.canada.ca", url: bc.url },
    ]);
    // The province's stations share one page, so the table's are one link.
    const inTable = nearbyStation({ url: bc.url, network: "BC snow station" });
    expect(stationLinks(nearby(inTable, inTable), null)).toEqual([
      { text: "British Columbia's snow stations, open.canada.ca", url: bc.url },
    ]);
    expect(stationLinks(null, null)).toEqual([]);
    expect(stationLinks({ ok: false }, null)).toEqual([]);
  });
});

describe("the Sources section", () => {
  const html = renderToStaticMarkup(
    <ForecastScreen
      state={ready}
      now={NOW}
      sources={
        <SourceLine
          lead="Weather office"
          links={discussionLinks(ready, { ok: true, discussion })}
        />
      }
    />,
  );
  const foot = html.slice(html.indexOf('<footer id="sources"'));

  it("GivenALiveForecast_WhenRendered_ThenLinksEveryModelShownToItsOpenMeteoPage", () => {
    for (const m of forecast.models) {
      expect(foot).toContain(`${m.name} model, open-meteo.com</a>`);
    }
    expect(foot).toContain("Open-Meteo&#x27;s forecast for this point, open-meteo.com</a>");
    expect(foot).toContain("USGS Elevation Point Query Service, apps.nationalmap.gov</a>");
  });

  it("GivenTheWeatherOfficesDiscussion_WhenShown_ThenSourcesLinkItsAreaForecastDiscussion", () => {
    expect(foot).toContain(
      `<a href="${discussion.url.replaceAll("&", "&amp;")}" rel="noreferrer">National Weather Service GJT forecast discussion, forecast.weather.gov</a>`,
    );
  });

  it("GivenSourcesThePageDidntUse_WhenRendered_ThenTheyAreNotListed", () => {
    expect(foot).not.toMatch(/Avalanche forecast:|Measured snow:|Town forecast:|More forecasts/);
  });

  it("GivenEveryLink_WhenRendered_ThenItIsHttpsAndItsTextIsNotABareUrlOrLink", () => {
    for (const href of hrefs(foot)) expect(href).toMatch(/^https:\/\//);
    const texts = [...foot.matchAll(/<a [^>]*>([^<]*)<\/a>/g)].map((m) => m[1]!.trim());
    for (const text of texts) {
      expect(text).not.toMatch(/^(link|https?:\/\/)/i);
      expect(text.length).toBeGreaterThan(4);
    }
    expect(foot).not.toContain('target="_blank"');
  });

  it("GivenNoLinks_WhenALineIsRendered_ThenNothingShows", () => {
    const none: SourceLink[] = [];
    expect(renderToStaticMarkup(<SourceLine lead="Avalanche forecast" links={none} />)).toBe("");
  });

  it("GivenModelsThatShareAPage_WhenALineIsRendered_ThenEachGetsALinkWithoutADuplicateKey", () => {
    const page = "https://open-meteo.com/en/docs/gfs-api";
    const shared: SourceLink[] = [
      { text: "NBM model, open-meteo.com", url: page },
      { text: "GFS model, open-meteo.com", url: page },
    ];
    const html = renderToStaticMarkup(<SourceLine lead="Weather models" links={shared} />);
    expect(hrefs(html)).toEqual([page, page]);
    // The server renderer doesn't warn on duplicate keys, so check the keys on the element tree.
    const line = SourceLine({ lead: "Weather models", links: shared }) as ReactElement<{
      children: unknown[];
    }>;
    const list = line.props.children.find(Array.isArray) as ReactElement[];
    const keys = list.map((el) => el.key);
    expect(new Set(keys).size).toBe(shared.length);
  });

  it("GivenForecastersThatShareAPage_WhenListed_ThenEachHasItsOwnKey", () => {
    const url = "https://example.com/forecast";
    const shared: SourceLink[] = [
      { text: "One forecaster, example.com", url },
      { text: "Another forecaster, example.com", url },
    ];
    const section = MoreForecasts({ links: shared }) as ReactElement<{ children: unknown[] }>;
    const ul = section.props.children.find(
      (c) => (c as ReactElement).type === "ul",
    ) as ReactElement<{ children: ReactElement[] }>;
    expect(new Set(ul.props.children.map((el) => el.key)).size).toBe(shared.length);
  });
});
