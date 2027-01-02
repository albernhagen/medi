// What the browser tests' stand-in API answers, apart from its server (stand-in-api.mjs) so
// answers.test.mjs can put every answer through the web app's own API client. It knows two places:
// Red Mountain Pass in Colorado and Rogers Pass in British Columbia, one file each in fixtures/.
// Their dates move to today when served. The bigger answers come from the Go API's test data.
import { Buffer } from "node:buffer";
import { readFileSync } from "node:fs";
import { URL } from "node:url";
import { crc32, deflateSync } from "node:zlib";
import { sampleHistoryBody } from "../app/forecast/history-sample.ts";
import { BC_PARTS, sampleSeasonBody, sampleSeasonDays } from "../app/forecast/season-sample.ts";
import { addDays, forecastAnswer, probabilitiesAnswer, todayIn } from "./recorded-weather.mjs";

const readJson = (path) => JSON.parse(readFileSync(new URL(path, import.meta.url), "utf8"));
const testData = (path) => readJson(`../../api/internal/${path}`);

const PLACES = ["red-mountain-pass", "rogers-pass"].map((id) => readJson(`fixtures/${id}.json`));

const DAY = /^\d{4}-\d{2}-\d{2}$/;
const INSTANT = /^\d{4}-\d{2}-\d{2}T[\d:.]+Z$/;
const daysFrom = (from, to) => Math.round((Date.parse(to) - Date.parse(from)) / 86_400_000);

/**
 * A recorded answer as if it had been recorded now. An instant ("…Z") moves by the time since the
 * recording, so what was current then is current now at any hour; a bare date moves by whole days.
 */
export function movedToNow(value, { recordedAt, timeZone }, now) {
  const days = daysFrom(todayIn(timeZone, new Date(recordedAt)), todayIn(timeZone, now));
  const later = now.getTime() - Date.parse(recordedAt);
  const move = (item) => {
    if (typeof item === "string") {
      if (DAY.test(item)) return addDays(item, days);
      return INSTANT.test(item) ? new Date(Date.parse(item) + later).toISOString() : item;
    }
    if (Array.isArray(item)) return item.map(move);
    if (item === null || typeof item !== "object") return item;
    return Object.fromEntries(Object.entries(item).map(([key, inner]) => [key, move(inner)]));
  };
  return move(value);
}

/** GET /snow/season: the unit tests' made-up season, read up to today. */
function seasonAnswer({ timeZone, point }, now) {
  const date = todayIn(timeZone, now);
  const [year, month] = date.split("-").map(Number);
  const season = month >= 10 ? year + 1 : year;
  const through = daysFrom(`${season - 1}-10-01`, date);
  const days = sampleSeasonDays(season, through);
  const normalInches = days[through].normalInches;
  const waterInches = days[through].waterInches ?? normalInches;
  const usualPeak = { waterInches: 25, month: 4, day: 25 };
  return sampleSeasonBody({
    season,
    seasonLabel: `${season - 1}-${String(season % 100).padStart(2, "0")}`,
    days,
    summary: {
      date,
      waterInches,
      normalInches,
      percentOfNormal: normalInches >= 1 ? Math.round((100 * waterInches) / normalInches) : null,
      percentReason: normalInches >= 1 ? null : "too_early",
      usualPeak,
      percentOfPeak: Math.round((100 * waterInches) / usualPeak.waterInches),
    },
    ...(point.countryCode === "ca" ? BC_PARTS : {}),
  });
}

/** GET /history: the unit tests' made-up season, as if today were its last day. */
function historyAnswer({ timeZone, point }, now, query) {
  const days = { from: query.get("from"), to: query.get("to") };
  return sampleHistoryBody(days, point.countryCode, todayIn(timeZone, now));
}

/** GET /weather/discussion: a real one from the Grand Junction office, issued 3 hours ago. */
function discussionAnswer(now) {
  const { productText } = testData("weather/testdata/nws_afd_response.json");
  return {
    officeId: "GJT",
    officeName: "Grand Junction",
    productName: "Area Forecast Discussion",
    issuedAt: new Date(now.getTime() - 3 * 60 * 60 * 1000).toISOString(),
    text: productText,
    url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
  };
}

const RATINGS = ["low", "moderate", "considerable", "high", "extreme"];

/** Built once: the recordings are over a megabyte. */
let zones;

/** GET /avalanche/zones: both countries' recorded zones, each with its recorded danger. */
function zonesAnswer() {
  if (zones) return zones;
  const feature = (id, geometry, properties) => ({
    type: "Feature",
    id: String(id),
    geometry: {
      type: "MultiPolygon",
      coordinates: geometry.type === "Polygon" ? [geometry.coordinates] : geometry.coordinates,
    },
    properties,
  });
  const us = testData("avalanche/testdata/nac_map_layer_response.json").features.map((zone) => {
    const { name, center, danger_level: level } = zone.properties;
    return feature(zone.id, zone.geometry, {
      zone: name,
      center,
      danger: level >= 1 && level <= 5 ? level : null,
    });
  });
  const products = testData("avalanche/testdata/avcan_products_response.json");
  const ca = testData("avalanche/testdata/avcan_areas_response.json").features.map((area) => {
    const product = products.find((item) => item.area.id === area.id);
    const today = Object.values(product?.report.dangerRatings[0]?.ratings ?? {});
    const levels = today.map(({ rating }) => RATINGS.indexOf(rating.value) + 1);
    return feature(area.id, area.geometry, {
      zone: product?.report.title ?? "",
      center: "Avalanche Canada",
      danger: Math.max(0, ...levels) || null,
    });
  });
  zones = {
    type: "FeatureCollection",
    features: [...us, ...ca],
    sources: [
      { name: "avalanche.org", url: "https://avalanche.org/", status: "ok" },
      { name: "Avalanche Canada", url: "https://avalanche.ca/", status: "ok" },
    ],
  };
  return zones;
}

/** GET /areas/alert-choices: the API's defaults, and more of them for the second place. */
function alertChoicesAnswer() {
  const off = { email: false, phone: false };
  const phone = { email: false, phone: true };
  const choices = {
    daily: { email: true, phone: false },
    danger: { ...phone, level: 4 },
    avalancheWarning: phone,
    newForecast: off,
    snow: { ...off, inches: 6 },
    weatherWarning: off,
  };
  const more = {
    ...choices,
    snow: { email: true, phone: true, inches: 12 },
    weatherWarning: phone,
  };
  return {
    areas: PLACES.map(({ area }, i) => ({ areaId: area.id, choices: i === 0 ? choices : more })),
  };
}

/** A token that starts with this has a list long enough to scroll: each place four times over. */
const MANY_AREAS = "many-areas";
const manyAreas = () =>
  [1, 2, 3, 4].flatMap((n) =>
    PLACES.map(({ area }) =>
      n === 1 ? area : { ...area, id: `${area.id}-${n}`, name: `${area.name} ${n}` },
    ),
  );

/** A token that starts with this has no areas yet. */
const NO_AREAS = "no-areas";
/** The same, and the official places don't load. */
const NO_LIST = "no-areas-no-list";

/** For a token that starts with this, a place search reads only the official places. */
const NO_MAP_SEARCH = "no-map-search";

/** Built once. */
let official;

/**
 * GET /places/official: the API's own list (MEDI-845). Its file has one field a line and no nested
 * values but the list of other names, so it needs no YAML reader.
 */
function officialAnswer() {
  if (official) return official;
  const file = new URL("../../api/internal/officialplaces/places.yaml", import.meta.url);
  const unquoted = (text) => text.trim().replace(/^"(.*)"$/, "$1");
  const valueOf = (text) => {
    if (text.startsWith("[")) return text.slice(1, -1).split(",").map(unquoted).filter(Boolean);
    return /^-?[\d.]+$/.test(text) ? Number(text) : unquoted(text);
  };
  const places = readFileSync(file, "utf8")
    .split(/^- /m)
    .slice(1)
    .map((entry) =>
      Object.fromEntries(
        [...entry.matchAll(/^ *(\w+): (.+)$/gm)].map(([, key, text]) => [key, valueOf(text)]),
      ),
    );
  official = { places };
  return official;
}

/**
 * GET /places/search (MEDI-844): up to 5 official places whose name holds the text, then 3 made-up
 * map results. The API's own matching is tested in Go.
 */
function searchAnswer(query, token) {
  const typed = (query.get("q") ?? "").toLowerCase();
  const found = officialAnswer()
    .places.filter(({ name }) => name.toLowerCase().includes(typed))
    .slice(0, 5)
    .map(({ id, name, kind, region, state, latitude, longitude }) => ({
      ...{ name, kind, region: `${region}, ${state}, United States`, latitude, longitude },
      ...{ official: true, placeId: id },
    }));
  if (token.startsWith(NO_MAP_SEARCH)) return { places: found, mapUnavailable: true };
  const region = "San Juan County, Colorado, United States";
  const onMap = ["Trailhead", "Road", "Campground"].map((word, i) => ({
    ...{ name: `${query.get("q")} ${word}`, kind: i === 0 ? "trailhead" : "other", region },
    ...{ latitude: 37.9 + i / 100, longitude: -107.7, official: false },
  }));
  return { places: [...found, ...onMap], mapUnavailable: false };
}

/** An account whose token starts with this reads Medi in metric. */
const METRIC = "metric";

/** The routes that answer the same for every place, by path. */
const COMMON = {
  "/me": (token) => ({
    uid: "browser-test",
    email: "friend@example.com",
    owner: false,
    units: token.startsWith(METRIC) ? "metric" : "imperial",
  }),
  "/areas": (token) => ({
    areas: token.startsWith(MANY_AREAS) ? manyAreas() : PLACES.map((place) => place.area),
  }),
  "/areas/alert-choices": () => alertChoicesAnswer(),
  "/avalanche/zones": () => zonesAnswer(),
  "/places/official": () => officialAnswer(),
  // Shaped like a key, and nobody's: the browser tests make no real sign-up.
  "/push/key": () => ({ publicKey: "A".repeat(87) }),
  "/push/devices": () => ({ devices: [] }),
};

/** The weather at the elevation asked for, else at the place's own. */
const forecastFor = ({ point }, now, query) =>
  forecastAnswer(point, now, Number(query.get("elevationFeet") ?? point.elevation));

/** Made-up avalanches round both places: days ago, point, and what the map's card shows. */
const AVALANCHES = [
  { ago: 1, at: [37.94, -107.66], size: 2.5, trigger: "person", problem: "persistentSlab" },
  { ago: 1, at: [37.94, -107.66], size: 1.5, trigger: "person", problem: "stormSlab" },
  { ago: 2, at: [37.82, -107.82], size: 3, trigger: "natural", problem: "windSlab" },
  { ago: 3, at: [37.74, -107.62], size: 2, trigger: "explosive", problem: "stormSlab" },
  { ago: 5, at: [38.05, -107.9], size: null, trigger: "unknown", problem: "" },
  { ago: 12, at: [37.98, -107.5], size: 4, trigger: "natural", problem: "persistentSlab" },
  { ago: 20, at: [51.33, -117.56], size: 2, trigger: "natural", problem: "stormSlab" },
].map(({ ago, at: [latitude, longitude], ...facts }, i) => ({
  ago,
  ...facts,
  id: `report-${i}.1`,
  source: "caic",
  reportId: `report-${i}`,
  url: `https://avalanche.state.co.us/invented/${i}`,
  latitude,
  longitude,
  type: "slab",
  aspects: [["N"], ["N", "NE"], ["E"]][i % 3],
  elevations: [["aboveTreeline"], ["nearTreeline"]][i % 2],
  text: "Made-up report: cracked <b>wide</b> on the third turn.\nNobody caught.",
}));

/** Made-up field reports of the same source (MEDI-813). The first tells of the first avalanche. */
const FIELD_REPORTS = [
  { ago: 1, at: [37.94, -107.66], of: "report-0", cracking: true, sawAvalanche: true },
  { ago: 2, at: [37.87, -107.64], cracking: true, collapsing: true },
  { ago: 3, at: [37.97, -107.76], noSigns: true },
  { ago: 4, at: [37.85, -107.76], approximateLocation: true },
  { ago: 4, at: [37.85, -107.76], approximateLocation: true, collapsing: true },
  { ago: 15, at: [37.9, -107.58] },
].map(({ ago, of, at: [latitude, longitude], ...facts }, i) => ({
  ago,
  of,
  report: {
    ...{ cracking: false, collapsing: false, noSigns: false },
    ...{ sawAvalanche: false, approximateLocation: false },
    ...facts,
    id: `report-field-${i}`,
    source: "caic",
    url: `https://avalanche.state.co.us/invented/field-${i}`,
    latitude,
    longitude,
    text: "Made-up field report: dug a <b>pit</b> at the trees.\nTurned back at noon.",
  },
}));

const MAP_SOURCES = [
  ["avcan", "Avalanche Canada Mountain Information Network", "https://avalanche.ca/min"],
  ["caic", "Colorado Avalanche Information Center", "https://avalanche.state.co.us"],
];

/** GET /avalanche/map: each avalanche for a range within a season, and groups for more than one. */
function avalancheMapAnswer(now, query) {
  const edge = (name) => Number(query.get(name));
  const today = now.toISOString().slice(0, 10);
  const wanted = (name, has) => !query.has(name) || has(query.get(name));
  const found = AVALANCHES.map(({ ago, ...avalanche }) => ({
    ...avalanche,
    date: addDays(today, -ago),
  })).filter(
    ({ latitude, longitude, date, size, trigger, aspects, elevations }) =>
      longitude >= edge("west") &&
      longitude <= edge("east") &&
      latitude >= edge("south") &&
      latitude <= edge("north") &&
      date >= query.get("from") &&
      date <= query.get("to") &&
      wanted("size", (least) => size !== null && size >= Number(least)) &&
      wanted("trigger", (one) => trigger === one) &&
      wanted("aspect", (one) => aspects.includes(one)) &&
      wanted("elevation", (one) => elevations.includes(one)) &&
      wanted("month", (one) => Number(date.slice(5, 7)) === Number(one)),
  );
  const include = query.get("include");
  const inView = FIELD_REPORTS.map(({ ago, of, report }) => ({
    of,
    report: { ...report, date: addDays(today, -ago) },
  })).filter(
    ({ report: { latitude, longitude, date } }) =>
      longitude >= edge("west") &&
      longitude <= edge("east") &&
      latitude >= edge("south") &&
      latitude <= edge("north") &&
      date >= query.get("from") &&
      date <= query.get("to"),
  );
  if (include === "onlyReports") found.length = 0;
  const own = (avalanche) => inView.find(({ of }) => of === avalanche.reportId)?.report;
  const alone = inView.filter(({ of }) => !found.some(({ reportId }) => reportId === of));
  const fieldReports = {
    ...{ grouped: false, count: alone.length, groups: [] },
    reports: alone.map(({ report }) => report),
  };
  // As if each had happened a few hundred times since 2010, until the map is close.
  const grouped = query.get("from") === "2010-10-01" && edge("east") - edge("west") > 2;
  const times = grouped ? 307 : 1;
  const count = (items) =>
    Object.entries(Object.groupBy(items, String)).map(([key, all]) => [key, all.length * times]);
  const cells = found.flatMap(({ aspects, elevations }) =>
    aspects.flatMap((aspect) => elevations.map((elevation) => `${aspect} ${elevation}`)),
  );
  const sizes = found.flatMap(({ size }) => size ?? []);
  return {
    grouped,
    avalanches: grouped
      ? []
      : found.map((a) => (include && own(a) ? { ...a, fieldReport: own(a) } : a)),
    ...(include ? { fieldReports } : {}),
    groups: grouped
      ? found.map(({ latitude, longitude, size }) => {
          return { latitude, longitude, count: times, largestSize: size };
        })
      : [],
    summary: {
      avalanches: found.length * times,
      largestSize: sizes.length > 0 ? Math.max(...sizes) : null,
      personTriggered: found.filter(({ trigger }) => trigger === "person").length * times,
      rose: count(cells).map(([cell, n]) => {
        const [aspect, elevation] = cell.split(" ");
        return { aspect, elevation, count: n };
      }),
      months: count(found.map(({ date }) => Number(date.slice(5, 7)))).map(([month, n]) => {
        return { month: Number(month), count: n };
      }),
    },
    sources: MAP_SOURCES.map(([id, name, url]) => {
      return { id, name, url, status: "ok", collectedAt: now.toISOString() };
    }),
  };
}

/** For this token NOAA has no data anywhere, as north of about 54 degrees. */
const NO_SNOW_DATA = "no-snow-data";

/** GET /snow/map/point, at any place: NOAA's analysis for 12:00 UTC of the last day it can be out for. */
function snowPointAnswer(now, token) {
  const at = new Date(now.getTime() - 18 * 60 * 60 * 1000);
  const validAt = `${at.toISOString().slice(0, 10)}T12:00:00Z`;
  const none = token === NO_SNOW_DATA;
  return {
    depthInches: none ? null : 34.25,
    waterInches: none ? null : 11.73,
    depthValidAt: validAt,
    waterValidAt: validAt,
    units: { snow: "in" },
    source: {
      name: "NOAA National Weather Service, National Operational Hydrologic Remote Sensing Center",
      url: "https://www.nohrsc.noaa.gov/nsa/",
    },
  };
}

/** GET /snow/stations/map: the same stations as the table's. */
function mapStationsAnswer(place, now) {
  return movedToNow(place.answers["/snow/stations"], place, now);
}

/** Some of NOAA's own colours, and none. */
const SNOW_COLOURS = {
  depth: [null, [102, 193, 196], [99, 169, 203], [80, 121, 200], [60, 63, 194], [87, 32, 195]],
  water: [null, [95, 126, 181], [68, 72, 171], [70, 44, 167], [80, 20, 144], [135, 34, 164]],
};

function pngPart(name, data) {
  const body = Buffer.concat([Buffer.from(name), data]);
  const [length, check] = [Buffer.alloc(4), Buffer.alloc(4)];
  length.writeUInt32BE(data.length);
  check.writeUInt32BE(crc32(body));
  return Buffer.concat([length, body, check]);
}

/** One picture by layer: made-up snow in squares of 4 pixels, about 1 km at zoom 7. */
const pictures = new Map();

/** GET /snow/map/{layer}/{z}/{x}/{y}: a real PNG of the API's size. */
function snowPicture(layer) {
  const made = pictures.get(layer);
  if (made) return made;
  const side = 1024;
  const rows = Buffer.alloc(side * (side * 4 + 1));
  for (let y = 0; y < side; y++) {
    for (let x = 0; x < side; x++) {
      const [across, down] = [x >> 2, y >> 2];
      const height = Math.sin(across / 5) + Math.cos(down / 4) + Math.sin((across + down) / 9);
      const colour = SNOW_COLOURS[layer][Math.min(5, Math.max(0, Math.round(height + 2.5)))];
      if (colour) rows.set([...colour, 255], y * (side * 4 + 1) + 1 + x * 4);
    }
  }
  const head = Buffer.alloc(13);
  head.writeUInt32BE(side, 0);
  head.writeUInt32BE(side, 4);
  head.set([8, 6], 8);
  const png = Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    pngPart("IHDR", head),
    pngPart("IDAT", deflateSync(rows)),
    pngPart("IEND", Buffer.alloc(0)),
  ]);
  pictures.set(layer, png);
  return png;
}

/** The routes worked out for one place; its fixture file holds the others. */
const FOR_PLACE = {
  "/weather/forecast": forecastFor,
  "/weather/probabilities": (...asked) => probabilitiesAnswer(forecastFor(...asked)),
  "/weather/discussion": (place, now) =>
    place.point.countryCode === "us" ? discussionAnswer(now) : undefined,
  "/snow/season": (place, now) => seasonAnswer(place, now),
  "/snow/stations/map": (place, now) => mapStationsAnswer(place, now),
  "/history": historyAnswer,
};

/** The place a request is about, by its area id or its point, and the route it asks for. */
function placeAndRoute(path, query) {
  const [, id, part] = /^\/areas\/([^/]+)\/([^/]+)$/.exec(path) ?? [];
  // A repeated area of the long list ("…-2") answers as the place it repeats.
  const named = id?.replace(/-[234]$/, "");
  if (id) return { place: PLACES.find(({ area }) => area.id === named), route: `/areas/${part}` };
  const place = PLACES.find(
    ({ area }) =>
      String(area.latitude) === query.get("latitude") &&
      String(area.longitude) === query.get("longitude"),
  );
  return { place, route: path };
}

/** A fixture's key: its route, with the days for the one route that takes them. */
const fixtureKey = (route, query) =>
  query?.has("days") ? `${route}?days=${query.get("days")}` : route;

/** The status and body for one GET. Like the real API, every route but /health needs a token. */
export function answerFor({ path, query, token }, now = new Date()) {
  if (path === "/health") return { status: 200, body: { status: "ok" } };
  if (!token) return { status: 401, body: { error: "sign in first", code: "unauthenticated" } };
  if (path === "/avalanche/map") return { status: 200, body: avalancheMapAnswer(now, query) };
  if (path === "/areas" && token.startsWith(NO_AREAS)) return { status: 200, body: { areas: [] } };
  if (path === "/places/official" && token.startsWith(NO_LIST)) {
    return { status: 503, body: { error: "try again", code: "unavailable" } };
  }
  if (path === "/snow/map/point") return { status: 200, body: snowPointAnswer(now, token) };
  const [, snowLayer] = /^\/snow\/map\/(depth|water)\/[4-7]\/\d+\/\d+$/.exec(path) ?? [];
  if (snowLayer) {
    return {
      status: 200,
      body: snowPicture(snowLayer),
      headers: { "content-type": "image/png" },
    };
  }
  if (path === "/places/search") return { status: 200, body: searchAnswer(query, token) };
  if (Object.hasOwn(COMMON, path)) return { status: 200, body: COMMON[path](token) };
  const { place, route } = placeAndRoute(path, query);
  const body =
    place &&
    (Object.hasOwn(FOR_PLACE, route)
      ? FOR_PLACE[route](place, now, query)
      : movedToNow(place.answers[fixtureKey(route, query)], place, now));
  if (body === undefined) return { status: 404, body: { error: "no answer", code: "no_answer" } };
  return { status: 200, body };
}
