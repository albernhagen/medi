import type { Metadata } from "next";
import { Suspense } from "react";
import { parseCoordinates } from "../../lib/coordinates";
import { savedAreasQuietly } from "../areas/load";
import { SaveAreaSlot } from "../areas/save-area";
import { AiSummarySlot } from "./ai-summary";
import { AvalancheDetailsSlot, AvalancheSlot } from "./avalanche";
import { asksAvalanche } from "./avalanche-forecast";
import { asksReports } from "./avalanche-reports";
import { CaicDiscussionSlot } from "./caic";
import { DiscussionSlot } from "./discussion";
import { ForecastScreen } from "./forecast-screen";
import {
  loadAreaSummary,
  loadAvalanche,
  loadCaicDiscussion,
  loadDiscussion,
  loadForecast,
  loadProbabilities,
  loadPublicReports,
  loadSnowDepth,
  loadTownForecast,
  pointInput,
  requireSession,
  type SearchParams,
} from "./load";
import { asksSnowDepth } from "./measured-depth";
import { MeasuredDepthSlot } from "./measured-depth-section";
import { AvalancheReportsSlot } from "./reports";
import { AlertsSlot, TownForecastSlot, TownSourceSlot } from "./town";
import { isCanadian } from "./town-forecast";
import { knownZone } from "./view";

export const metadata: Metadata = {
  title: "Forecast | Medi",
  description: "Every weather model's snow forecast for a point you enter, from Open-Meteo.",
};

// The point comes from the address (/forecast?latitude=..&longitude=..), so every request renders
// on the server from the API's answer. A signed-out visitor goes to /sign-in first (ADR-0062). The browser never calls the API (ADR-0032). The forecast is
// awaited first, because it says which of the other calls the point needs; each of those streams
// into its own part of the page, so a slow or failed one never holds up or hides the forecast:
// - The NWS discussion, for every point but a Canadian one, which NWS doesn't cover.
// - Environment Canada's town forecast and alerts, for a Canadian point (MEDI-120). When the
//   forecast can't say which country the point is in, a warning must still show, so a point NWS says
//   it doesn't cover is asked about too. A US point never calls the route.
// - The avalanche forecast from avalanche.org or Avalanche Canada (MEDI-102, MEDI-76). It
//   is asked for even when the weather forecast failed, so it still shows at the daily limit. The
//   danger section sits beside the summary; the center's words beside the snow by model table.
// - Avalanche Canada's public reports nearby, only for a Canadian point, under the center's words
//   (MEDI-77). A US point never calls the route.
// - CAIC's Regional Discussion, under the center's words, only once the avalanche forecast says
//   the point is CAIC's (MEDI-84). The API sends its text to one account; the rest get the link.
// - The ensemble probabilities, only with a forecast to draw them on, because that call costs about
//   42 of the day's Open-Meteo calls. The snow field shows the models view at once, and its
//   Probability choice turns on when they arrive (MEDI-91).
// - The user's saved areas, asked for at the start, so the page can offer "Save this area" for a
//   point that isn't saved (MEDI-97). When they can't be read, the page shows as before.
// - The snow depth measured at the nearest SNOTEL station, right under the snow field, only for a
//   US point (MEDI-192). A Canadian or unknown point makes no call.
// - A saved area's AI summary, under the summary sentence, asked for only once the saved areas say
//   the point is one and the forecast is ready (MEDI-186). Any other point makes no summary call.
export default async function ForecastPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const input = pointInput(await searchParams);
  // Signed out: go to sign-in, and back to this point after (ADR-0062).
  await requireSession(input);
  const parsed = parseCoordinates(input);
  const saved = parsed.ok ? savedAreasQuietly() : null;
  const state = await loadForecast(input.latitude, input.longitude);
  const canadian = isCanadian(state);
  const discussion = canadian
    ? Promise.resolve(null)
    : loadDiscussion(input.latitude, input.longitude);
  const town = loadTownForecast(input, state, discussion);
  const avalanche = asksAvalanche(state) ? loadAvalanche(input, state) : null;
  const reports = asksReports(state) ? loadPublicReports(input, state) : null;
  const caic = avalanche ? loadCaicDiscussion(input, state, avalanche) : null;
  const snowDepth = asksSnowDepth(state) ? loadSnowDepth(input, state) : null;
  const zone = state.status === "ready" ? knownZone(state.forecast.point.timeZone) : "UTC";
  const probabilities =
    state.status === "ready" ? loadProbabilities(input.latitude, input.longitude) : undefined;
  const now = new Date();
  return (
    <ForecastScreen
      state={state}
      now={now}
      aiSummary={
        saved && parsed.ok && state.status === "ready" ? (
          <AiSummarySlot
            areas={saved}
            point={parsed.coordinates}
            avalanche={avalanche}
            load={(areaId) => loadAreaSummary(input, areaId)}
            now={now}
            zone={zone}
          />
        ) : null
      }
      saveArea={
        saved && parsed.ok ? (
          <Suspense fallback={null}>
            <SaveAreaSlot result={saved} point={parsed.coordinates} />
          </Suspense>
        ) : null
      }
      probabilities={probabilities}
      measuredDepth={
        snowDepth && state.status === "ready" ? (
          <MeasuredDepthSlot
            result={snowDepth}
            pointElevationFeet={state.forecast.point.elevation}
          />
        ) : null
      }
      alerts={<AlertsSlot result={town} zone={zone} announce={canadian} />}
      avalanche={
        avalanche ? (
          <AvalancheSlot result={avalanche} zone={zone} canadian={canadian} now={now} />
        ) : null
      }
      avalancheText={
        avalanche ? (
          <>
            <AvalancheDetailsSlot result={avalanche} zone={zone} />
            {caic ? <CaicDiscussionSlot result={caic} zone={zone} /> : null}
            {reports ? <AvalancheReportsSlot result={reports} /> : null}
          </>
        ) : null
      }
      discussion={
        <>
          {canadian ? null : <DiscussionSlot state={state} discussion={discussion} />}
          <TownForecastSlot result={town} zone={zone} announce={canadian} />
        </>
      }
      sources={<TownSourceSlot result={town} />}
    />
  );
}
