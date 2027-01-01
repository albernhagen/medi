// Which views a point has (MEDI-706). A view none of whose sections exist here gets no tab.
import { viewNamed } from "./area-view";
import { showsAvalanche } from "./avalanche-forecast";
import { discussionShown, type ForecastState } from "./forecast";
import type { AreaView } from "./page-sections";

/** A view with a tab. `has` is a promise while only a slow answer can say if the point has it. */
export interface AreaTab {
  view: AreaView;
  has: true | Promise<boolean>;
}

/** What says whether the point has the forecasters' views. */
export interface Forecasters {
  /** The answer that says so for the Discussion view; null when it can't have one. */
  discussion: Promise<boolean> | null;
  /**
   * Whether the point is a saved area. Its Tomer tab (MEDI-907) and its History tab, which has the notes on
   * the models (MEDI-429), never wait for an answer or go away.
   */
  savedArea: boolean;
}

/** Whether the point is a US one with a forecast, whose Discussion view always has something. */
const alwaysDiscussed = (state: ForecastState) => discussionShown(state, null) !== "none";

/** An answer that failed says nothing about the view, so it gets no tab. */
const late = (has: Promise<boolean>) => has.catch(() => false);

/**
 * The point's views, in the sub nav's order; none when the address has no point. While the weather
 * forecast is failing, the avalanche forecast, the forecasters' words and the map still have theirs (MEDI-757).
 */
export function areaTabs(
  state: ForecastState,
  { discussion: answer, savedArea }: Forecasters,
): AreaTab[] {
  if (state.status === "form") return [];
  const ready = state.status === "ready";
  const discussion = alwaysDiscussed(state) || (answer && late(answer));
  const tabs: AreaTab[] = [{ view: "overview", has: true }];
  if (ready) tabs.push({ view: "charts", has: true });
  if (showsAvalanche(state)) tabs.push({ view: "avalanche", has: true });
  if (discussion) tabs.push({ view: "discussion", has: discussion });
  // A point that can't show an avalanche forecast is one Medi doesn't cover.
  const savedHere = savedArea && showsAvalanche(state);
  if (savedHere) tabs.push({ view: "tomer", has: true });
  if (ready) tabs.push({ view: "snowpack", has: true });
  // It needs only the point, so it shows while the weather forecast is failing too (MEDI-811).
  if (showsAvalanche(state)) tabs.push({ view: "maps", has: true });
  // Its days are on the point's own calendar, and the forecast says the time zone (MEDI-701). A saved
  // area's notes on the models need no forecast (MEDI-429).
  if (ready || savedHere) tabs.push({ view: "history", has: true });
  return tabs;
}

/**
 * The view to show: the one asked for when this point has it, else Overview. It waits only for the
 * answer about the view asked for, and gives the tabs back with that one settled.
 */
export async function openView(
  asked: string | null,
  tabs: readonly AreaTab[],
): Promise<{ shown: AreaView; tabs: AreaTab[] }> {
  const view = viewNamed(asked) ?? "overview";
  const has = (await tabs.find((tab) => tab.view === view)?.has) ?? false;
  return {
    shown: has ? view : "overview",
    tabs: tabs.flatMap((tab) => (tab.view !== view ? [tab] : has ? [{ view, has }] : [])),
  };
}
