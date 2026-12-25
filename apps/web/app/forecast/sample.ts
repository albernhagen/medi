// Builds everything the mock screen shows from the committed sample file. The sample is trimmed
// from the Grand Mesa 2026-02-19 responses in apps/api/internal/*/testdata (see
// docs/features/forecast-mock.md). It is bundled with the page: nothing is fetched.

import {
  discussionSections,
  metersToFeet,
  plainParagraphs,
  plainText,
  isCurrent,
  summarize,
  toDangerRows,
  toHourly,
  toProblems,
  toSnowDays,
  tomorrowText,
  type AvalancheSample,
  type OpenMeteoSample,
} from "./forecast";
import sampleJson from "./sample-forecast.json";

export interface ForecastSample {
  point: { name: string; latitude: number; longitude: number; elevationFeet: number };
  /** The moment the sample stands for. Expiry is judged against it, not today's clock. */
  asOf: string;
  weather: OpenMeteoSample;
  avalanche: AvalancheSample;
  discussion: {
    issuingOffice: string;
    issuanceTime: string;
    productName: string;
    /** The whole discussion, exactly as the office sent it. */
    productText: string;
  };
}

export const AI_PLACEHOLDER =
  "AI summary placeholder: this is not a real summary. A Claude summary of conditions will go here in a later milestone.";

export const SAMPLE = sampleJson as unknown as ForecastSample;

const TIME_FORMAT = new Intl.DateTimeFormat("en-US", {
  weekday: "short",
  month: "short",
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
  timeZone: "America/Denver",
  timeZoneName: "short",
});

/** "Thu, Feb 19, 4:30 PM MST", always in Colorado time so the server's zone can't change it. */
export function formatTime(iso: string): string {
  return TIME_FORMAT.format(new Date(iso));
}

export function buildForecastView(sample: ForecastSample) {
  const hourly = toHourly(sample.weather);
  const days = toSnowDays(hourly);
  const office = sample.discussion.issuingOffice.replace(/^K/, "");
  return {
    point: sample.point,
    forecastElevationFeet: Math.round(metersToFeet(sample.weather.elevation)),
    summary: summarize(days),
    hourly,
    days,
    avalanche: {
      current: isCurrent(sample.avalanche, new Date(sample.asOf)),
      center: sample.avalanche.avalanche_center,
      zone: sample.avalanche.zone,
      published: formatTime(sample.avalanche.published_time),
      expires: formatTime(sample.avalanche.expires_time),
      bottomLine: plainText(sample.avalanche.bottom_line),
      author: sample.avalanche.author,
      discussion: plainParagraphs(sample.avalanche.hazard_discussion),
      danger: toDangerRows(sample.avalanche),
      tomorrow: tomorrowText(sample.avalanche),
      problems: toProblems(sample.avalanche),
    },
    discussion: {
      office,
      productName: sample.discussion.productName,
      issued: formatTime(sample.discussion.issuanceTime),
      sections: discussionSections(sample.discussion.productText),
      url: `https://forecast.weather.gov/product.php?site=${office}&issuedby=${office}&product=AFD`,
    },
  };
}

export type ForecastView = ReturnType<typeof buildForecastView>;
