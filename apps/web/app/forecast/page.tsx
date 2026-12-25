import type { Metadata } from "next";
import { DiscussionSlot } from "./discussion";
import { ForecastScreen } from "./forecast-screen";
import { loadDiscussion, loadForecast, pointInput, type SearchParams } from "./load";

export const metadata: Metadata = {
  title: "Forecast | Medi",
  description: "Every weather model's snow forecast for a point you enter, from Open-Meteo.",
};

// The point comes from the address (/forecast?latitude=..&longitude=..), so every request renders
// on the server from the API's answer. The browser never calls the API (ADR-0032). The discussion
// is asked for before the forecast is awaited, so both calls run at once, and it streams into its
// own section: a slow or failed discussion never holds up or hides the forecast.
export default async function ForecastPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const input = pointInput(await searchParams);
  const discussion = loadDiscussion(input.latitude, input.longitude);
  const state = await loadForecast(input.latitude, input.longitude);
  return (
    <ForecastScreen
      state={state}
      now={new Date()}
      discussion={<DiscussionSlot state={state} discussion={discussion} />}
    />
  );
}
