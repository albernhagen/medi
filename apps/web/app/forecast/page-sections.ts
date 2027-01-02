// The area page's eight views and which view each of its sections is in (MEDI-706, MEDI-757). The page is
// one address, /forecast, and its `view` parameter picks the view. A new section adds an entry here,
// with its id on the section's element; the types refuse an entry with no view.

/** The views, in the order the sub nav lists them. The first is the one an area opens on. */
export const AREA_VIEWS = [
  "overview",
  "charts",
  "avalanche",
  "discussion",
  "tomer",
  "snowpack",
  "maps",
  "history",
] as const;
export type AreaView = (typeof AREA_VIEWS)[number];

export const VIEW_LABELS: Record<AreaView, string> = {
  overview: "Overview",
  charts: "Charts",
  avalanche: "Avalanche",
  discussion: "Discussion",
  tomer: "Tomer",
  snowpack: "Snowpack",
  maps: "Maps",
  history: "History",
};

/** Views that had another name, so a shared link still opens them (MEDI-757). */
export const OLD_VIEW_NAMES: Readonly<Record<string, AreaView>> = { weather: "charts" };

export interface PageSection {
  /** The id on the section's element, which a link's #id names. */
  id: string;
  /** The section's home: where a link to its id with no `view` opens. */
  view: AreaView;
  /** Other views that show it too. */
  alsoIn?: readonly AreaView[];
}

/** Every section of the page, in each view's own order. */
export const PAGE_SECTIONS = [
  { id: "snow", view: "overview" },
  { id: "days", view: "overview" },
  // Only for a saved area with two or three elevations (MEDI-653).
  { id: "by-elevation", view: "charts" },
  { id: "hourly", view: "charts" },
  { id: "by-model", view: "charts" },
  // Overview has only each warning's name and how long it runs, with a link here (MEDI-707).
  { id: "alerts", view: "avalanche" },
  // On Overview this is the short summary in overview-view.tsx.
  { id: "avalanche", view: "avalanche", alsoIn: ["overview"] },
  { id: "avalanche-text", view: "avalanche" },
  // What was reported near the point: avalanches and field reports (MEDI-693, MEDI-764).
  { id: "recent-avalanches", view: "avalanche" },
  // For a Canadian point this is the town forecast.
  { id: "discussion", view: "discussion" },
  { id: "video-summary", view: "tomer" },
  { id: "season-snowpack", view: "snowpack" },
  { id: "nearby", view: "snowpack" },
  { id: "maps", view: "maps" },
  // The map itself. It was the small map in Snowpack, so an old link to it opens Maps (MEDI-811).
  { id: "nearby-map", view: "maps" },
  // The danger and the problems of past days (MEDI-701).
  { id: "history", view: "history" },
  { id: "forecast-accuracy", view: "history" },
  // Only for a saved area (MEDI-429).
  { id: "model-notes", view: "history" },
] as const satisfies readonly PageSection[];

export type SectionId = (typeof PAGE_SECTIONS)[number]["id"];

const SECTIONS: readonly PageSection[] = PAGE_SECTIONS;

/** The section with this id, or undefined for anything else an address may name. */
export function sectionNamed(id: string): PageSection | undefined {
  return SECTIONS.find((section) => section.id === id);
}

/** Whether a view shows a section. */
export function showsSection(view: AreaView, id: SectionId): boolean {
  const section = sectionNamed(id);
  return section?.view === view || (section?.alsoIn?.includes(view) ?? false);
}
