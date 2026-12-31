// Builds everything the live forecast page shows from the API's answer (MEDI-88). No React and no
// clock: the page passes `now`. Times are written in the point's own time zone.

import {
  firstHours,
  hoursOn,
  isStale,
  listWords,
  modelInfos,
  toHourly,
  toSnowDays,
  discussionSections,
  type ApiDiscussion,
  type ApiForecast,
} from "./forecast";
import { sunTimes, toDayCards } from "./day-strip";
import type { DiscussionView } from "./discussion";
import { daysSpan, snowMathParagraphs, terrainMathParagraphs, SNOW_MATH_TITLE } from "./snow-math";
import { forecastTotals } from "./terrain-adjustment";
import { rightNowReadings } from "./right-now";
import { stormHeadline } from "./storm";
import { nightSpans } from "./hour-by-hour";
import { forecastLight } from "./light";
import { forecastSourceLinks } from "./sources";
import { MORE_FORECASTS } from "./sources-more-forecasts";

/**
 * The most days the hourly charts can show: the reader picks 3, 7 or 14 of them (MEDI-301), and
 * the page sends all 14 so a new choice needs no new request.
 */
export const FIELD_DAYS = 14;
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

/**
 * The page's heading: the name the point was given, which is a saved area's own (MEDI-280) or else
 * the link's (MEDI-488). Without one, the first part of the place name, before its first comma, so a
 * long geocoded name doesn't fill the screen. With no place name it is the coordinates, whole.
 */
export function headingName(point: ApiForecast["point"], givenName: string | null = null): string {
  if (givenName) return givenName;
  const name = point.name.trim();
  if (!name) return coordinatesText(point);
  return name.split(",")[0]!.trim() || name;
}

/**
 * The full place the API found, said once: the place name's parts, then its county, state and
 * country unless the name already has them. The coordinates when it found nothing.
 */
export function fullAddress(point: ApiForecast["point"]): string {
  const parts: string[] = [];
  for (const part of [...point.name.split(","), point.county, point.state, point.country]) {
    const text = part.trim();
    if (text && !parts.some((p) => p.toLowerCase() === text.toLowerCase())) parts.push(text);
  }
  return parts.length ? parts.join(", ") : coordinatesText(point);
}

/** "Mesa County, Colorado": the county and the state or province, as far as they are known. */
export function countyAndState(point: ApiForecast["point"]): string {
  return [point.county, point.state]
    .map((part) => part.trim())
    .filter(Boolean)
    .join(", ");
}

/** When the data was fetched, in the point's zone; null when the API didn't say. */
export function fetchedTime(forecast: ApiForecast): { iso: string; text: string } | null {
  const iso = forecast.fetchedAt;
  return iso ? { iso, text: formatTime(iso, forecast.point.timeZone) } : null;
}

/**
 * Everything the live page shows. `givenName` is the saved area's name or the link's, else null
 * (see headingName).
 */
export function buildForecastView(
  forecast: ApiForecast,
  now: Date,
  givenName: string | null = null,
) {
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
  const light = forecastLight(forecast);
  const totals = forecastTotals(forecast, tableDays);
  const models = modelInfos(forecast);
  // The sources name the models in consensus, the ones the shading and the middle use.
  const names = models.filter((m) => m.inConsensus).map((m) => m.name);
  const coordinates = coordinatesText(point);
  const name = headingName(point, givenName);
  const fetched = fetchedTime(forecast);
  return {
    name,
    /** The place, in full, for Manage and the footer. */
    address: fullAddress(point),
    /** The quiet line's place. */
    place: countyAndState(point),
    coordinates,
    elevationFeet: Math.round(point.elevation).toLocaleString("en-US"),
    /** The point's elevation in feet, for the freezing level chart's dashed line (MEDI-303). */
    elevation: point.elevation,
    /** The elevation is Open-Meteo's 90 m model, not USGS: the page says "about" and why. */
    elevationApproximate: point.elevationSource === "open-meteo",
    timeZone: zone,
    hasData: models.length > 0 && hourly.times.length > 0,
    /**
     * The next storm over the next 14 days, from every hour the API sent (MEDI-297): the headline,
     * the detail sentence, and the quiet line about smaller snow before it and the storm after.
     */
    storm: stormHeadline(all, point.elevation, now),
    /** The 14-day strip (MEDI-298): its cards, and today's sunrise and sunset. */
    dayCards: toDayCards(forecast),
    sunTimes: sunTimes(forecast, now, zone),
    /** The weather's "Right now" readings (MEDI-299): only those with a value for this hour. */
    rightNow: rightNowReadings(forecast, now),
    hourly,
    fieldDays,
    /** Night on the charts: each sunset to the next sunrise, in hours from the first (MEDI-301). */
    nights: nightSpans(hourly.times, forecast.daily.sunrise, forecast.daily.sunset),
    /** Bluebird to Socked in for each hour and date of the charts (MEDI-661). */
    light: {
      hours: light.hours.slice(0, hourly.times.length),
      days: light.days.slice(0, FIELD_DAYS),
    },
    tableDays,
    /** The table's days added up, raw and adjusted for terrain (MEDI-358); null with no day total. */
    totals,
    /**
     * "How snow is worked out", for the hours of the table's days (MEDI-327), then how the adjusted
     * total comes from the raw one (MEDI-358).
     */
    snowMath: {
      title: SNOW_MATH_TITLE,
      paragraphs: [
        ...snowMathParagraphs(
          all.snowRatio.slice(0, tableHours),
          all.snowRatioSource.slice(0, tableHours),
          daysSpan(tableDays.length),
          models.some((m) => m.key === "nbm"),
        ),
        ...terrainMathParagraphs(totals?.adjustment ?? null),
      ],
    },
    modelList: listWords(names),
    /** GEM came back: the sources say where its first hours come from (MEDI-74). */
    hasGem: models.some((m) => m.key === "gem"),
    /** NBM came back: the sources say its snow ratio sets the others' snow in cold storms (MEDI-273). */
    hasNbm: models.some((m) => m.key === "nbm"),
    fetched,
    stale: isStale(forecast.fetchedAt, now),
    source: forecast.source,
    /** The Sources section's links to each model, the point's pages and More forecasts (MEDI-425). */
    sourceLinks: forecastSourceLinks(forecast, MORE_FORECASTS),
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
