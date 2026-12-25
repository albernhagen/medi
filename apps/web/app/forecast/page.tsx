import type { Metadata } from "next";
import { ForecastScreen } from "./forecast-screen";
import { loadForecast, pointInput, type SearchParams } from "./load";

export const metadata: Metadata = {
  title: "Forecast | Medi",
  description: "Every weather model's snow forecast for a point you enter, from Open-Meteo.",
};

// The point comes from the address (/forecast?latitude=..&longitude=..), so every request renders
// on the server from the API's answer. The browser never calls the API (ADR-0032).
export default async function ForecastPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const input = pointInput(await searchParams);
  const state = await loadForecast(input.latitude, input.longitude);
  return <ForecastScreen state={state} now={new Date()} />;
}
