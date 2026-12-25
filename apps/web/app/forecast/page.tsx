import type { Metadata } from "next";
import { Suspense } from "react";
import { AvalancheDetailsSlot, AvalancheSlot } from "./avalanche";
import { asksAvalanche } from "./avalanche-forecast";
import { DiscussionSlot } from "./discussion";
import { ForecastScreen } from "./forecast-screen";
import {
  loadAvalanche,
  loadDiscussion,
  loadForecast,
  loadProbabilities,
  loadTownForecast,
  pointInput,
  SignInOnExpiry,
  type SearchParams,
} from "./load";
import { AlertsSlot, TownForecastSlot, TownSourceSlot } from "./town";
import { isCanadian } from "./town-forecast";
import { knownZone } from "./view";

export const metadata: Metadata = {
  title: "Forecast | Medi",
  description: "Every weather model's snow forecast for a point you enter, from Open-Meteo.",
};

// The point comes from the address (/forecast?latitude=..&longitude=..), so every request renders
// on the server from the API's answer. The browser never calls the API (ADR-0032). The forecast is
// awaited first, because it says which of the other calls the point needs; each of those streams
// into its own part of the page, so a slow or failed one never holds up or hides the forecast:
// - The NWS discussion, for every point but a Canadian one, which NWS doesn't cover.
// - Environment Canada's town forecast and alerts, for a Canadian point (MEDI-120). When the
//   forecast can't say which country the point is in, a warning must still show, so a point NWS says
//   it doesn't cover is asked about too. A US point never calls the route.
// - The avalanche forecast from avalanche.org, for every point but a Canadian one (MEDI-102). It
//   is asked for even when the weather forecast failed, so it still shows at the daily limit. The
//   danger section sits beside the summary; the center's words beside the snow by model table.
// - The ensemble probabilities, only with a forecast to draw them on, because that call costs about
//   42 of the day's Open-Meteo calls. The snow field shows the models view at once, and its
//   Probability choice turns on when they arrive (MEDI-91).
// Every call carries the session's token (ADR-0062). With no session, loadForecast sends the visitor
// to sign in before anything renders; a 401 on a streamed part does the same from that part.
export default async function ForecastPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const input = pointInput(await searchParams);
  const state = await loadForecast(input.latitude, input.longitude);
  const canadian = isCanadian(state);
  const discussion = canadian
    ? Promise.resolve(null)
    : loadDiscussion(input.latitude, input.longitude);
  const town = loadTownForecast(state, discussion);
  const avalanche = asksAvalanche(state) ? loadAvalanche(state) : null;
  const zone = state.status === "ready" ? knownZone(state.forecast.point.timeZone) : "UTC";
  const probabilities =
    state.status === "ready" ? loadProbabilities(input.latitude, input.longitude) : undefined;
  return (
    <ForecastScreen
      state={state}
      now={new Date()}
      probabilities={probabilities}
      alerts={<AlertsSlot result={town} zone={zone} announce={canadian} />}
      avalanche={avalanche ? <AvalancheSlot result={avalanche} zone={zone} /> : null}
      avalancheText={avalanche ? <AvalancheDetailsSlot result={avalanche} zone={zone} /> : null}
      discussion={
        <>
          {canadian ? null : <DiscussionSlot state={state} discussion={discussion} />}
          <TownForecastSlot result={town} zone={zone} announce={canadian} />
        </>
      }
      sources={
        <>
          <TownSourceSlot result={town} />
          <Suspense fallback={null}>
            <SignInOnExpiry pending={probabilities} />
          </Suspense>
        </>
      }
    />
  );
}
