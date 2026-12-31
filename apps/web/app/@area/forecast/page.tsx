// The area header for /forecast: the live point's name and when its data was fetched. The root
// layout can't read the query string, so this slot does, and shares the page's API answers.
import { AreaHeader } from "../../shell/area-header";
import { shellArea } from "../../shell/app-shell";
import {
  areaIdInput,
  chosenElevationFor,
  linkNameInput,
  loadForecast,
  loadSavedName,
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
  // The same name as the page's heading: a saved area's own name, the link's, or the place.
  const saved = await loadSavedName(input.latitude, input.longitude, areaIdInput(params));
  return <AreaHeader area={shellArea(state.forecast, saved ?? linkNameInput(params))} />;
}
