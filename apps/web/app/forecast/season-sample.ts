// A made-up GET /snow/season answer for tests, in the shape docs/features/snowpack-normals.md gives:
// Red Mountain Pass on December 29, 2026, with the live summary's figures and invented past seasons.

const DAY_MS = 86_400_000;
const PEAK_DAY = 206; // April 25
const tenth = (n: number) => Math.round(n * 10) / 10;

/** A season's water on a day counted from October 1: up to the peak, then gone by July. */
function curve(day: number, peak: number): number {
  const share = day <= PEAK_DAY ? (day / PEAK_DAY) ** 1.13 : Math.max(0, 1 - (day - PEAK_DAY) / 60);
  return tenth(peak * share);
}

const daysIn = (season: number) =>
  Math.round((Date.UTC(season, 8, 30) - Date.UTC(season - 1, 9, 1)) / DAY_MS) + 1;
const labelOf = (season: number) => `${season - 1}-${String(season % 100).padStart(2, "0")}`;

export const SNOTEL_STATION = {
  id: "713",
  name: "Red Mountain Pass",
  network: "SNOTEL",
  elevationFeet: 11060,
  distanceMiles: 0.5,
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
};

const BC_PAGE = "https://open.canada.ca/data/en/dataset/3a34bdd1-61b2-4687-8b55-c5db5e13ff50";
/** The parts of the answer that differ for a British Columbia station. */
export const BC_PARTS = {
  station: {
    id: "2A06P",
    name: "Mount Revelstoke",
    network: "BC snow station",
    elevationFeet: 6017,
    distanceMiles: 3.5,
    url: BC_PAGE,
  },
  normal: { kind: "median", period: "all years on record", years: 32 },
  source: {
    name: "Province of British Columbia, Automated Snow Weather Stations",
    url: BC_PAGE,
    attribution:
      "Contains information licensed under the Open Government Licence - British Columbia.",
  },
};

export function sampleSeasonDays(season = 2027, through = 89) {
  return Array.from({ length: daysIn(season) }, (_, i) => ({
    date: new Date(Date.UTC(season - 1, 9, 1 + i)).toISOString().slice(0, 10),
    // December 10 (day 70) has no reading.
    waterInches: i > through || i === 70 ? null : i === 89 ? 11.8 : tenth(curve(i, 25) * 1.24),
    normalInches: i === 89 ? 9.5 : curve(i, 25),
    p10Inches: curve(i, 16),
    p90Inches: curve(i, 34),
    lowestInches: curve(i, 11),
    highestInches: curve(i, 43),
  }));
}

export function samplePastSeason(season: number, peak: number, more: Record<string, unknown> = {}) {
  return {
    season,
    label: labelOf(season),
    start: `${season - 1}-10-01`,
    waterInches: Array.from({ length: daysIn(season) }, (_, i) => curve(i, peak)),
    peakInches: peak,
    peakDate: `${season}-04-25`,
    recent: true,
    highestPeak: false,
    lowestPeak: false,
    ...more,
  };
}

/** The whole answer: 10 recent past seasons, 2025-26 first, then the highest and lowest peaks. */
export function sampleSeasonBody(change: Record<string, unknown> = {}) {
  return {
    station: SNOTEL_STATION,
    summary: {
      date: "2026-12-29",
      waterInches: 11.8,
      normalInches: 9.5,
      percentOfNormal: 124 as number | null,
      percentReason: null as string | null,
      usualPeak: { waterInches: 25, month: 4, day: 25 },
      percentOfPeak: 47,
    },
    normal: { kind: "median", period: "1991-2020", years: null },
    season: 2027,
    seasonLabel: "2026-27",
    days: sampleSeasonDays(),
    pastSeasons: [
      ...Array.from({ length: 10 }, (_, i) => samplePastSeason(2026 - i, 18 + ((i * 7) % 16))),
      samplePastSeason(1984, 43, { recent: false, highestPeak: true }),
      samplePastSeason(1981, 11, { recent: false, lowestPeak: true }),
    ],
    units: { water: "in", elevation: "ft", distance: "mi" },
    source: { name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/", attribution: "" },
    fetchedAt: "2026-12-30T16:00:00Z",
    ...change,
  };
}
