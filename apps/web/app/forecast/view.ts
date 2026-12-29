// Builds everything the live forecast page shows from the API's answer (MEDI-88). No React and no
// clock: the page passes `now`. Times are written in the point's own time zone.

import {
  firstHours,
  hoursOn,
  isStale,
  listWords,
  modelInfos,
  shadingText,
  summarize,
  toHourly,
  toSnowDays,
  discussionSections,
  type ApiDiscussion,
  type ApiForecast,
} from "./forecast";
import type { DiscussionView } from "./discussion";
import { NAMED_KEYS } from "./stake";
import { daysSpan, snowMathParagraphs, SNOW_MATH_TITLE } from "./snow-math";

/**
 * Days the snow field draws. design.md sets one time axis over five days; at 360 px that is about
 * 65 px a day, which keeps the day ranges and midnight lines readable.
 */
export const FIELD_DAYS = 5;
/**
 * Days the snow by model table shows: a week above 700 px. At 700 px and narrower the last two
 * columns are hidden by CSS, so five days of "12.3"-wide cells and a model name column fit in
 * 328 px without scrolling sideways. Sixteen days, all the API returns, fit at no width the table
 * gets, even in its desktop column.
 */
export const TABLE_DAYS = 7;
export const PHONE_TABLE_DAYS = 5;

/** The zone if the runtime knows it, else UTC, so an odd value from the API can't break the page. */
export function knownZone(zone: string): string {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone });
    return zone;
  } catch {
    return "UTC";
  }
}

/** "Thu, Feb 19, 4:30 PM MST", in the given zone so the server's own zone can't change it. */
export function formatTime(iso: string, zone: string): string {
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZone: knownZone(zone),
    timeZoneName: "short",
  }).format(new Date(iso));
}

const degrees = new Intl.NumberFormat("en-US", { maximumFractionDigits: 5 });

/** "39.11539, -107.6584". */
export function coordinatesText(point: ApiForecast["point"]): string {
  return `${degrees.format(point.latitude)}, ${degrees.format(point.longitude)}`;
}

/** The place name the API found, or the coordinates when it found none. */
export function placeName(point: ApiForecast["point"]): string {
  return point.name || coordinatesText(point);
}

/** When the data was fetched, in the point's zone; null when the API didn't say. */
export function fetchedTime(forecast: ApiForecast): { iso: string; text: string } | null {
  const iso = forecast.fetchedAt;
  return iso ? { iso, text: formatTime(iso, forecast.point.timeZone) } : null;
}

export function buildForecastView(forecast: ApiForecast, now: Date) {
  const { point } = forecast;
  const zone = knownZone(point.timeZone);
  const all = toHourly(forecast);
  const days = toSnowDays(forecast, all);
  const fieldDays = days.slice(0, FIELD_DAYS);
  const hourly = firstHours(
    all,
    hoursOn(
      all.times,
      fieldDays.map((d) => d.date),
    ),
  );
  const tableDays = days.slice(0, TABLE_DAYS);
  const tableHours = hoursOn(
    all.times,
    tableDays.map((d) => d.date),
  );
  const models = modelInfos(forecast);
  const names = models.map((m) => m.name);
  const coordinates = coordinatesText(point);
  const name = placeName(point);
  const region = [point.county, point.state, point.country]
    .filter((part) => part !== "" && part !== name)
    .join(", ");
  const fetched = fetchedTime(forecast);
  return {
    name,
    region,
    coordinates,
    elevationFeet: Math.round(point.elevation).toLocaleString("en-US"),
    /** The elevation is Open-Meteo's 90 m model, not USGS: the page says "about" and why. */
    elevationApproximate: point.elevationSource === "open-meteo",
    timeZone: zone,
    hasData: models.length > 0 && hourly.times.length > 0,
    summary: summarize(fieldDays),
    hourly,
    fieldDays,
    tableDays,
    /** "How snow is worked out", for the hours of the table's days (MEDI-327). */
    snowMath: {
      title: SNOW_MATH_TITLE,
      paragraphs: snowMathParagraphs(
        all.snowRatio.slice(0, tableHours),
        all.snowRatioSource.slice(0, tableHours),
        daysSpan(tableDays.length),
        models.some((m) => m.key === "nbm"),
      ),
    },
    /** The named models that came back, for the key; the rest only count towards the shading. */
    named: NAMED_KEYS.flatMap((key) => models.filter((m) => m.key === key)),
    shading: shadingText(names),
    modelList: listWords(names),
    /** GEM came back: the sources say where its first hours come from (MEDI-74). */
    hasGem: models.some((m) => m.key === "gem"),
    /** NBM came back: the sources say its snow ratio sets the others' snow in cold storms (MEDI-273). */
    hasNbm: models.some((m) => m.key === "nbm"),
    fetched,
    stale: isStale(forecast.fetchedAt, now),
    source: forecast.source,
  };
}

export type ForecastView = ReturnType<typeof buildForecastView>;

/** The discussion as the page shows it: its sections, and the issue time in the point's zone. */
export function buildDiscussionView(discussion: ApiDiscussion, zone: string): DiscussionView {
  return {
    office: discussion.officeId,
    issued: formatTime(discussion.issuedAt, zone),
    url: discussion.url,
    sections: discussionSections(discussion.text),
  };
}
