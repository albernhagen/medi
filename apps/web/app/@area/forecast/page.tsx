// The area header for /forecast: the live point's name and when its data was fetched. The root
// layout can't read the query string, so this slot does, and shares the page's API answer.
import { AreaHeader } from "../../shell/area-header";
import { shellArea } from "../../shell/app-shell";
import { loadForecast, pointInput, type SearchParams } from "../../forecast/load";

export default async function ForecastArea({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const input = pointInput(await searchParams);
  const state = await loadForecast(input.latitude, input.longitude);
  return state.status === "ready" ? <AreaHeader area={shellArea(state.forecast)} /> : null;
}
