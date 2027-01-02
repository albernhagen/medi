// A made-up GET /avalanche/map answer for the tests (MEDI-695), in the API's shape.
import type { MapAvalanche } from "./avalanche-layer";
import type { MapFieldReport, MapFieldReports } from "./field-reports";

/** One avalanche as the layer has it. */
export const avalanche = (change: Partial<MapAvalanche> = {}): MapAvalanche => ({
  id: "r1.1",
  source: "caic",
  url: "https://avalanche.state.co.us/invented/1",
  date: "2026-12-24",
  latitude: 39.12,
  longitude: -106.34,
  size: 2.5,
  trigger: "person",
  aspects: ["N", "NE"],
  elevations: ["nearTreeline"],
  problem: "stormSlab",
  text: "Cracked above us.\nNobody caught.",
  ...change,
});

export const MAP_SOURCES = [
  {
    id: "avcan",
    name: "Avalanche Canada Mountain Information Network",
    url: "https://avalanche.ca/min",
    status: "ok" as const,
    collectedAt: "2026-12-31T17:50:00Z",
  },
  {
    id: "caic",
    name: "Colorado Avalanche Information Center",
    url: "https://avalanche.state.co.us",
    status: "ok" as const,
    collectedAt: "2026-12-31T17:45:00Z",
  },
];

/** An answer with these avalanches one by one. */
export const mapBody = (avalanches: object[] = [avalanche()], change: object = {}) => ({
  grouped: false,
  avalanches: avalanches.map((a) => ({ reportId: "r1", type: "slab", ...a })),
  groups: [] as object[],
  summary: {
    avalanches: avalanches.length,
    largestSize: 2.5,
    personTriggered: 1,
    rose: [{ aspect: "N", elevation: "nearTreeline", count: avalanches.length }],
    months: [{ month: 12, count: avalanches.length }],
  },
  sources: MAP_SOURCES,
  ...change,
});

/** One field report as the map has it (MEDI-813). */
export const fieldReport = (change: Partial<MapFieldReport> = {}): MapFieldReport => ({
  id: "report-7",
  source: "caic",
  url: "https://avalanche.state.co.us/invented/report-7",
  date: "2026-12-26",
  latitude: 39.13,
  longitude: -107.6,
  approximateLocation: false,
  cracking: false,
  collapsing: false,
  noSigns: false,
  sawAvalanche: false,
  text: "Skied the trees.\nFelt solid.",
  ...change,
});

/** An answer's field reports, one by one. */
export const fieldReports = (reports: MapFieldReport[] = [fieldReport()]): MapFieldReports => ({
  grouped: false,
  count: reports.length,
  reports,
  groups: [],
});

/** An answer with too many to list. */
export const groupedBody = () => ({
  ...mapBody([]),
  grouped: true,
  groups: [
    { latitude: 39.1, longitude: -106.3, count: 1204, largestSize: 3 },
    { latitude: 40.4, longitude: -105.6, count: 32, largestSize: null },
  ],
  summary: {
    avalanches: 1236,
    largestSize: 3,
    personTriggered: 400,
    rose: [
      { aspect: "N", elevation: "aboveTreeline", count: 800 },
      { aspect: "E", elevation: "nearTreeline", count: 190 },
      { aspect: "unknown", elevation: "unknown", count: 246 },
    ],
    months: [
      { month: 1, count: 1000 },
      { month: 3, count: 200 },
      { month: 12, count: 36 },
    ],
  },
});
