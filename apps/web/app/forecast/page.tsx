import type { Metadata } from "next";
import { AccountUnits } from "../../components/account-units";
import { parseCoordinates } from "../../lib/coordinates";
import { UNIT_SYSTEM } from "../../lib/units";
import { accountUnits } from "../admin/load";
import { setDefaultElevationAction } from "../areas/actions";
import { areaCoordinates, isCustom, savedAt, shownArea } from "../areas/areas";
import {
  chosenElevation,
  elevationNote,
  elevationOptions,
  elevationsOf,
  namedElevation,
} from "../areas/elevations";
import { ManageArea, SaveArea } from "../areas/save-area";
import { DataAge } from "../reload/data-age";
import { KeptPage } from "../shell/kept-page";
import { AccuracySlot } from "./accuracy-section";
import { AiSummarySlot } from "./ai-summary";
import { retryProbabilitiesAction } from "./actions";
import { areaTabs, openView } from "./area-tabs";
import { DAY_PARAM, queryText, VIEW_PARAM, viewNamed } from "./area-view";
import { AvalancheDetailsSlot, AvalancheSlot, DangerChipSlot } from "./avalanche";
import { dateIn, showsAvalanche } from "./avalanche-forecast";
import { asksReports } from "./avalanche-reports";
import { saveChartModelsAction } from "./chart-models-action";
import { ByElevationSlot } from "./by-elevation-slot";
import { CaicDiscussionSlot } from "./caic";
import { DiscussionSlot } from "./discussion";
import { ElevationProvider } from "./elevation-choice";
import { elevationLine } from "./elevation-lines";
import { ElevationSwitch } from "./elevation-switch";
import { accuracyEnabled, asksAccuracy } from "./forecast-accuracy";
import { ForecastScreen } from "./forecast-screen";
import { ForecastStart } from "./forecast-start";
import { HISTORY_PARAM, historyRange } from "./history";
import { HistorySlot } from "./history-section";
import {
  areaIdInput,
  chosenElevationFor,
  elevationParam,
  linkNameInput,
  loadAccuracy,
  loadActivity,
  loadAreaSummary,
  loadAreaVideoSummary,
  loadAvalanche,
  loadCaicDiscussion,
  loadDiscussion,
  loadElevationForecasts,
  loadForecast,
  loadHistory,
  loadNearbyPlaces,
  loadNearbyStations,
  loadProbabilities,
  loadPublicReports,
  loadSavedAreas,
  loadSavedModels,
  loadSavedName,
  loadSnowSeason,
  loadTownForecast,
  loadZones,
  pointInput,
  requireSession,
  type SearchParams,
} from "./load";
import { MapsSection } from "./maps-section";
import { asksSnowDepth } from "./measured-depth";
import { NearbySection } from "./nearby-section";
import { RecentAvalanchesSlot } from "./recent-avalanches-slot";
import { RememberForecast } from "./remember-forecast";
import { asksSnowSeason } from "./season-snowpack";
import { SeasonSnowpackSlot, SnowpackLineSlot } from "./season-snowpack-section";
import { DangerSummarySlot, WarningsSlot } from "./overview-view";
import { OLD_VIEW_NAMES, showsSection, type SectionId } from "./page-sections";
import { nearestReading } from "./right-now";
import { SnowReadingSlot } from "./right-now-view";
import {
  avalancheLinks,
  caicLinks,
  discussionLinks,
  seasonCredit,
  seasonLinks,
  stationLinks,
  townLinks,
} from "./sources";
import { SourceLineSlot } from "./sources-view";
import { AlertsSlot, TownForecastSlot, TownSourceSlot } from "./town";
import { countryUnknown, hasOfficeWords, isCanadian } from "./town-forecast";
import { VideoSourceSlot, VideoSummarySlot } from "./video-summary-section";
import { knownZone } from "./time-text";
import { elevationWords, headingName } from "./view";

const DESCRIPTION = "Every weather model's snow forecast for a place, from Open-Meteo.";

/**
 * The browser title names what the heading names (MEDI-280): a saved area's own name, the link's
 * (MEDI-488), or the place. Both calls are shared with the page within the request.
 */
export async function generateMetadata({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}): Promise<Metadata> {
  const params = await searchParams;
  const input = pointInput(params);
  const elevation = await chosenElevationFor(params);
  const state = await loadForecast(input.latitude, input.longitude, elevation);
  if (state.status !== "ready") return { title: "Forecast | Medi", description: DESCRIPTION };
  const saved = await loadSavedName(input.latitude, input.longitude, areaIdInput(params));
  const name = headingName(state.forecast.point, saved ?? linkNameInput(params));
  return { title: `${name} | Medi`, description: DESCRIPTION };
}

// The point comes from the address (/forecast?latitude=..&longitude=..), so every request renders
// on the server from the API's answer. A signed-out visitor goes to /sign-in first (ADR-0062). The
// browser never calls the API (ADR-0032). The page waits for the forecast, because it says which of
// the other calls the point needs. Only the avalanche forecast, the recent reports and, for Charts,
// the saved choice of models start together with it, as they need nothing but the point (MEDI-945).
// Each call but the forecast streams into its own part of the page, so a slow or failed one never
// holds up or hides the forecast. Only an address that names Discussion waits, when just the answer
// can say if the point has that view. The page shows one of eight views (MEDI-706, ADR-0262, ADR-0959)
// and makes only the calls that view and the sub nav need (ADR-0315):
// - The NWS discussion, for every point but a Canadian one, which NWS doesn't cover. Only the
//   Discussion view asks for a US point.
// - Environment Canada's town forecast and alerts, for a Canadian point (MEDI-120), in every view: the
//   answer says if there is a Discussion tab. When the forecast can't say which country the point is
//   in, a warning must still show, so a point NWS says it doesn't cover is asked about too. A US point
//   never calls the route.
// - The avalanche forecast from avalanche.org or Avalanche Canada (MEDI-102, MEDI-76). It
//   shows even when the weather forecast failed, so also at the daily limit. For a point Medi doesn't
//   cover, its answer is dropped. The danger is a short summary on Overview and a section of its own in
//   the Avalanche view, where the center's words follow it. Every view asks, for today's danger in the
//   sub nav.
// - The avalanches and field reports within 50 km, after the center's words, for every US and Canadian
//   point (MEDI-693, MEDI-764). A press on "30 days" makes one more call, for that block alone.
// - Avalanche Canada's public reports nearby, only for a Canadian point, whose details the same block's
//   Field reports list shows (MEDI-77, MEDI-764). A US point never calls the route.
// - CAIC's Regional Discussion, inside the center's full text, only once the avalanche forecast says
//   the point is CAIC's (MEDI-84). The API sends its text to a few named accounts; the rest get the link.
// - The ensemble probabilities, only with a forecast to draw them on, because that call costs about
//   42 of the day's Open-Meteo calls. The snow field shows the model lines at once and draws the
//   likely range behind them when it arrives (MEDI-91). A press on "Try again" asks for them once
//   more, without loading the page again (MEDI-654).
// - The user's saved areas, asked for at the start, so the page can offer "Save this area" for a
//   point that isn't saved (MEDI-97). It opens the add-place sheet with the name the heading
//   shows (MEDI-349). A saved area gets Manage there instead, with Edit elevations, Rename and
//   Delete (MEDI-317, MEDI-706). When the areas can't be read, the page offers neither.
// - "Nearby stations and places" (MEDI-306): the snow stations, the named places and the saved areas, each
//   streamed into its own part. A station's 30-day depth is asked for only when its row is pressed.
// - In Maps (MEDI-811), the avalanche zones and the account's units. The browser then asks Medi's own routes
//   for NOAA's snow and the stations, and the named places only when Places is switched on.
// - This season's snow water against normal at the nearest station with a normal, for a US or a
//   Canadian point (MEDI-476). One answer gives Overview's percent of normal, the "Snowpack this
//   season" section and its line in Sources.
// - The nearest SNOTEL station's depth and 24-hour new snow, as the last of the "Right now" readings,
//   only for a US point (MEDI-299), from the same stations answer as the table. The weather's
//   readings show without it.
// - In History, the danger and the problems Medi saved for the last 7 days, or for the range the address
//   names (MEDI-701). A press on another range makes one more call, for that section alone.
// - How each model's water forecast compared with that station over the last 60 days, under the
//   history, also only for a US point (MEDI-346).
// - The heading: a saved area's own name, when the point is one of the user's areas (MEDI-280); else
//   the name in the link, which search adds (MEDI-488); else the place. The link's area id only
//   picks between two areas at one point.
// - A saved area's AI summary, its paragraph on Overview and its suggestions in the Avalanche view,
//   asked for only once the saved areas say the point is one and the forecast is ready (MEDI-186).
//   Any other point makes no summary call.
// - What Chris Tomer says for a saved area, with its own line in Sources (MEDI-408). Only the Tomer view
//   asks: a saved area has the tab whatever the answer is (MEDI-907).
// - The elevation (MEDI-350, MEDI-653): the saved areas are read first, and the forecast is asked for
//   at the shown area's elevation that the address names, else at its default. The API works the
//   forecast and its probabilities out at that elevation, with no Open-Meteo call for it. The
//   avalanche forecast, the forecasters' words and the stations are the place's, whatever the elevation.
// - In Charts, the models the user has switched off, from their account (MEDI-428). It is asked for
//   together with the forecast, and the page waits for it, so the charts never draw a hidden line first.
//   When it can't be read, the charts use the choice kept in the browser.
// - In Charts, the forecast at each of the area's other elevations, for "By elevation" and their lines
//   on the snow total chart (MEDI-653). They are asked for once the shown one is in, so the API has
//   the stored forecast to work them out from, and stream in. Also when the shown one didn't load.
// - In the quiet line under the heading, when Medi got the weather forecast, and with each other source
//   when it was issued, read or made (MEDI-756).
// - The browser keeps the forecast shown as the last one opened, and /forecast with no point goes
//   to it, else to the first saved area (MEDI-645).
export default async function ForecastPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const params = await searchParams;
  const input = pointInput(params);
  // Signed out: go to sign-in, and back to this point after (ADR-0062).
  await requireSession(input);
  const parsed = parseCoordinates(input);
  // Every view is written in them (MEDI-898). The navigation asks the same, so a page loaded in full
  // makes one request for both; a press on a view or an elevation makes its own, as the navigation isn't
  // rendered again. It never rejects: a page whose units can't be read is in inches.
  const accountReads = parsed.ok ? accountUnits() : UNIT_SYSTEM;
  const saved = parsed.ok ? loadSavedAreas() : null;
  // First: only they say which elevation is the area's default. When they can't be read, the page
  // shows the place's own and offers neither Save nor Manage.
  const areas = await saved;
  const area =
    areas?.ok && parsed.ok
      ? shownArea(areas.areas, areaIdInput(params), parsed.coordinates)
      : undefined;
  const wanted = elevationParam(params);
  const elevation = chosenElevation(area, wanted);
  const query = queryText(params);
  const asked = new URLSearchParams(query);
  const forecast = loadForecast(input.latitude, input.longitude, elevation);
  // These two need only the point, so they don't wait for the weather (MEDI-945). Every view asks for
  // the avalanche forecast: the sub nav's Avalanche link carries today's danger.
  const earlyAvalanche = loadAvalanche(input);
  const view = viewNamed(asked.get(VIEW_PARAM)) ?? "overview";
  const earlyActivity = showsSection(view, "avalanche-text") ? loadActivity(input) : null;
  const earlyModels = showsSection(view, "hourly") ? loadSavedModels(input) : null;
  // A part that waits on one still gets its redirect to sign-in. This is for when none does: the page
  // left for sign-in first, or dropped the answer.
  for (const early of [earlyAvalanche, earlyActivity, earlyModels]) early?.catch(() => {});
  const state = await forecast;
  const avalanche = showsAvalanche(state) ? earlyAvalanche : null;
  const canadian = isCanadian(state);
  // When the forecast can't say the country, the NWS answer says if the point may be Canadian.
  const unsure = countryUnknown(state);
  const nws = unsure ? loadDiscussion(input.latitude, input.longitude) : Promise.resolve(null);
  const town = canadian || unsure ? loadTownForecast(input, state, nws) : null;
  const savedHere = parsed.ok && areas?.ok ? savedAt(areas.areas, parsed.coordinates) : undefined;
  // It waits for an answer only when the address names a view that depends on one.
  const { shown, tabs } = await openView(
    asked.get(VIEW_PARAM),
    areaTabs(state, {
      discussion: town && hasOfficeWords(state, nws, town),
      savedArea: savedHere !== undefined,
    }),
  );
  const shows = (id: SectionId) => showsSection(shown, id);
  const video =
    savedHere && shows("video-summary") ? loadAreaVideoSummary(input, savedHere.id) : null;
  const ready = state.status === "ready";
  // Overview has a line for each warning, the Avalanche view its full text.
  const warns = shown === "overview" || shows("alerts");
  const discussion =
    shows("discussion") && !canadian && !unsure
      ? loadDiscussion(input.latitude, input.longitude)
      : nws;
  const centerText = shows("avalanche-text") ? avalanche : null;
  const activity = centerText ? earlyActivity : null;
  const reports = centerText && asksReports(state) ? loadPublicReports(input, state) : null;
  const caic = centerText ? loadCaicDiscussion(input, state, centerText) : null;
  // The last of Overview's "Right now" readings is the nearest station's.
  const rightNow = shown === "overview" && asksSnowDepth(state);
  const stations = ready && (shows("nearby") || rightNow) ? loadNearbyStations(input, state) : null;
  const nearby =
    saved && stations && shows("nearby")
      ? { stations, places: loadNearbyPlaces(input, state), areas: saved }
      : null;
  const station = rightNow && stations ? stations.then(nearestReading) : null;
  const season =
    asksSnowSeason(state) && (shown === "overview" || shows("season-snowpack"))
      ? loadSnowSeason(input, state)
      : null;
  const accuracy =
    shows("forecast-accuracy") && asksAccuracy(state) && accuracyEnabled(process.env)
      ? loadAccuracy(input, state)
      : null;
  const zone = ready ? knownZone(state.forecast.point.timeZone) : "UTC";
  const probabilities =
    ready && shows("hourly")
      ? loadProbabilities(input.latitude, input.longitude, elevation)
      : undefined;
  // The stations are compared with the place's own elevation, whichever elevation is shown.
  const ownElevation = ready
    ? (state.forecast.derived?.fromFeet ?? state.forecast.point.elevation)
    : 0;
  const now = new Date();
  const range = historyRange(asked.get(HISTORY_PARAM));
  const history = ready && shows("history") ? loadHistory(input, range, dateIn(now, zone)) : null;
  const savedModels = ready && shows("hourly") ? await earlyModels : null;
  const units = await accountReads;
  const options = elevationOptions(area, units);
  const ownFeet = options.find((option) => option.own)?.feet ?? 0;
  const shownFeet = elevation ?? ownFeet;
  // A forecast that didn't load may be this elevation's alone, and such a page has no Charts: the
  // table then stands under the message, with the elevations that did load.
  const failed = state.status === "failed" && state.failure === "unavailable";
  const elevations =
    options.length > 0 && (shows("by-elevation") || failed)
      ? loadElevationForecasts(input, options, { feet: shownFeet, state })
      : null;
  // The place's own elevation as its button is written, so the note gives the same metres.
  const note = elevationNote(
    elevationsOf(area)[0]?.feet ?? 0,
    ready ? state.forecast.derived?.notes : undefined,
    units,
  );
  const linkName = linkNameInput(params);
  const givenName = area?.name ?? linkName;
  // Asked for once, by the part that shows it; the kept copy of the page waits for the same answer.
  const summaries = new Map<string, ReturnType<typeof loadAreaSummary>>();
  const loadSummary = (areaId: string) => {
    const asked = summaries.get(areaId) ?? loadAreaSummary(input, areaId);
    summaries.set(areaId, asked);
    return asked;
  };
  const ai = (part: "paragraph" | "suggestions") =>
    saved && parsed.ok && ready ? (
      <AiSummarySlot
        part={part}
        areas={saved}
        point={parsed.coordinates}
        avalanche={avalanche}
        load={loadSummary}
        now={now}
        zone={zone}
      />
    ) : null;
  // It sits inside the center's text when there is some; `top` is the same text shown on its own,
  // headed one level higher (MEDI-290).
  const regional = (top: boolean) =>
    caic ? <CaicDiscussionSlot result={caic} zone={zone} top={top} /> : null;
  // The installed app keeps a saved area's forecast for when there is no connection (MEDI-651).
  const summarised = ready && (shows("snow") || centerText) ? savedHere : undefined;
  // Maps is all map, and a map's pictures aren't kept.
  const kept =
    area && ready && shown !== "maps" ? (
      <KeptPage
        parts={[
          ...[
            avalanche,
            town,
            discussion,
            video,
            activity,
            reports,
            caic,
            stations,
            season,
            history,
            accuracy,
          ],
          ...[probabilities, elevations, nearby?.places],
          summarised && loadSummary(summarised.id),
        ]}
        facts={{
          loadedAt: now.getTime(),
          area: area.id,
          views: [
            shown,
            ...Object.keys(OLD_VIEW_NAMES).filter((name) => OLD_VIEW_NAMES[name] === shown),
          ],
          latitude: area.latitude,
          longitude: area.longitude,
          feet: shownFeet || ownElevation,
        }}
        worthKeeping={async () => {
          const answer = await avalanche;
          // "No zone here" is an answer; one that didn't load is not.
          return !answer || answer.ok || !["unavailable", "rate_limited"].includes(answer.failure);
        }}
      />
    ) : null;
  const screen = (
    <ForecastScreen
      state={state}
      now={now}
      shown={shown}
      tabs={tabs}
      query={query}
      units={units}
      day={asked.get(DAY_PARAM)}
      danger={avalanche ? <DangerChipSlot result={avalanche} now={now} zone={zone} /> : null}
      givenName={givenName}
      kept={kept}
      remember={
        // Without the areas, a saved area would be kept as a bare point and outlive its delete.
        ready && parsed.ok && areas?.ok ? (
          <RememberForecast
            {...parsed.coordinates}
            area={area?.id ?? null}
            elevation={namedElevation(area, wanted)}
          />
        ) : null
      }
      dataAge={
        state.status === "form" ? null : (
          <DataAge loadedAt={now.toISOString()} failed={state.status === "failed"} />
        )
      }
      manage={area && ready ? <ManageArea area={area} units={units} /> : null}
      custom={area !== undefined && isCustom(area)}
      saveArea={
        areas?.ok && !area && parsed.ok && ready ? (
          <SaveArea
            point={parsed.coordinates}
            place={headingName(state.forecast.point, linkName)}
            picked={linkName !== null}
            units={units}
          />
        ) : null
      }
      elevationSwitch={
        options.length > 0 ? (
          <ElevationSwitch label={shown === "charts" ? "Charts at" : "Forecast at"} />
        ) : null
      }
      elevationNote={elevation === null ? null : note}
      byElevation={
        elevations ? (
          <ByElevationSlot forecasts={elevations} now={now} note={note} units={units} />
        ) : null
      }
      otherElevations={elevations?.then(
        (list) =>
          list.flatMap(({ option: { feet }, forecast }) =>
            forecast && feet !== shownFeet ? elevationLine(feet, forecast) : [],
          ),
        () => [],
      )}
      aiSummary={shows("snow") ? ai("paragraph") : null}
      probabilities={probabilities}
      retryProbabilities={retryProbabilitiesAction.bind(null, input, elevation)}
      savedModels={savedModels}
      saveModels={saveChartModelsAction}
      rightNowStation={station}
      rightNowSnow={
        station ? (
          <SnowReadingSlot station={station} season={season} now={now} zone={zone} units={units} />
        ) : null
      }
      nearby={
        nearby && parsed.ok && ready ? (
          <NearbySection
            answers={nearby}
            point={{ input, elevationFeet: ownElevation, zone, units }}
            query={query}
          />
        ) : null
      }
      maps={
        saved && parsed.ok && shows("maps") ? (
          <MapsSection
            answers={{
              zones: loadZones(input),
              areas: saved,
              avalanche: avalanche ?? Promise.resolve(null),
            }}
            point={{
              input,
              coordinates: parsed.coordinates,
              name: ready
                ? headingName(state.forecast.point, givenName)
                : (givenName ?? areaCoordinates(parsed.coordinates)),
              elevationFeet: ready ? ownElevation : null,
              zone,
            }}
            state={state}
            query={query}
            loadedAt={now.toISOString()}
          />
        ) : null
      }
      snowpackLine={
        season && shown === "overview" ? (
          <SnowpackLineSlot result={season} stations={stations} query={query} />
        ) : null
      }
      seasonSnowpack={
        season && shows("season-snowpack") ? (
          <SeasonSnowpackSlot result={season} pointElevationFeet={ownElevation} units={units} />
        ) : null
      }
      history={
        history && ready ? (
          <HistorySlot
            result={history}
            range={range}
            input={input}
            zone={zone}
            // The history is the zone's, so a switched forecast elevation doesn't belong here.
            place={`${headingName(state.forecast.point, givenName)}, ${elevationWords({ ...state.forecast.point, elevation: ownElevation }, units)}`}
          />
        ) : null
      }
      accuracy={
        accuracy ? (
          <AccuracySlot result={accuracy} pointElevationFeet={ownElevation} units={units} />
        ) : null
      }
      alerts={
        shown === "overview" ? (
          <WarningsSlot
            town={town}
            avalanche={avalanche}
            zone={zone}
            query={query}
            announce={canadian}
          />
        ) : town && shows("alerts") ? (
          <AlertsSlot result={town} zone={zone} announce={canadian} />
        ) : null
      }
      avalanche={
        avalanche && shown === "overview" ? (
          <DangerSummarySlot
            result={avalanche}
            now={now}
            zone={zone}
            canadian={canadian}
            query={query}
          />
        ) : avalanche && shows("avalanche") ? (
          <AvalancheSlot result={avalanche} zone={zone} canadian={canadian} now={now} />
        ) : null
      }
      avalancheText={
        centerText ? (
          <>
            {ai("suggestions")}
            <AvalancheDetailsSlot
              result={centerText}
              zone={zone}
              more={regional(false)}
              moreAlone={regional(true)}
            />
            {activity && parsed.ok ? (
              <RecentAvalanchesSlot
                result={activity}
                avalanche={centerText}
                reports={reports}
                point={{ input, coordinates: parsed.coordinates }}
                now={now}
                zone={zone}
                canadian={canadian}
                query={query}
                units={units}
              />
            ) : null}
          </>
        ) : null
      }
      discussion={
        shows("discussion") ? (
          <>
            {canadian ? null : <DiscussionSlot state={state} discussion={discussion} />}
            {town ? (
              <TownForecastSlot result={town} zone={zone} announce={canadian} units={units} />
            ) : null}
          </>
        ) : null
      }
      videoSummary={video ? <VideoSummarySlot result={video} zone={zone} now={now} /> : null}
      sources={
        <>
          {shows("discussion") ? (
            <SourceLineSlot
              lead="Weather office"
              links={discussion.then((result) => discussionLinks(state, result))}
            />
          ) : null}
          {town && (warns || shows("discussion")) ? (
            <>
              <SourceLineSlot lead="Town forecast" links={town.then(townLinks)} />
              <TownSourceSlot result={town} />
            </>
          ) : null}
          {video ? <VideoSourceSlot result={video} zone={zone} /> : null}
          {avalanche ? (
            <SourceLineSlot lead="Avalanche forecast" links={avalanche.then(avalancheLinks)} />
          ) : null}
          {caic ? <SourceLineSlot lead="Regional Discussion" links={caic.then(caicLinks)} /> : null}
          {stations || accuracy ? (
            <SourceLineSlot
              lead="Measured snow"
              links={Promise.all([stations, accuracy]).then(([read, scored]) =>
                stationLinks(read, scored),
              )}
            />
          ) : null}
          {season ? (
            <SourceLineSlot
              lead="Season snowpack"
              links={season.then(seasonLinks)}
              credit={season.then(seasonCredit, () => "")}
            />
          ) : null}
        </>
      }
    />
  );
  // No point in the address (a bad one says so instead): the browser picks where to go.
  if (state.status !== "form" || Object.keys(state.errors).length > 0) {
    // Around every point's page, so adding a second elevation doesn't start the page afresh and lose
    // what Edit elevations says.
    const view = (
      <ElevationProvider
        areaId={area?.id ?? null}
        options={options}
        shown={shownFeet}
        saveDefault={setDefaultElevationAction}
      >
        {screen}
      </ElevationProvider>
    );
    // Not around a bad address: its units weren't read, and the footer's switch would take the inches
    // for the account's (MEDI-901).
    return parsed.ok ? <AccountUnits units={units}>{view}</AccountUnits> : view;
  }
  // Not awaited: a page that waits streams in behind loading.tsx, which needs JavaScript to show.
  const startAreas = loadSavedAreas().then((list) =>
    list.ok
      ? list.areas.map(({ id, name, latitude, longitude }) => ({ id, name, latitude, longitude }))
      : null,
  );
  return <ForecastStart areas={startAreas}>{screen}</ForecastStart>;
}
