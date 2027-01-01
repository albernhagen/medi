// Which views a point has (MEDI-706). A view none of whose sections exist here gets no tab.
import { viewNamed } from "./area-view";
import { showsAvalanche } from "./avalanche-forecast";
import { discussionShown, type ForecastState } from "./forecast";
import { asksAccuracy } from "./forecast-accuracy";
import type { AreaView } from "./page-sections";

/** A view with a tab. `has` is a promise while only a slow answer can say if the point has it. */
export interface AreaTab {
  view: AreaView;
  has: true | Promise<boolean>;
}

/** The answers that say whether the point has the forecasters' views; null when it can't have one. */
export interface SlowViews {
  discussion: Promise<boolean> | null;
  tomer: Promise<boolean> | null;
}

/** Whether the point is a US one with a forecast, whose Discussion view always has something. */
const alwaysDiscussed = (state: ForecastState) => discussionShown(state, null) !== "none";

/** An answer that failed says nothing about the view, so it gets no tab. */
const late = (has: Promise<boolean>) => has.catch(() => false);

/**
 * The point's views, in the sub nav's order; none when the address has no point. While the weather
 * forecast is failing, the avalanche forecast, the forecasters' words and the
 * maps still have theirs (MEDI-757, MEDI-811).
 */
export function areaTabs(state: ForecastState, accuracyOn: boolean, slow: SlowViews): AreaTab[] {
  if (state.status === "form") return [];
  const ready = state.status === "ready";
  const discussion = alwaysDiscussed(state) || (slow.discussion && late(slow.discussion));
  const tomer = slow.tomer && late(slow.tomer);
  const tabs: AreaTab[] = [{ view: "overview", has: true }];
  if (ready) tabs.push({ view: "charts", has: true });
  if (showsAvalanche(state)) tabs.push({ view: "avalanche", has: true });
  if (discussion) tabs.push({ view: "discussion", has: discussion });
  if (tomer) tabs.push({ view: "tomer", has: tomer });
  if (ready) tabs.push({ view: "snowpack", has: true });
  // Medi has avalanche zones, and so a map, for the same points: the US and Canada.
  if (showsAvalanche(state)) tabs.push({ view: "maps", has: true });
  if (accuracyOn && asksAccuracy(state)) tabs.push({ view: "history", has: true });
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
