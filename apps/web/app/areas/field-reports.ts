// The field reports' rules on an area's Maps view (MEDI-813), apart from React, MapLibre and the network: what
// people wrote from the mountains, also when nothing slid. They come with the avalanches from the API's
// GET /avalanche/map (docs/features/avalanche-activity.md, On a map), so the request is in avalanche-layer.ts.
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { distance, type UnitSystem } from "../../lib/units";
import { countText, type AvalancheMapResult, type MapGroup } from "./avalanche-layer";

/** One field report, as the map and its card show it. */
export interface MapFieldReport extends Coordinates {
  id: string;
  /** The id of its source. */
  source: string;
  /** The original, or its source's page when the report has no address of its own. */
  url: string;
  /** YYYY-MM-DD. */
  date: string;
  /** The source moved the place on purpose. */
  approximateLocation: boolean;
  /** The signs of instability it noted; `noSigns` when the observer looked for both and saw neither. */
  cracking: boolean;
  collapsing: boolean;
  noSigns: boolean;
  sawAvalanche: boolean;
  /** The first lines of a stranger's words: shown as plain text, never as HTML. */
  text: string;
}

/** The field reports of one cell of the API's grid. */
export interface MapReportGroup extends MapGroup {
  /** How many of them noted cracking or collapsing. */
  unstable: number;
}

export interface MapFieldReports {
  /** There are more than 500, so they are in `groups` and not in `reports`. */
  grouped: boolean;
  count: number;
  /** Newest first. */
  reports: MapFieldReport[];
  groups: MapReportGroup[];
}

/** Whether it noted cracking or collapsing, and so gets the second mark. */
export const isUnstable = ({ cracking, collapsing }: MapFieldReport): boolean =>
  cracking || collapsing;

/** The key's two marks, and the words for each. */
export const REPORT_KEY = [
  { unstable: false, words: "Field report" },
  { unstable: true, words: "Field report noting cracking or collapsing" },
] as const;

/** What it says about signs of instability. */
export function signsText(report: MapFieldReport): string {
  if (report.cracking && report.collapsing) return "Cracking and collapsing";
  if (report.cracking) return "Cracking";
  if (report.collapsing) return "Collapsing";
  return report.noSigns ? "No cracking or collapsing" : "Not reported";
}

const EARTH_RADIUS_MILES = 3958.8;

/** The great-circle distance between two points. */
export function milesBetween(a: Coordinates, b: Coordinates): number {
  const rad = Math.PI / 180;
  const half = (from: number, to: number) => Math.sin(((to - from) * rad) / 2) ** 2;
  const part =
    half(a.latitude, b.latitude) +
    Math.cos(a.latitude * rad) * Math.cos(b.latitude * rad) * half(a.longitude, b.longitude);
  return 2 * EARTH_RADIUS_MILES * Math.asin(Math.min(1, Math.sqrt(part)));
}

/** The area the map is about, which a report's distance is from. */
export interface MapArea extends Coordinates {
  name: string;
}

/** The card's facts, each with its name. What wasn't reported says so. */
export function reportFacts(
  report: MapFieldReport,
  area: MapArea | undefined,
  system: UnitSystem,
): { name: string; value: string }[] {
  return [
    ...(area
      ? [
          {
            name: "Distance",
            value: `${report.approximateLocation ? "About " : ""}${distance(milesBetween(area, report), system)} from ${area.name}`,
          },
        ]
      : []),
    { name: "Signs of instability", value: signsText(report) },
    ...(report.sawAvalanche ? [{ name: "Avalanche", value: "Saw one" }] : []),
  ];
}

export const APPROXIMATE = "Location approximate: the source hides the exact place.";

/** "12 field reports in this view this season, 3 of them noting cracking or collapsing." */
export function reportsSentence(found: MapFieldReports, when: string): string {
  const { grouped, count, reports, groups } = found;
  const unstable = grouped
    ? groups.reduce((sum, group) => sum + group.unstable, 0)
    : reports.filter(isUnstable).length;
  const noting =
    unstable === 0
      ? ""
      : count === 1
        ? ", noting cracking or collapsing"
        : `, ${countText(unstable)} of them noting cracking or collapsing`;
  return `${countText(count)} ${count === 1 ? "field report" : "field reports"} in this view ${when}${noting}.`;
}

export const REPORT_GROUPS =
  "Each numbered diamond counts those around it, and a dark one holds at least one noting cracking or collapsing. Zoom in, or press one, to see them one by one.";
export const ON_THE_AVALANCHE =
  "A report with an avalanche on the map is on that avalanche's card and isn't counted here.";
export const NO_REPORTS =
  "No field reports here in this range. Few people report in some places, so this does not mean the snow was stable.";
export const REPORTS_LOADING = "Loading the field reports.";
export const REPORTS_UNAVAILABLE = "Medi couldn't load the field reports.";
export const REPORTS_TOO_WIDE = "Zoom in to see field reports: the map shows too large an area.";
export const REPORTS_NEED_BASE_MAP = "Field reports need the background map, which couldn't load.";

/** What stands in place of an answer that didn't come. */
export const reportsFailure = (result: Exclude<AvalancheMapResult, { ok: true }>): string =>
  "failure" in result ? tooManyRequestsText(result.retryAfterSeconds) : REPORTS_UNAVAILABLE;
