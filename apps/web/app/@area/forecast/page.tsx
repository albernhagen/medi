// The area header for /forecast: when the live point's data was fetched. The root
// layout can't read the query string, so this slot does, and shares the page's API answers.
import { AreaHeader } from "../../shell/area-header";
import { shellArea } from "../../shell/app-shell";
import {
  chosenElevationFor,
  loadForecast,
  pointInput,
  type SearchParams,
} from "../../forecast/load";

export default async function ForecastArea({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const params = await searchParams;
  const input = pointInput(params);
  const elevation = await chosenElevationFor(params);
  const state = await loadForecast(input.latitude, input.longitude, elevation);
  if (state.status !== "ready") return null;
  return <AreaHeader area={shellArea(state.forecast)} />;
}
