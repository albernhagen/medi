// For tests only: GET /history for the made-up season (MEDI-686, docs/features/mock-season.md), as the API
// answers it from the mock stack's seeded store for Red Mountain Pass and Rogers Pass, October 1 to December
// 31, 2026. The danger, problems and centers are that answer's; the parts no test reads are made up, null or
// left out.
type Problem = readonly [code: string, type: string, name: string, likelihood: string];

const WIND: Problem = ["3", "windslab", "Wind Slab", "possible"];
const STORM: Problem = ["2", "stormslab", "Storm Slab", "likely"];
const SLAB: Problem = ["4", "persistentslab", "Persistent Slab", "possible"];
const WET: Problem = ["6", "loosewet", "Loose Wet", "likely"];

/** Runs of days with the same forecast: the first and last day, the level of each band, the problems. */
const RUNS: readonly (readonly [string, string, string, ...Problem[]])[] = [
  ["10-01", "10-03", "221", WIND],
  ["10-04", "10-07", "111"],
  ["10-08", "10-10", "221", WIND],
  ["10-11", "10-14", "111"],
  ["10-15", "10-17", "221", WIND],
  ["10-18", "10-21", "111"],
  ["10-22", "10-24", "221", WIND],
  ["10-25", "10-28", "111"],
  ["10-29", "10-31", "221", WIND],
  ["11-01", "11-04", "111"],
  ["11-05", "11-07", "221", WIND],
  ["11-08", "11-11", "111"],
  ["11-12", "11-14", "221", WIND],
  ["11-15", "11-23", "111"],
  ["11-26", "12-01", "111"],
  ["12-03", "12-07", "111"],
  ["12-08", "12-08", "332", STORM, SLAB],
  ["12-09", "12-11", "443", STORM, SLAB],
  ["12-12", "12-13", "332", STORM, SLAB],
  ["12-14", "12-14", "332", WIND, SLAB],
  ["12-15", "12-16", "221", SLAB],
  ["12-17", "12-19", "332", WIND, SLAB],
  ["12-20", "12-20", "332", WET, SLAB],
  ["12-21", "12-23", "221", SLAB],
  ["12-24", "12-26", "332", WIND, SLAB],
  ["12-27", "12-30", "221", SLAB],
  ["12-31", "12-31", "332", WIND, SLAB],
];

/** Rogers Pass has no rating yet up to this day. */
const EARLY_UNTIL = "2026-11-12";
/** The last day of the season above. */
export const SAMPLE_TODAY = "2026-12-31";

const RATINGS = ["low", "moderate", "considerable", "high", "extreme"];

const CENTERS = {
  us: {
    id: "CAIC",
    name: "Colorado Avalanche Information Center",
    url: "https://avalanche.state.co.us/",
  },
  ca: { id: "parks-glacier", name: "Parks Canada", url: "https://avalanche.ca/" },
};
export type SampleCountry = keyof typeof CENTERS;

const daysOn = (date: string, days: number) =>
  new Date(Date.parse(`${date}T00:00:00Z`) + days * 86_400_000).toISOString().slice(0, 10);

export const ratedBand = (level: number) => ({ level, rating: RATINGS[level - 1]!, display: "" });
const earlyBand = { level: null, rating: "earlySeason", display: "" };

/** One day's avalanche part, or null on a day the season has none. */
function avalancheOn(date: string, country: SampleCountry) {
  const run = RUNS.find(([from, to]) => date >= `2026-${from}` && date <= `2026-${to}`);
  if (!run) return null;
  const [, , levels, ...problems] = run;
  const { id, name, url } = CENTERS[country];
  const early = country === "ca" && date <= EARLY_UNTIL;
  const [upper, middle, lower] = [...levels].map((level) =>
    early ? earlyBand : ratedBand(Number(level)),
  );
  return {
    zone: { id: `mock-${country}`, name: "Made-up zone" },
    center: { id, name },
    url,
    issuedAt: `${date}T11:00:00Z`,
    expiresAt: `${daysOn(date, 1)}T23:00:00Z`,
    danger: { upper, middle, lower },
    problems: (early ? [] : problems).map(([code, type, problem, likelihood], i) => ({
      type: country === "us" ? code : type,
      name: problem,
      rank: i + 1,
      likelihood,
      likelihoodText: null,
      size: { min: 1.5, max: 2.5 },
      locations: [{ aspect: "north", elevation: "upper" }],
    })),
    bottomLine: "<p>Made-up forecast for testing.</p>",
  };
}

export interface SampleHistoryDay {
  date: string;
  avalanche: ReturnType<typeof avalancheOn> | Record<string, unknown>;
  weather: null;
  station: null;
  hasSummary: boolean;
}

/**
 * The answer for the days asked for. `today` is the date the season's last day is read as, so a test on
 * another day gets the same story; days before the season started have nothing.
 */
export function sampleHistoryBody(
  { from, to }: { from: string; to: string },
  country: SampleCountry = "us",
  today = SAMPLE_TODAY,
) {
  const moved = Math.round((Date.parse(SAMPLE_TODAY) - Date.parse(today)) / 86_400_000);
  const days: SampleHistoryDay[] = [];
  for (let date = from; date <= to; date = daysOn(date, 1)) {
    const avalanche = avalancheOn(daysOn(date, moved), country);
    days.push({ date, avalanche, weather: null, station: null, hasSummary: avalanche !== null });
  }
  return {
    from,
    to,
    timeZone: country === "us" ? "America/Denver" : "America/Vancouver",
    stationStatus: "none",
    station: null,
    days,
  };
}
