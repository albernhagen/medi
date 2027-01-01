// Domain for the forecast page's Sources section (MEDI-425): a link to the exact page each source
// the page used for this point came from, so a reader can check Medi against the original. Pure
// functions only: no React, no fetch, no clock. Every href passes httpsUrl first, and every link's
// text names where it goes ("National Weather Service GJT forecast discussion, forecast.weather.gov").
import { httpsUrl } from "../../lib/https-url";
import { zoneName, type AvalancheResult } from "./avalanche-forecast";
import { CAIC_URL, type CaicDiscussionResult } from "./caic-discussion";
import {
  modelInfos,
  type ApiForecast,
  type DiscussionResult,
  type ForecastState,
} from "./forecast";
import type { AccuracyResult } from "./forecast-accuracy";
import { stationName } from "./measured-depth";
import { nearbyStationName, type NearbyStationsResult } from "./nearby";
import { seasonStationName, type SnowSeasonResult } from "./season-snowpack";
import { townShown, type TownForecastResult } from "./town-forecast";

export interface SourceLink {
  /** Names the destination and its site: "ECMWF IFS model, open-meteo.com". */
  text: string;
  /** Always https. */
  url: string;
}

/** The site a link goes to, as its text names it: the host without "www.". */
export function siteOf(url: string): string {
  return new URL(url).hostname.replace(/^www\./, "");
}

/** A link whose text is the label and the site, or null when the URL isn't https. */
export function sourceLink(label: string, url: unknown): SourceLink | null {
  const checked = httpsUrl(url);
  if (!checked || label.trim() === "") return null;
  return { text: `${label}, ${siteOf(checked)}`, url: checked };
}

/** The links that passed, each URL once. */
function kept(links: (SourceLink | null)[]): SourceLink[] {
  const seen = new Set<string>();
  const out: SourceLink[] = [];
  for (const link of links) {
    if (!link || seen.has(link.url)) continue;
    seen.add(link.url);
    out.push(link);
  }
  return out;
}

// --- Weather models, the point's forecast and its elevation, from the forecast itself ---

/** Open-Meteo's documentation page for each model Medi knows, by model key. */
const MODEL_PAGES = {
  nbm: "https://open-meteo.com/en/docs/gfs-api",
  ecmwf: "https://open-meteo.com/en/docs/ecmwf-api",
  aifs: "https://open-meteo.com/en/docs/ecmwf-api",
  gfs: "https://open-meteo.com/en/docs/gfs-api",
  aigfs: "https://open-meteo.com/en/docs/gfs-api",
  gem: "https://open-meteo.com/en/docs/gem-api",
  icon: "https://open-meteo.com/en/docs/dwd-api",
  rrfs: "https://open-meteo.com/en/docs/gfs-api",
  other: "https://open-meteo.com/en/docs",
} as const;

export const USGS_ELEVATION_URL = "https://apps.nationalmap.gov/epqs/";
export const OPEN_METEO_ELEVATION_URL = "https://open-meteo.com/en/docs/elevation-api";

/** Open-Meteo's own forecast page, opened at this point. */
export function openMeteoPointUrl(latitude: number, longitude: number): string | null {
  if (!Number.isFinite(latitude) || !Number.isFinite(longitude)) return null;
  const query = new URLSearchParams({ latitude: String(latitude), longitude: String(longitude) });
  return `https://open-meteo.com/en/docs?${query.toString()}`;
}

/** The National Weather Service's forecast page for this point. */
export function nwsPointUrl(latitude: number, longitude: number): string | null {
  if (!Number.isFinite(latitude) || !Number.isFinite(longitude)) return null;
  const query = new URLSearchParams({ lat: String(latitude), lon: String(longitude) });
  return `https://forecast.weather.gov/MapClick.php?${query.toString()}`;
}

export interface ForecastSourceLinks {
  /** Each model the page shows, to its Open-Meteo page, in the API's order. */
  models: SourceLink[];
  /** Open-Meteo's own forecast for this latitude and longitude. */
  openMeteoPoint: SourceLink | null;
  /** Where the point's elevation came from. */
  elevation: SourceLink | null;
  /** Outside forecasters whose region holds the point, under "More forecasts". */
  more: SourceLink[];
}

/** The forecast's own sources. `more` is the configured outside forecasters to pick from. */
export function forecastSourceLinks(
  forecast: ApiForecast,
  more: readonly OutsideForecaster[],
): ForecastSourceLinks {
  const { point } = forecast;
  // Two models can share a page (GFS and NBM): each model still gets its own link, by name.
  const models = modelInfos(forecast)
    .map((m) => sourceLink(`${m.name} model`, MODEL_PAGES[m.key]))
    .filter((l): l is SourceLink => l !== null);
  return {
    models,
    openMeteoPoint: sourceLink(
      "Open-Meteo's forecast for this point",
      openMeteoPointUrl(point.latitude, point.longitude),
    ),
    elevation:
      point.elevationSource === "open-meteo"
        ? sourceLink("Open-Meteo elevation model", OPEN_METEO_ELEVATION_URL)
        : sourceLink("USGS Elevation Point Query Service", USGS_ELEVATION_URL),
    more: moreForecasts(more, point),
  };
}

// --- Outside forecasters ("More forecasts") ---

export type ForecasterRegion =
  /** Degrees; south below north and west below east (no box crosses the date line). */
  | { kind: "box"; south: number; west: number; north: number; east: number }
  /** Full state or province names, as the forecast's point names them ("Colorado"). */
  | { kind: "states"; countryCode: string; states: readonly string[] };

export interface OutsideForecaster {
  /** Names the destination: "Chris Tomer's mountain weather videos". */
  name: string;
  url: string;
  region: ForecasterRegion;
}

interface RegionPoint {
  latitude: number;
  longitude: number;
  state: string;
  countryCode: string;
}

export function inRegion(region: ForecasterRegion, point: RegionPoint): boolean {
  switch (region.kind) {
    case "box":
      return (
        point.latitude >= region.south &&
        point.latitude <= region.north &&
        point.longitude >= region.west &&
        point.longitude <= region.east
      );
    case "states": {
      if (point.countryCode.toLowerCase() !== region.countryCode.toLowerCase()) return false;
      const state = point.state.trim().toLowerCase();
      return state !== "" && region.states.some((s) => s.toLowerCase() === state);
    }
  }
}

/** The outside forecasters whose region holds the point, as links; a non-https one is left out. */
export function moreForecasts(
  list: readonly OutsideForecaster[],
  point: RegionPoint,
): SourceLink[] {
  return kept(list.filter((f) => inRegion(f.region, point)).map((f) => sourceLink(f.name, f.url)));
}

// --- The streamed sources, each from its own API answer ---

/** The weather office's discussion, and its point forecast page, when the page shows the text. */
export function discussionLinks(
  state: ForecastState,
  result: DiscussionResult | null,
): SourceLink[] {
  if (!result?.ok) return [];
  const { discussion } = result;
  const point = state.status === "ready" ? state.forecast.point : null;
  return kept([
    sourceLink(
      `National Weather Service ${discussion.officeId} forecast discussion`,
      discussion.url,
    ),
    point
      ? sourceLink(
          "National Weather Service forecast for this point",
          nwsPointUrl(point.latitude, point.longitude),
        )
      : null,
  ]);
}

/** The center's forecast for this zone, then the center's home page, when there is a forecast. */
export function avalancheLinks(result: AvalancheResult | null): SourceLink[] {
  if (!result?.ok) return [];
  const { forecast } = result;
  const { center, forecastUrl } = forecast;
  // A zone name that only repeats the center's id ("CAIC zone") is left out, as elsewhere on the page.
  const zone = zoneName(forecast);
  return kept([
    sourceLink(
      zone ? `${center.name} forecast for ${zone}` : `${center.name} forecast`,
      forecastUrl,
    ),
    sourceLink(`${center.name} home page`, center.url),
  ]);
}

/** What the Maps view's snow is drawn from (MEDI-811). Its stations credit themselves under the map. */
export const SNOW_MAP_LINKS = kept([
  sourceLink("NOAA's daily snow analysis", "https://www.nohrsc.noaa.gov/nsa/"),
]);

/** CAIC's Regional Discussion, for a point whose avalanche forecast is CAIC's. */
export function caicLinks(result: CaicDiscussionResult | null): SourceLink[] {
  if (result === null) return [];
  return kept([sourceLink("CAIC Regional Discussion", CAIC_URL)]);
}

/** Environment Canada's page for the town the page quotes, and Avalanche Canada's mountain forecast. */
export function townLinks(result: TownForecastResult | null): SourceLink[] {
  if (!result?.ok) return [];
  const shown = townShown(result);
  const mwf = result.townForecast.mountainWeatherForecast;
  return kept([
    shown?.kind === "town"
      ? sourceLink(`Environment Canada forecast for ${shown.town.name}`, shown.town.url)
      : null,
    mwf ? sourceLink(mwf.name, mwf.url) : null,
  ]);
}

/** Each measured snow station's own page: the station table's, then the accuracy table's. */
export function stationLinks(
  nearby: NearbyStationsResult | null,
  accuracy: AccuracyResult | null,
): SourceLink[] {
  const scored = accuracy?.ok ? accuracy.accuracy.station : null;
  return kept([
    ...(nearby?.ok
      ? nearby.stations.map((s) =>
          // British Columbia's stations share one page: the province's dataset.
          s.network === "SNOTEL"
            ? sourceLink(`${nearbyStationName(s)} station`, s.url)
            : sourceLink("British Columbia's snow stations", s.url),
        )
      : []),
    scored
      ? sourceLink(
          scored.network === "BC snow station"
            ? `${scored.name} BC snow station`
            : `${stationName(scored.name)} station`,
          scored.url,
        )
      : null,
  ]);
}

/** The season snowpack's data source, then the station's own page when it has one. */
export function seasonLinks(result: SnowSeasonResult | null): SourceLink[] {
  if (!result?.ok) return [];
  const { source, station } = result.season;
  return kept([
    sourceLink(source.name, source.url),
    sourceLink(`${seasonStationName(station)} page`, station.url),
  ]);
}

/** The statement the season's data licence asks to show with it, or "" when it asks for none. */
export function seasonCredit(result: SnowSeasonResult | null): string {
  return result?.ok ? result.season.source.attribution : "";
}
