// A stand-in for the Go API, for the browser tests only (MEDI-523). playwright.config.ts starts it
// and points MEDI_API_URL at it, so a page is drawn with no Docker, sign-in server or outside
// service. Its answers are the unit tests' samples and the recordings in
// apps/api/internal/*/testdata, moved to today. stand-in-api.test.ts reads each one through the web
// app's own API client, so an answer the client would refuse fails `pnpm test`.
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import path from "node:path";
import type { Coordinates } from "../lib/coordinates";
import type { ApiForecast } from "../app/forecast/forecast";
import { localDate } from "../app/forecast/day-strip";
import { addDays } from "../app/forecast/long-range";
import { placesBody, stationsBody } from "../app/forecast/nearby-sample";
import {
  SAMPLE,
  sampleAvalancheBody,
  sampleCanadianAvalancheBody,
  sampleForecast,
  sampleProbabilities,
  sampleTownForecastBody,
  withoutModels,
  type ForecastSample,
} from "../app/forecast/sample";
import {
  BC_PARTS,
  samplePastSeason,
  sampleSeasonBody,
  sampleSeasonDays,
} from "../app/forecast/season-sample";

/** Where it listens; playwright.config.ts builds MEDI_API_URL from it. */
export const STAND_IN_PORT = 3199;

const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;

/** The forecast page's 14 days. */
const FORECAST_HOURS = 14 * 24;

export interface TestArea extends Coordinates {
  id: string;
  name: string;
}

/** The two saved areas the tests open, one on each side of the border. */
export const RED_MOUNTAIN_PASS: TestArea = {
  id: "red-mountain-pass",
  name: "Red Mountain Pass",
  latitude: 37.8989,
  longitude: -107.7128,
};
export const ROGERS_PASS: TestArea = {
  id: "rogers-pass",
  name: "Rogers Pass",
  latitude: 51.3012,
  longitude: -117.5203,
};
const AREAS = [RED_MOUNTAIN_PASS, ROGERS_PASS];

const zoneOf = (area: TestArea) => (area === ROGERS_PASS ? "America/Vancouver" : "America/Denver");

const POINTS: Record<string, Partial<ApiForecast["point"]>> = {
  [RED_MOUNTAIN_PASS.id]: { elevation: 11_018, county: "Ouray County" },
  [ROGERS_PASS.id]: {
    elevation: 4_364,
    county: "Columbia-Shuswap Regional District",
    state: "British Columbia",
    country: "Canada",
    countryCode: "ca",
  },
};

const RECORDINGS = path.join(import.meta.dirname, "../../api/internal");

/** One of the Go API tests' recorded provider answers. */
const recording = (file: string): unknown =>
  JSON.parse(readFileSync(path.join(RECORDINGS, file), "utf8"));

/**
 * A sample moved so that `asOf`, the moment it stands for, is `now`: every time in it moves by the
 * same amount, and every bare date by the same number of days in `zone`.
 */
export function movedToNow<T>(body: T, asOf: string, now: Date, zone: string): T {
  const shift = now.getTime() - Date.parse(asOf);
  const days = Math.round(
    (Date.parse(localDate(now, zone)) - Date.parse(localDate(new Date(asOf), zone))) / DAY_MS,
  );
  return JSON.parse(JSON.stringify(body), (_, value: unknown) => {
    if (typeof value !== "string") return value;
    if (/^\d{4}-\d\d-\d\d$/.test(value)) return addDays(value, days);
    if (/^\d{4}-\d\d-\d\dT[\d:.]+(Z|[+-]\d\d:\d\d)$/.test(value)) {
      return new Date(Date.parse(value) + shift).toISOString();
    }
    return value;
  }) as T;
}

/** A moment as the zone's own time with its UTC offset, as the API writes hours. */
function withOffset(at: Date, zone: string): string {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: zone,
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZoneName: "longOffset",
  }).formatToParts(at);
  const part = (type: string) => parts.find((p) => p.type === type)!.value;
  const offset = part("timeZoneName").replace("GMT", "");
  return `${localDate(at, zone)}T${part("hour")}:${part("minute")}:00${offset}`;
}

/** The first moment of today in `zone`: the first hour of the forecast. */
function startOfToday(now: Date, zone: string): Date {
  const today = localDate(now, zone);
  let at = new Date(Math.floor(now.getTime() / HOUR_MS) * HOUR_MS);
  while (localDate(new Date(at.getTime() - HOUR_MS), zone) === today) {
    at = new Date(at.getTime() - HOUR_MS);
  }
  return at;
}

/** 14 days of the recorded Open-Meteo answer, in the API's shape, as the area's forecast today. */
function forecast(area: TestArea, now: Date): ApiForecast {
  const weather = recording(
    "weather/testdata/openmeteo_forecast_response.json",
  ) as ForecastSample["weather"];
  const hourly = Object.fromEntries(
    Object.entries(weather.hourly).map(([name, values]) => [name, values.slice(0, FORECAST_HOURS)]),
  ) as ForecastSample["weather"]["hourly"];
  const recorded = sampleForecast({ ...SAMPLE, weather: { ...weather, hourly } });
  // NBM doesn't reach Canada.
  const body = area === ROGERS_PASS ? withoutModels(recorded, "NcepNbmConus") : recorded;

  const zone = zoneOf(area);
  const start = startOfToday(now, zone).getTime();
  const today = localDate(now, zone);
  const dates = body.daily.dates.map((_, day) => addDays(today, day));
  const hoursAfterMidnight = (hours: number) =>
    dates.map((_, day) => withOffset(new Date(start + day * DAY_MS + hours * HOUR_MS), zone));
  return {
    ...body,
    point: {
      ...body.point,
      ...POINTS[area.id],
      latitude: area.latitude,
      longitude: area.longitude,
      name: area.name,
      timeZone: zone,
    },
    hourly: {
      ...body.hourly,
      times: body.hourly.times.map((_, i) => withOffset(new Date(start + i * HOUR_MS), zone)),
    },
    daily: {
      ...body.daily,
      dates,
      sunrise: hoursAfterMidnight(7.5),
      sunset: hoursAfterMidnight(17),
    },
    fetchedAt: new Date(now.getTime() - HOUR_MS / 2).toISOString(),
  };
}

function probabilities(area: TestArea, now: Date) {
  const shown = forecast(area, now);
  const { times, dates, models, combined } = sampleProbabilities(shown);
  return { hourly: { times }, daily: { dates }, models, combined };
}

function avalancheForecast(area: TestArea, now: Date) {
  const zone = zoneOf(area);
  if (area === RED_MOUNTAIN_PASS) {
    return movedToNow(sampleAvalancheBody(), SAMPLE.asOf, now, zone);
  }
  const body = sampleCanadianAvalancheBody();
  const moved = movedToNow(body, "2026-12-26T18:00:00Z", now, zone);
  // Avalanche Canada names each day by its weekday.
  const weekday = (date: string) =>
    new Date(date).toLocaleDateString("en-US", { weekday: "long", timeZone: "UTC" });
  return { ...moved, danger: moved.danger.map((d) => ({ ...d, label: weekday(d.date) })) };
}

function publicReports(now: Date) {
  const day = (ago: number) => addDays(localDate(now, zoneOf(ROGERS_PASS)), -ago);
  const report = {
    region: "Selkirks",
    activities: ["skiing"],
    sawAvalanche: false,
    instability: [],
    comments: "Cold and clear.\n\nNo cracking below treeline.",
    avalanches: [],
  };
  return {
    reports: [
      { ...report, id: "1", date: day(1), distanceMiles: 1.2, title: "Tree skiing near the pass" },
      {
        ...report,
        id: "2",
        date: day(3),
        distanceMiles: 6.4,
        title: "Windy ridge",
        sawAvalanche: true,
        instability: ["whumpfing"],
        avalanches: [
          {
            size: "1",
            aspect: "W, NW",
            elevation: "belowTreeline",
            trigger: "natural",
            problem: "stormSlab",
          },
        ],
      },
    ],
    total: 2,
  };
}

function season(area: TestArea, now: Date) {
  const today = localDate(now, zoneOf(area));
  const year = Number(today.slice(0, 4));
  // The snow season ending in 2027 starts on October 1, 2026.
  const ends = Number(today.slice(5, 7)) >= 10 ? year + 1 : year;
  const day = Math.round((Date.parse(today) - Date.parse(`${ends - 1}-10-01`)) / DAY_MS);
  const days = sampleSeasonDays(ends, day);
  const normal = days[day]!.normalInches;
  const water = days[day]!.waterInches ?? normal;
  const sample = sampleSeasonBody();
  return {
    ...sample,
    ...(area === ROGERS_PASS ? BC_PARTS : {}),
    summary: {
      ...sample.summary,
      date: today,
      waterInches: water,
      normalInches: normal,
      percentOfNormal: normal > 0 ? Math.round((100 * water) / normal) : null,
      percentReason: normal > 0 ? null : "too_early",
      percentOfPeak: Math.round((100 * water) / sample.summary.usualPeak.waterInches),
    },
    season: ends,
    seasonLabel: samplePastSeason(ends, 0).label,
    days,
    pastSeasons: Array.from({ length: 10 }, (_, i) =>
      samplePastSeason(ends - 1 - i, 18 + ((i * 7) % 16)),
    ),
  };
}

/** The sample's stations or places, moved from their own point to the same spots round the area. */
function around<T extends Coordinates>(area: TestArea, items: T[]): T[] {
  return items.map((item) => ({
    ...item,
    latitude: item.latitude - SAMPLE.point.latitude + area.latitude,
    longitude: item.longitude - SAMPLE.point.longitude + area.longitude,
  }));
}

function stations(area: TestArea, now: Date) {
  const body = stationsBody();
  const { network, url } = BC_PARTS.station;
  const inCanada = area === ROGERS_PASS ? { network, url } : {};
  return movedToNow(
    {
      ...body,
      stations: around(area, body.stations).map((station) => ({ ...station, ...inCanada })),
      sources: body.sources.map((source) => ({ ...source, ...inCanada })),
    },
    "2026-12-29T15:00:00Z",
    now,
    zoneOf(area),
  );
}

type Recorded<P> = {
  features: {
    id: string | number;
    geometry: { type: string; coordinates: unknown };
    properties: P;
  }[];
};

/** Every recorded avalanche zone. avalanche.org's have their recorded danger; Canada's have none. */
function avalancheZones() {
  const us = recording("avalanche/testdata/nac_map_layer_response.json") as Recorded<{
    name: string;
    center: string;
    danger_level: number;
  }>;
  const canada = recording("avalanche/testdata/avcan_areas_response.json") as Recorded<object>;
  const feature = (
    { id, geometry }: Recorded<unknown>["features"][number],
    properties: { zone: string; center: string; danger: number | null },
  ) => ({
    type: "Feature",
    id: String(id),
    geometry: {
      type: "MultiPolygon",
      coordinates: geometry.type === "Polygon" ? [geometry.coordinates] : geometry.coordinates,
    },
    properties,
  });
  return {
    type: "FeatureCollection",
    features: [
      ...us.features.map((f) => {
        const { name: zone, center, danger_level: level } = f.properties;
        return feature(f, { zone, center, danger: level >= 1 ? level : null });
      }),
      ...canada.features.map((f) =>
        feature(f, { zone: "Canadian zone", center: "Avalanche Canada", danger: null }),
      ),
    ],
    sources: [
      { name: "avalanche.org", url: "https://avalanche.org/", status: "ok" },
      { name: "Avalanche Canada", url: "https://avalanche.ca/", status: "ok" },
    ],
  };
}

/** One row of the Areas table: the example answer in docs/features/area-glance.md. */
function glance(area: TestArea, now: Date) {
  const today = localDate(now, zoneOf(area));
  const canadian = area === ROGERS_PASS;
  const { summary, station, source } = season(area, now);
  return {
    areaId: area.id,
    elevationFeet: POINTS[area.id]!.elevation,
    weather: {
      status: "ok",
      snow: { low: 0.5, middle: 1.4, high: 3 },
      noSnow: false,
      modelsDisagree: true,
      gustMph: 34,
      next24h: { low: 1, high: 3, models: 7 },
      next3d: { low: 4, high: 9, models: 7 },
      next7d: { low: 6, high: 14, models: 5 },
      freezingToday: { lowFt: 8200, highFt: 10_400, models: 6 },
      freezingTomorrow: { lowFt: 6900, highFt: 8100, models: 6 },
    },
    avalanche: {
      status: "rated",
      level: 3,
      day: "today",
      date: today,
      dayName: "",
      center: canadian ? "Parks Canada" : "Colorado Avalanche Information Center",
      centerShortName: canadian ? "Parks Canada" : "CAIC",
      warning: false,
      today: { above: 3, near: 3, below: 2 },
      tomorrow: { above: 3, near: 2, below: null },
      problems: ["Persistent Slab", "Wind Slab"],
      issuedDate: today,
    },
    station: {
      name: station.name,
      distanceMiles: station.distanceMiles,
      date: today,
      newSnow24hInches: 4,
      depthInches: 48,
    },
    elevations: [],
    snowpack: {
      ...summary,
      stationName: station.name,
      distanceMiles: station.distanceMiles,
      source,
    },
  };
}

function aiSummary(area: TestArea, now: Date) {
  return {
    status: "ready",
    summary: "Light snow overnight. Moderate danger above treeline.",
    suggestions: {
      ride: [
        {
          title: "",
          where: "W, near treeline",
          places: [{ aspects: ["W"], bands: ["near"] }],
          reason: "No listed problem on west slopes.",
        },
      ],
      avoid: [
        {
          title: "Persistent Slab",
          where: "N to E, near and above treeline",
          places: [{ aspects: ["N", "NE", "E"], bands: ["near", "above"] }],
          reason: "Likelihood possible, size 1 to 2.",
        },
      ],
    },
    watch: ["Wind loading on ridges"],
    gaps: ["No gusts from AIFS"],
    createdAt: new Date(now.getTime() - HOUR_MS).toISOString(),
    forecastUrl: avalancheForecast(area, now).forecastUrl,
  };
}

const byPoint: Record<string, (area: TestArea, now: Date) => unknown> = {
  "/weather/forecast": forecast,
  "/weather/probabilities": probabilities,
  "/weather/discussion": (_, now) => ({
    officeId: "GJT",
    productName: SAMPLE.discussion.productName,
    issuedAt: new Date(now.getTime() - 3 * HOUR_MS).toISOString(),
    text: SAMPLE.discussion.productText,
    url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
  }),
  "/weather/town-forecast": (area, now) =>
    movedToNow(sampleTownForecastBody(), SAMPLE.asOf, now, zoneOf(area)),
  "/avalanche/forecast": avalancheForecast,
  "/avalanche/discussion": () => ({ status: "link_only" }),
  "/avalanche/reports": (_, now) => publicReports(now),
  "/snow/season": season,
  "/snow/stations": stations,
  "/places/around": (area) => ({ places: around(area, placesBody().places) }),
};

const byArea: Record<string, (area: TestArea, now: Date) => unknown> = {
  glance,
  summary: aiSummary,
  "video-summary": () => ({ video: null }),
};

/** The answer to a GET, or undefined for a route or point the tests don't open. */
export function answer(url: URL, now: Date): unknown {
  switch (url.pathname) {
    case "/me":
      return { uid: "e2e", email: "friend@example.com" };
    case "/areas":
      return {
        areas: AREAS.map((area) => ({ ...area, placeName: "", createdAt: now.toISOString() })),
      };
    case "/avalanche/zones":
      return avalancheZones();
  }
  const [, id, part = ""] = /^\/areas\/([^/]+)\/([^/]+)$/.exec(url.pathname) ?? [];
  const area = id
    ? AREAS.find((a) => a.id === id)
    : AREAS.find(
        ({ latitude, longitude }) =>
          latitude === Number(url.searchParams.get("latitude")) &&
          longitude === Number(url.searchParams.get("longitude")),
      );
  return area && (id ? byArea[part] : byPoint[url.pathname])?.(area, now);
}

/** Playwright's global setup: serves the answers on MEDI_API_URL's port until the run ends. */
export default async function start(): Promise<() => Promise<void>> {
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://stand-in");
    const body = request.method === "GET" ? answer(url, new Date()) : undefined;
    if (body === undefined) console.error(`stand-in API has no answer: ${request.method} ${url}`);
    response.writeHead(body === undefined ? 404 : 200, { "content-type": "application/json" });
    response.end(JSON.stringify(body ?? { code: "no_stand_in_answer" }));
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(STAND_IN_PORT, "127.0.0.1", resolve);
  });
  return () =>
    new Promise((resolve) => {
      server.close(() => resolve());
      // The web server keeps its connections open, and close() waits for them.
      server.closeAllConnections();
    });
}
