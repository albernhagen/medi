// The area page's address and its sub nav's rules (MEDI-706): which view an address opens, the links
// between views, where an old link to a section goes, and when the bar is pinned. No React and no
// browser: area-nav.tsx reads the page and passes it in.
import { AREA_VIEWS, OLD_VIEW_NAMES, sectionNamed, type AreaView } from "./page-sections";

export const VIEW_PARAM = "view";
/** The day chosen on the snow stake, such as "2026-02-20", so it carries from view to view. */
export const DAY_PARAM = "day";

type Params = Record<string, string | string[] | undefined>;

/** The view a parameter names, by its name now or an old one, or null when it names none. */
export function viewNamed(value: string | null | undefined): AreaView | null {
  if (value && Object.hasOwn(OLD_VIEW_NAMES, value)) return OLD_VIEW_NAMES[value]!;
  return AREA_VIEWS.find((view) => view === value) ?? null;
}

/** The address's query as text: the first value of each parameter, in order. */
export function queryText(params: Params): string {
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(params)) {
    const first = Array.isArray(value) ? value[0] : value;
    if (first !== undefined) query.set(name, first);
  }
  return query.toString();
}

/** The day the address names when the forecast has it, or null. */
export function chooseDay(asked: string | null, dates: readonly string[]): string | null {
  return asked !== null && dates.includes(asked) ? asked : null;
}

/**
 * This page's address with some parameters changed (null removes one) and every other one kept. A
 * view's old name becomes its name now.
 */
export function forecastHref(
  query: string,
  changes: Record<string, string | null>,
  section: string | null = null,
): string {
  const params = new URLSearchParams(query);
  for (const [name, value] of Object.entries(changes)) {
    if (value === null) params.delete(name);
    else params.set(name, value);
  }
  const view = viewNamed(params.get(VIEW_PARAM));
  if (view) params.set(VIEW_PARAM, view);
  return `/forecast?${params}${section ? `#${section}` : ""}`;
}

/** The link to a view, and to one of its sections: everything else in the address stays. */
export function viewHref(query: string, view: AreaView, section: string | null = null): string {
  return forecastHref(query, { [VIEW_PARAM]: view }, section);
}

/**
 * The view an address's #section needs, or null when the page already shows it, the id is no
 * section's, or this point doesn't have that view. A link without a view (the daily email's, or an
 * old bookmark) opens the section's home; one that names a view showing the section stays there.
 * `tabs` may hold a view the point turns out not to have. The server then shows Overview for an
 * address that names it, and the page stays there, so it never loops.
 */
export function viewForSection(
  hash: string,
  asked: string | null,
  shown: AreaView,
  tabs: readonly AreaView[],
): AreaView | null {
  const section = sectionNamed(hash.replace(/^#/, ""));
  if (!section || section.view === shown || !tabs.includes(section.view)) return null;
  if (viewNamed(asked) === section.view) return null;
  if (viewNamed(asked) === shown && section.alsoIn?.includes(shown)) return null;
  return section.view;
}

/** What the browser says of the sub nav and the hourly charts' stake row, in px from the top. */
export interface BarPlaces {
  /** Where the bar sits in the page's flow. */
  mark: number;
  height: number;
  /** Where a pinned bar sticks: 0, or the notch's height. */
  stick: number;
  /** The stake row's edges, or null in a view without the charts. */
  row: { top: number; bottom: number } | null;
}

/**
 * Only one bar is pinned at a time. The stake row pushes the sub nav up and out as it arrives;
 * while it is pinned the sub nav is not; once the charts have scrolled past, the sub nav is back.
 */
export function placeBar({ mark, height, stick, row }: BarPlaces): {
  pinned: boolean;
  /** How far to move the pinned bar up, in px: 0 or less. */
  shift: number;
} {
  // Half a pixel of slack: browsers place a stuck element at fractions of a pixel.
  if (mark >= stick - 0.5) return { pinned: false, shift: 0 };
  if (!row || row.bottom <= stick || row.top >= stick + height) return { pinned: true, shift: 0 };
  if (row.top <= stick + 0.5) return { pinned: false, shift: 0 };
  return { pinned: true, shift: row.top - stick - height };
}

/** Which edges of a sideways-scrolling row have more past them. */
export function cutEdges(box: { scrollLeft: number; clientWidth: number; scrollWidth: number }): {
  start: boolean;
  end: boolean;
} {
  return {
    start: box.scrollLeft > 1,
    end: box.scrollLeft + box.clientWidth < box.scrollWidth - 1,
  };
}

/** The scroll position that puts a link in the middle of its row. The browser clamps it. */
export function centred(link: { left: number; width: number }, boxWidth: number): number {
  return Math.max(0, link.left + link.width / 2 - boxWidth / 2);
}
