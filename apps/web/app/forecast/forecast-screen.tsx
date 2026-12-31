// The live forecast screen and its other states (MEDI-88). Rendered on the server by page.tsx.
import type { ReactNode } from "react";
import {
  EmptyState,
  ErrorState,
  NotCoveredState,
  TooManyRequestsState,
} from "../../components/states";
import { Cell, Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { SnowField, type ProbabilityPanel } from "./charts";
import { StreamedSnowField } from "./streamed-snow-field";
import { DayStrip } from "./day-strip-view";
import { RightNow } from "./right-now-view";
import { OnThisPage } from "./on-this-page";
import { MoreForecasts, SourceLine } from "./sources-view";
import { StakeLinkProvider } from "./stake-link";
import { FORECAST_CACHE_HOURS, type ForecastFailure, type ForecastState } from "./forecast";
import { probabilityFailureText, toProbabilityView, type ProbabilityResult } from "./probabilities";
import { RANGES } from "./hour-by-hour";
import { daysSpan, WATER_LABEL, WATER_NOTE } from "./snow-math";
import { SnowTypeWord } from "./snow-type-word";
import { snowTable, startHour } from "./stake";
import {
  factorLine,
  NO_ADJUSTMENT,
  type ForecastTotals,
  type SnowTotal,
} from "./terrain-adjustment";
import { length } from "../../lib/units";
import { buildForecastView, PHONE_TABLE_DAYS, type ForecastView } from "./view";

/**
 * Headings longer than this get a smaller size on phones, so a 40-character name fits two lines
 * at 360 px (MEDI-280). Shorter ones keep design.md's area name size.
 */
export const LONG_NAME = 20;

const OPEN_METEO_URL = "https://open-meteo.com/";
const FORECAST_SOURCE = "The weather forecast";

function TotalFigure({
  label,
  total,
  main = false,
  from,
}: {
  label: string;
  total: SnowTotal;
  main?: boolean;
  from?: string;
}) {
  const water = total.water;
  return (
    <div>
      <dt>{label}</dt>
      <dd className={main ? "large-reading" : "second-reading"}>
        <Measure text={`${length(total.snow, { rounding: "tenths" })} of snow`} />
      </dd>
      {water === null ? null : (
        <dd>
          <Measure
            text={`${WATER_LABEL}: ${length(water, { kind: "water", rounding: "hundredths" })}`}
          />
        </dd>
      )}
      {from ? <dd className="note quiet">{from}</dd> : null}
    </div>
  );
}

/**
 * The table's days added up (MEDI-358): the raw total as the main figure and, when a station gives
 * the models a factor, the total adjusted for terrain as a smaller second figure beside it.
 */
function SnowTotals({ totals }: { totals: ForecastTotals | null }) {
  const adjustment = totals?.adjustment ?? null;
  return (
    <div className="snow-totals">
      {totals ? (
        <>
          <p className="note quiet">
            Total for {daysSpan(totals.days)}: the Average row, added up before rounding.
          </p>
          <dl>
            <TotalFigure label="Raw total" total={totals.raw} main />
            {adjustment ? (
              <TotalFigure
                label="Adjusted for terrain"
                total={adjustment.total}
                from={factorLine(adjustment)}
              />
            ) : null}
          </dl>
        </>
      ) : null}
      {adjustment ? null : <p className="note quiet">{NO_ADJUSTMENT}</p>}
    </div>
  );
}

/**
 * A separate message for each reason the forecast didn't come back. `retryAfterSeconds` is the
 * wait the API gave with "rate_limited" (MEDI-487).
 */
export function FailureMessage({
  failure,
  retryAfterSeconds = null,
}: {
  failure: ForecastFailure | "rate_limited";
  retryAfterSeconds?: number | null;
}) {
  switch (failure) {
    case "rate_limited":
      return <TooManyRequestsState retryAfterSeconds={retryAfterSeconds} url={OPEN_METEO_URL} />;
    case "not_covered":
      return <NotCoveredState source="Medi's weather forecast" covers="the US and Canada" />;
    case "daily_limit":
      return (
        <ErrorState
          source={FORECAST_SOURCE}
          url={OPEN_METEO_URL}
          reason="Medi has used all of today's weather data calls. Try again tomorrow"
        />
      );
    case "unavailable":
      return (
        <ErrorState
          source={FORECAST_SOURCE}
          url={OPEN_METEO_URL}
          reason="Medi couldn't reach the forecast service. Try again in a few minutes"
        />
      );
  }
}

/**
 * The two forecasters' sections (MEDI-290): what the avalanche center says, then what the weather
 * office says (or, for a Canadian point, the town forecast). Each streams in on its own. When
 * neither has anything to show the block is empty, and CSS hides it.
 */
function Forecasters({
  avalancheText,
  discussion,
}: {
  avalancheText: ReactNode;
  discussion: ReactNode;
}) {
  if (!avalancheText && !discussion) return null;
  return (
    <div className="forecast-wrap forecasters">
      {avalancheText}
      {discussion}
    </div>
  );
}

/** Where to find a place: the header's search box (MEDI-310), which every signed-in page has. */
const SEARCH_HINT =
  "Search for a peak, pass, town or ski area at the top of the page, or press Use my location.";

/**
 * What /forecast shows with no point to forecast (MEDI-311): no address point, or one a link got
 * wrong. Both point to the header's search; there is no latitude and longitude form.
 */
export function NoPointMessage({ badPoint }: { badPoint: boolean }) {
  if (badPoint) {
    return (
      <EmptyState heading="This link has no valid point">
        The address doesn&apos;t hold a latitude and longitude Medi can read. {SEARCH_HINT}
      </EmptyState>
    );
  }
  return <EmptyState heading="Find a place">{SEARCH_HINT}</EmptyState>;
}

/**
 * The page frame for everything that isn't a forecast, in the forecast's order: a heading,
 * warnings, avalanche danger, the message, the forecasters' words and the sources.
 */
function Ask({
  children,
  dataAge,
  alerts,
  avalanche,
  avalancheText,
  discussion,
  sources,
}: {
  children: ReactNode;
  dataAge?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  sources?: ReactNode;
}) {
  return (
    <main className="forecast">
      <div className="forecast-wrap forecast-intro">
        <header className="forecast-head">
          <h1>Forecast</h1>
          {dataAge}
        </header>
      </div>
      {alerts}
      {avalanche ? <div className="forecast-wrap forecast-top">{avalanche}</div> : null}
      {children}
      <Forecasters avalancheText={avalancheText} discussion={discussion} />
      {sources ? (
        <div className="forecast-wrap forecast-credit">
          <ul className="sources">{sources}</ul>
        </div>
      ) : null}
    </main>
  );
}

/** The probability view for the field, or why it isn't there. */
export function probabilityPanel(
  result: ProbabilityResult | null,
  times: string[],
): ProbabilityPanel {
  if (!result) return { status: "failed", message: probabilityFailureText("unavailable") };
  if (!result.ok && result.failure === "rate_limited") {
    const message = `${tooManyRequestsText(result.retryAfterSeconds)} The model lines still show.`;
    return { status: "failed", message };
  }
  if (!result.ok) return { status: "failed", message: probabilityFailureText(result.failure) };
  const view = toProbabilityView(result.probabilities, times);
  return view
    ? { status: "ready", view }
    : { status: "failed", message: probabilityFailureText("out_of_step") };
}

/**
 * The stake's first hour: the last hour of the snowiest of the first 3 days, the shortest range, so
 * it is inside whichever range the reader has chosen (MEDI-301).
 */
function fieldStart(view: ForecastView): number {
  return startHour(view.hourly.times, view.fieldDays.slice(0, RANGES[0]));
}

/**
 * The snow field. With probabilities on the way, the model lines show at once and the same field
 * turns on its chance bands and chance rows when they arrive. Without them there are no band
 * controls.
 */
function FieldSlot({
  view,
  panel,
}: {
  view: ForecastView;
  panel?: Promise<ProbabilityPanel> | undefined;
}) {
  const field = {
    hourly: view.hourly,
    days: view.fieldDays,
    start: fieldStart(view),
    nights: view.nights,
    skillHours: view.skillHours,
    elevation: view.elevation,
  };
  if (!panel) return <SnowField {...field} />;
  // The key starts a new field for a new point, so it never shows the last point's bands.
  return <StreamedSnowField key={view.coordinates} {...field} panel={panel} />;
}

export function LiveForecast({
  view,
  dataAge,
  elevationSwitch,
  centerFact,
  aiSummary,
  saveArea,
  snowpackLine,
  nearby,
  seasonSnowpack,
  accuracy,
  alerts,
  avalanche,
  avalancheText,
  discussion,
  sources,
  probabilities,
  rightNowStation,
}: {
  view: ForecastView;
  dataAge?: ReactNode;
  elevationSwitch?: ReactNode;
  centerFact?: ReactNode;
  aiSummary?: ReactNode;
  saveArea?: ReactNode;
  snowpackLine?: ReactNode;
  nearby?: ReactNode;
  seasonSnowpack?: ReactNode;
  accuracy?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  sources?: ReactNode;
  probabilities?: Promise<ProbabilityResult | null> | undefined;
  rightNowStation?: ReactNode;
}) {
  const table = snowTable(view.tableDays);
  // One answer for the strip's days 8 to 14 and the field's bands (MEDI-342). A rejected promise
  // would reach the browser as an error, so it becomes a failed panel here.
  const panel = probabilities?.then(
    (result) => probabilityPanel(result, view.hourly.times),
    () => probabilityPanel(null, view.hourly.times),
  );
  const stakeDate = view.hourly.times[fieldStart(view)]?.slice(0, 10) ?? null;
  const byModel = (
    <section className="by-model" aria-labelledby="by-model-heading">
      <h2 id="by-model-heading">Snow by model</h2>
      <table className="snow-table">
        <caption className="note quiet">
          Each model&apos;s snow by day. Under it, in quiet text: {WATER_LABEL}. {WATER_NOTE} A dash
          means the model has no full day of data.
        </caption>
        <thead>
          <tr>
            <th scope="col">Model</th>
            {view.tableDays.map((day, i) => (
              <th
                key={day.date}
                scope="col"
                className={i >= PHONE_TABLE_DAYS ? "day-late" : undefined}
              >
                <abbr title={day.dayName}>{day.dayName.slice(0, 3)}</abbr>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {table.map((row) => (
            <tr key={row.name} className={row.key === "average" ? "median-row" : undefined}>
              <th scope="row">{row.name}</th>
              {row.cells.map((cell, i) => (
                <td
                  key={view.tableDays[i]!.date}
                  className={i >= PHONE_TABLE_DAYS ? "day-late" : undefined}
                >
                  <Cell text={cell} />
                  <span className="water-cell">
                    <span className="visually-hidden">Water </span>
                    <Cell text={row.water[i] ?? null} />
                  </span>
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      <SnowTotals totals={view.totals} />
      <details className="snow-math">
        <summary>{view.snowMath.title}</summary>
        {view.snowMath.paragraphs.map((text) => (
          <p key={text}>
            <Measure text={text} />
          </p>
        ))}
      </details>
    </section>
  );
  // The order runs from decision to detail (MEDI-290; design.md, Layout): header, warnings, danger
  // beside the next storm, the 14 days, the forecasters' words, the snow field, then the tables.
  return (
    <main className="forecast">
      <div className="forecast-wrap forecast-intro">
        <header className="forecast-head">
          <h1 className={view.name.length > LONG_NAME ? "name-long" : undefined}>{view.name}</h1>
          {elevationSwitch}
          <p className="quiet head-facts">
            {view.elevationApproximate ? "About " : ""}
            {view.elevationFeet} ft{centerFact} · {view.address}
          </p>
          {dataAge}
          {saveArea}
          {view.stale && view.fetched ? (
            <p className="note quiet">
              This data was fetched from Open-Meteo {view.fetched.text}, more than{" "}
              {FORECAST_CACHE_HOURS} hours ago. Medi couldn&apos;t get newer data.
            </p>
          ) : null}
        </header>
        <OnThisPage />
      </div>

      <RightNow text={view.rightNow} station={rightNowStation} />
      {snowpackLine}

      {alerts}

      <div className="forecast-wrap forecast-top">
        {avalanche}
        <section id="snow" className="next-storm" aria-labelledby="next-storm-heading">
          <h2 id="next-storm-heading">Next storm</h2>
          <p className="summary">
            <Measure text={view.storm.headline} />
          </p>
          {view.storm.type ? (
            <div className="storm-detail storm-type">
              <SnowTypeWord type={view.storm.type} labelled />
            </div>
          ) : null}
          {view.storm.detail ? <p className="storm-detail">{view.storm.detail}</p> : null}
          {view.storm.more ? (
            <p className="note quiet">
              <Measure text={view.storm.more} />
            </p>
          ) : null}
          {aiSummary}
        </section>
      </div>

      {/* The strip and the field share the stake: a day card moves it (MEDI-298). */}
      <StakeLinkProvider initialDate={stakeDate}>
        <div className="forecast-wrap forecast-days">
          <DayStrip
            key={view.coordinates}
            cards={view.dayCards}
            note={view.stripNote}
            panel={panel}
          />
        </div>

        <Forecasters avalancheText={avalancheText} discussion={discussion} />

        <section id="hourly" className="snow-field" aria-labelledby="field-heading">
          <div className="forecast-wrap">
            {/* The field draws its own heading, with the choice of days beside it (MEDI-301). */}
            <FieldSlot view={view} panel={panel} />
          </div>
        </section>
      </StakeLinkProvider>

      <div className="forecast-wrap forecast-lower">
        {byModel}
        {nearby}
        {seasonSnowpack}
        {accuracy}
      </div>

      <footer id="sources" className="forecast-foot">
        <div className="forecast-wrap">
          <h2 id="sources-heading">Sources</h2>
          <ul className="sources" aria-labelledby="sources-heading">
            <li>
              <a href={view.source.url} rel="noreferrer">
                {view.source.name}
              </a>
              : {view.modelList} hourly forecasts.
              {view.hasGem
                ? " Where Canada's 2.5 km HRDPS model covers the point, GEM's first 40 hours or so come from it."
                : null}
            </li>
            <li>
              Snow: Medi works out each model&apos;s snow depth from its water, using{" "}
              {view.hasNbm
                ? "NBM's snow ratio in cold storms or one from the temperature"
                : "a snow ratio from the temperature"}
              , because Open-Meteo assumes 7 inches of snow to 1 of water.
            </li>
            <SourceLine lead="Each model's page" links={view.sourceLinks.models} />
            <SourceLine
              lead="This point on Open-Meteo"
              links={view.sourceLinks.openMeteoPoint ? [view.sourceLinks.openMeteoPoint] : []}
            />
            <SourceLine
              lead="Elevation"
              links={view.sourceLinks.elevation ? [view.sourceLinks.elevation] : []}
            />
            {sources}
          </ul>
          <MoreForecasts links={view.sourceLinks.more} />
          <p className="foot-quiet">
            Forecast for {view.coordinates}, at {view.elevationApproximate ? "about " : ""}
            {view.elevationFeet} ft. Times are in {view.timeZone}.
          </p>
          {view.elevationApproximate ? (
            <p className="foot-quiet">
              The elevation is from Open-Meteo&apos;s 90 m elevation model, because USGS didn&apos;t
              answer. On steep ground it can be hundreds of feet off.
            </p>
          ) : null}
          <p>
            Weather data by{" "}
            <a href={view.source.url} rel="noreferrer">
              Open-Meteo.com
            </a>
            ,{" "}
            <a href={view.source.licenceUrl} rel="noreferrer">
              {view.source.licence}
            </a>
            .
          </p>
        </div>
      </footer>
    </main>
  );
}

/**
 * What /forecast shows for one state. Split from the page so tests render it without the API.
 * `discussion` is the NWS discussion section, or a Canadian point's town forecast, which the page
 * streams in on its own. `alerts` (under the header) is the Canadian page's other streamed part;
 * `sources` is the streamed lines in Sources, each linking a source the page used (MEDI-425). `avalanche` (the danger section beside the summary) and
 * `avalancheText` (the center's words, before the weather office's) are the page's avalanche
 * forecast, from one call of their own. `probabilities` is the ensemble answer the snow field
 * waits for on its own. `saveArea` is the header's "Save this area" button (MEDI-97, MEDI-311), or
 * a saved area's Rename and Delete (MEDI-317).
 * `aiSummary` is a saved area's AI summary section under the summary sentence (MEDI-186); it shows
 * only with a forecast, so the other states never ask for it. `nearby` is
 * "Nearby stations and places" under the snow by model table (MEDI-306); it too shows only with a
 * forecast. `snowpackLine` (under "Right now") and `seasonSnowpack` (after the nearby stations) are
 * this season's snow water against normal, for US and Canadian points (MEDI-476).
 * `accuracy` is a US point's forecast accuracy table under them (MEDI-346), also only
 * with a forecast.
 * `dataAge` is when the page's data was loaded and the Refresh button (MEDI-647), under the
 * heading of a forecast and of one that didn't load.
 * `elevationSwitch` is a saved area's elevation switch and "Edit elevations" (MEDI-350).
 * `givenName` heads the page: the saved area's name or the link's (see headingName); `centerFact` is
 * the avalanche center and zone streamed into the quiet line under the heading. `rightNowStation` is
 * the station sentence streamed into the "Right now" line (MEDI-299); the line's weather part comes
 * from the view.
 */
export function ForecastScreen({
  state,
  now,
  givenName = null,
  dataAge = null,
  elevationSwitch = null,
  centerFact = null,
  aiSummary = null,
  saveArea = null,
  snowpackLine = null,
  nearby = null,
  seasonSnowpack = null,
  accuracy = null,
  alerts = null,
  avalanche = null,
  avalancheText = null,
  discussion = null,
  sources = null,
  probabilities,
  rightNowStation = null,
}: {
  state: ForecastState;
  now: Date;
  givenName?: string | null;
  dataAge?: ReactNode;
  elevationSwitch?: ReactNode;
  centerFact?: ReactNode;
  aiSummary?: ReactNode;
  saveArea?: ReactNode;
  snowpackLine?: ReactNode;
  nearby?: ReactNode;
  seasonSnowpack?: ReactNode;
  accuracy?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  sources?: ReactNode;
  probabilities?: Promise<ProbabilityResult | null> | undefined;
  rightNowStation?: ReactNode;
}) {
  const streamed = { dataAge, alerts, avalanche, avalancheText, discussion, sources };
  switch (state.status) {
    case "form":
      return (
        <Ask>
          <NoPointMessage badPoint={Object.keys(state.errors).length > 0} />
        </Ask>
      );
    case "failed":
      return (
        <Ask {...streamed}>
          {state.failure === "rate_limited" ? (
            <FailureMessage failure="rate_limited" retryAfterSeconds={state.retryAfterSeconds} />
          ) : (
            <FailureMessage failure={state.failure} />
          )}
        </Ask>
      );
    case "ready": {
      const view = buildForecastView(state.forecast, now, givenName);
      if (!view.hasData) {
        return (
          <Ask {...streamed}>
            <EmptyState heading="No forecast data">
              No weather model has data for this point right now. Try again later, or try another
              point.
            </EmptyState>
          </Ask>
        );
      }
      return (
        <LiveForecast
          view={view}
          elevationSwitch={elevationSwitch}
          centerFact={centerFact}
          aiSummary={aiSummary}
          saveArea={saveArea}
          snowpackLine={snowpackLine}
          nearby={nearby}
          seasonSnowpack={seasonSnowpack}
          accuracy={accuracy}
          {...streamed}
          probabilities={probabilities}
          rightNowStation={rightNowStation}
        />
      );
    }
  }
}
