// Which views a point has (MEDI-706). A view none of whose sections exist here gets no tab.
import { asksAvalanche } from "./avalanche-forecast";
import type { ForecastState } from "./forecast";
import { asksAccuracy } from "./forecast-accuracy";
import type { AreaView } from "./page-sections";

/**
 * The point's views, in the sub nav's order; none when the address has no point. While the weather
 * forecast is failing, the weather office's words and the avalanche forecast still have theirs.
 */
export function areaTabs(state: ForecastState, accuracyOn: boolean): AreaView[] {
  if (state.status === "form") return [];
  const tabs: AreaView[] = ["overview"];
  if (state.status === "ready" || state.failure !== "not_covered") tabs.push("weather");
  if (asksAvalanche(state)) tabs.push("avalanche");
  if (state.status === "ready") tabs.push("snowpack");
  if (accuracyOn && asksAccuracy(state)) tabs.push("history");
  return tabs;
}
