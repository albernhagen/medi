// The live forecast screen and its other states (MEDI-88). Rendered on the server by page.tsx.
import type { ReactNode } from "react";
import {
  EmptyState,
  ErrorState,
  NotCoveredState,
  TooManyRequestsState,
} from "../../components/states";
import { Cell, Measure } from "../../components/measure";
import { SnowField } from "./charts";
import { FreshnessLine } from "./freshness-line";
import "./freshness.css";
import type { ElevationLine } from "./elevation-lines";
import type { SavedModels } from "./model-lines";
import type { SaveModels } from "./model-lines-session";
import { StreamedSnowField } from "./streamed-snow-field";
import { DayStrip } from "./day-strip-view";
import type { StationReadingResult } from "./right-now";
import { ReadingsTime, RightNow } from "./right-now-view";
import { AreaHead } from "./area-head";
import { AreaNav } from "./area-nav";
import "./area-nav.css";
import { HowToRead } from "./how-to-read";
import "./overview.css";
import type { AreaTab } from "./area-tabs";
import { chooseDay } from "./area-view";
import { ForecasterLink } from "./overview-view";
import { AREA_VIEWS, showsSection, type AreaView } from "./page-sections";
import { SourcesDisclosure } from "./sources-disclosure";
import { MoreForecasts, SourceLine } from "./sources-view";
import { StakeLinkProvider } from "./stake-link";
import { ViewBody, ViewChange } from "./view-change";
import { ViewLink } from "./view-link";
import { FORECAST_CACHE_HOURS, type ForecastFailure, type ForecastState } from "./forecast";
import { probabilityPanel, type ProbabilityPanel, type ProbabilityResult } from "./probabilities";
import { RANGES } from "./hour-by-hour";
import { daysSpan, WATER_LABEL, waterNote } from "./snow-math";
import { SnowTypeWord } from "./snow-type-word";
import { snowTable, stakeHourOn, startHour } from "./stake";
import {
  factorLine,
  NO_ADJUSTMENT,
  type ForecastTotals,
  type SnowTotal,
} from "./terrain-adjustment";
import { length, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import { buildForecastView, PHONE_TABLE_DAYS, type ForecastView } from "./view";

const OPEN_METEO_URL = "https://open-meteo.com/";
const FORECAST_SOURCE = "The weather forecast";

function TotalFigure({
  label,
  total,
  main = false,
  from,
  units,
}: {
  label: string;
  total: SnowTotal;
  main?: boolean;
  from?: string;
  units: UnitSystem;
}) {
  const water = total.water;
  return (
    <div>
      <dt>{label}</dt>
      <dd className={main ? "large-reading" : "second-reading"}>
        <Measure text={`${length(total.snow, { system: units, rounding: "tenths" })} of snow`} />
      </dd>
      {water === null ? null : (
        <dd>
          <Measure
            text={`${WATER_LABEL}: ${length(water, { system: units, kind: "water", rounding: "hundredths" })}`}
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
function SnowTotals({ totals, units }: { totals: ForecastTotals | null; units: UnitSystem }) {
  const adjustment = totals?.adjustment ?? null;
  return (
    <div className="snow-totals">
      {totals ? (
        <>
          <p className="note quiet">
            Total for {daysSpan(totals.days)}: the Average row, added up before rounding.
          </p>
          <dl>
            <TotalFigure label="Raw total" total={totals.raw} units={units} main />
            {adjustment ? (
              <TotalFigure
                label="Adjusted for terrain"
                total={adjustment.total}
                units={units}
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
 * The forecasters' words (MEDI-290): in the Avalanche view the AI suggestions, what the center says
 * and the reports nearby; in the Discussion view what the weather office says (or, for a Canadian
 * point, the town forecast); in the Tomer view what Chris Tomer says. Each streams in on its own. When
 * none has anything to show the block is empty, and CSS hides it.
 */
function Forecasters({
  avalancheText,
  discussion,
  videoSummary,
}: {
  avalancheText: ReactNode;
  discussion: ReactNode;
  videoSummary: ReactNode;
}) {
  if (!avalancheText && !discussion && !videoSummary) return null;
  return (
    <div className="forecast-wrap forecasters">
      {avalancheText}
      {discussion}
      {videoSummary}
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

/** What the sub nav needs, the same in every state of the page. */
interface AreaNavProps {
  shown: AreaView;
  tabs: readonly AreaTab[];
  query: string;
  danger: ReactNode;
}

/** The place in the address. Another one's page starts its sub nav and view afresh. */
function placeIn({ query }: AreaNavProps): string {
  const params = new URLSearchParams(query);
  return `${params.get("latitude")},${params.get("longitude")}`;
}

/** The sub nav, when the point has views to choose from, and the view under it. */
function Views({ nav, name, children }: { nav: AreaNavProps; name: string; children: ReactNode }) {
  return (
    <ViewChange key={placeIn(nav)} current={nav.shown}>
      {nav.tabs.length > 1 ? (
        <AreaNav tabs={nav.tabs} query={nav.query} danger={nav.danger} name={name} />
      ) : null}
      <ViewBody>{children}</ViewBody>
    </ViewChange>
  );
}

/** The list in Sources. The key keeps another view's late lines from holding this one's back. */
function SourceList({ nav, children }: { nav: AreaNavProps; children: ReactNode }) {
  return (
    <ul key={`${placeIn(nav)} ${nav.shown}`} className="sources" aria-labelledby="sources-heading">
      {children}
    </ul>
  );
}

/** The footer: Sources, closed until asked for, then what always shows. */
function Foot({ children, credit }: { children: ReactNode; credit?: ReactNode }) {
  return (
    <footer id="sources" className="forecast-foot">
      <div className="forecast-wrap">
        <SourcesDisclosure>{children}</SourcesDisclosure>
        {credit}
      </div>
    </footer>
  );
}

/**
 * The page frame for everything that isn't a forecast, in the forecast's order: a heading, the sub
 * nav when the point has views, warnings, avalanche danger, the message, the forecasters' words, the
 * measured snow, the map and the sources. The page passes only the parts of the view shown.
 */
function Ask({
  children: message,
  nav,
  dataAge,
  elevationSwitch,
  byElevation,
  alerts,
  avalanche,
  avalancheText,
  discussion,
  videoSummary,
  lower,
  sources,
}: {
  children: ReactNode;
  nav?: AreaNavProps;
  dataAge?: ReactNode;
  /** The switch, or the table of the elevations: another one's forecast may load when this one didn't. */
  elevationSwitch?: ReactNode;
  byElevation?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  videoSummary?: ReactNode;
  lower?: ReactNode;
  sources?: ReactNode;
}) {
  const view = (
    <>
      {alerts}
      {avalanche ? <div className="forecast-wrap forecast-top">{avalanche}</div> : null}
      {message}
      {byElevation ? <div className="forecast-wrap forecast-elevations">{byElevation}</div> : null}
      <Forecasters
        avalancheText={avalancheText}
        discussion={discussion}
        videoSummary={videoSummary}
      />
      {lower ? <div className="forecast-wrap forecast-lower">{lower}</div> : null}
    </>
  );
  return (
    <main className="forecast">
      <div className="forecast-wrap forecast-intro">
        <header className="forecast-head">
          <h1>Forecast</h1>
          {dataAge}
          {elevationSwitch && !byElevation ? (
            <div className="elevations">{elevationSwitch}</div>
          ) : null}
        </header>
      </div>
      {nav ? (
        <Views nav={nav} name="Forecast">
          {view}
        </Views>
      ) : (
        <div className="area-view">{view}</div>
      )}
      {nav && sources ? (
        <Foot>
          <SourceList nav={nav}>{sources}</SourceList>
        </Foot>
      ) : null}
    </main>
  );
}

/**
 * The stake's first hour: the last hour of the snowiest of the first 3 days, the shortest range, so
 * it is inside whichever range the reader has chosen (MEDI-301). A day chosen in another view comes
 * first (MEDI-706).
 */
function fieldStart(view: ForecastView, day: string | null): number {
  const chosen = day === null ? null : stakeHourOn(view.hourly.times, day);
  return chosen ?? startHour(view.hourly.times, view.fieldDays.slice(0, RANGES[0]));
}

/**
 * The snow field. With probabilities on the way, the model lines show at once and the same field
 * draws the likely range and the chance rows when they arrive (MEDI-654).
 */
function FieldSlot({
  view,
  day,
  panel,
  retryProbabilities,
  elevationSwitch,
  otherElevations,
  savedModels,
  saveModels,
}: Pick<
  Parts,
  "retryProbabilities" | "elevationSwitch" | "otherElevations" | "savedModels" | "saveModels"
> & {
  view: ForecastView;
  /** The day chosen in another view, or null. */
  day: string | null;
  panel?: Promise<ProbabilityPanel> | undefined;
}) {
  const field = {
    hourly: view.hourly,
    days: view.fieldDays,
    start: fieldStart(view, day),
    startDay: day,
    nights: view.nights,
    light: view.light,
    elevation: view.elevation,
    forecastAt: view.forecastAt,
    elevationSwitch,
    savedModels,
    saveModels,
  };
  if (!panel) return <SnowField {...field} />;
  // The key starts a new field for a new point, so it never shows the last point's bands.
  return (
    <StreamedSnowField
      key={view.coordinates}
      {...field}
      panel={panel}
      load={retryProbabilities}
      zone={view.timeZone}
      otherElevations={otherElevations}
    />
  );
}

/** What the page passes for a forecast: the parts of the view shown, and what every view has. */
interface Parts {
  /** Keeps this forecast as the last one opened (MEDI-645). */
  remember?: ReactNode;
  kept?: ReactNode;
  /** A saved area's elevation switch: in Charts over the charts, in every other view in the header. */
  elevationSwitch?: ReactNode;
  /** Where another elevation's numbers come from, while one is shown; under the header's switch. */
  elevationNote?: string | null;
  byElevation?: ReactNode;
  /** The other elevations' snow totals. Never rejects: a failure is no lines. */
  otherElevations?: Promise<readonly ElevationLine[]> | undefined;
  manage?: ReactNode;
  /** The saved area is on a place of the user's own. */
  custom?: boolean | undefined;
  saveArea?: ReactNode;
  aiSummary?: ReactNode;
  snowpackLine?: ReactNode;
  nearby?: ReactNode;
  maps?: ReactNode;
  seasonSnowpack?: ReactNode;
  history?: ReactNode;
  accuracy?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  videoSummary?: ReactNode;
  sources?: ReactNode;
  probabilities?: Promise<ProbabilityResult | null> | undefined;
  /** Asks for the probabilities once more, for "Try again" in Charts (MEDI-654). */
  retryProbabilities?: (() => Promise<ProbabilityResult | null>) | undefined;
  /** The account's choice of models for the charts (MEDI-428), and what saves a new one. */
  savedModels?: SavedModels | null | undefined;
  saveModels?: SaveModels | undefined;
  rightNowSnow?: ReactNode;
  /** The nearest station's reading, for the time under the readings; null when it isn't asked for. */
  rightNowStation?: Promise<StationReadingResult | null> | null;
}

export function LiveForecast({
  view,
  now,
  nav,
  day,
  remember,
  kept,
  elevationSwitch,
  elevationNote,
  byElevation,
  otherElevations,
  manage,
  custom,
  saveArea,
  aiSummary,
  snowpackLine,
  nearby,
  maps,
  seasonSnowpack,
  history,
  accuracy,
  alerts,
  avalanche,
  avalancheText,
  discussion,
  videoSummary,
  sources,
  probabilities,
  retryProbabilities,
  savedModels,
  saveModels,
  rightNowSnow,
  rightNowStation = null,
}: Parts & {
  view: ForecastView;
  now: Date;
  nav: AreaNavProps;
  /** The day in the address, before it is checked against the forecast's. */
  day: string | null;
}) {
  const { shown } = nav;
  const chosen = chooseDay(
    day,
    view.fieldDays.map((d) => d.date),
  );
  const metric = view.units === "metric";
  const table = snowTable(view.tableDays, view.units);
  // The field's likely range. A rejected promise would reach the browser as an error, so it becomes a
  // failed panel here.
  const panel = probabilities?.then(
    (result) => probabilityPanel(result, view.hourly.times, view.forecastAt, view.timeZone),
    () => probabilityPanel(null, view.hourly.times),
  );
  const stakeDate = view.hourly.times[fieldStart(view, chosen)]?.slice(0, 10) ?? null;
  const byModel = (
    <section id="by-model" className="by-model" aria-labelledby="by-model-heading">
      <h2 id="by-model-heading">Snow by model</h2>
      {view.forecastAt ? (
        <p className="note quiet">
          <FreshnessLine what="Weather forecast from" at={view.forecastAt} />
        </p>
      ) : null}
      <HowToRead>
        <p>{waterNote(view.units)} A dash means the model has no full day of data.</p>
      </HowToRead>
      <table className="snow-table">
        {/* The key to the table's two numbers, so it stays in view. */}
        <caption className="note quiet">
          Each model&apos;s snow by day. Under it, in quiet text: {WATER_LABEL}.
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
      <SnowTotals totals={view.totals} units={view.units} />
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
  const danger = showsSection(shown, "avalanche") ? avalanche : null;
  const storm = showsSection(shown, "snow") ? (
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
      {view.storm.detail ? (
        <p className="storm-detail">
          <Measure text={view.storm.detail} />
        </p>
      ) : null}
      {view.storm.more ? (
        <p className="note quiet">
          <Measure text={view.storm.more} />
        </p>
      ) : null}
      {aiSummary}
      <p className="link-line link-row">
        <ViewLink
          query={nav.query}
          view="charts"
          section={elevationSwitch ? "by-elevation" : "hourly"}
        >
          Hour by hour, by elevation and by model
        </ViewLink>
        <ForecasterLink {...nav} view="discussion" />
        <ForecasterLink {...nav} view="tomer" />
      </p>
    </section>
  ) : null;
  const modelTable = showsSection(shown, "by-model") ? byModel : null;
  // Every view runs from decision to detail (MEDI-290, MEDI-707): warnings, the readings for now,
  // danger beside the next storm, the 14 days, the snow field, the tables, the forecasters' words,
  // then the lines to other views. page-sections.ts says which view has which section; the page
  // passes null for the parts it streams in for other views.
  return (
    <main className={metric ? "forecast forecast-metric" : "forecast"}>
      {remember}
      <div className="forecast-wrap forecast-intro">
        <AreaHead
          name={view.name}
          custom={custom}
          facts={[
            `${view.elevationApproximate ? "About " : ""}${view.elevationText}`,
            ...(view.place ? [view.place] : []),
          ]}
          address={view.address}
          loadedAt={now.toISOString()}
          forecastAt={view.forecastAt}
          manage={manage}
          save={saveArea}
        >
          {/* Charts has the switch over its charts and the note in "By elevation". */}
          {elevationSwitch && shown !== "charts" ? (
            <div className="elevations">
              {elevationSwitch}
              {elevationNote ? (
                <p className="note quiet elevation-note">
                  <Measure text={elevationNote} />
                </p>
              ) : null}
            </div>
          ) : null}
          {view.stale ? (
            <p className="note quiet">
              This forecast is more than {FORECAST_CACHE_HOURS} hours old. Medi couldn&apos;t get a
              newer one from Open-Meteo.
            </p>
          ) : null}
        </AreaHead>
      </div>

      <Views nav={nav} name={view.name}>
        {alerts}

        {shown === "overview" ? (
          <RightNow
            readings={view.rightNow}
            snow={rightNowSnow}
            time={
              <ReadingsTime
                station={rightNowStation}
                forecastAt={view.rightNow.length > 0 ? view.forecastAt : null}
                now={now}
                zone={view.timeZone}
              />
            }
          />
        ) : null}

        {danger || storm ? (
          <div className="forecast-wrap forecast-top">
            {danger}
            {storm}
          </div>
        ) : null}

        {showsSection(shown, "days") ? (
          <div className="forecast-wrap forecast-days">
            <DayStrip
              cards={view.dayCards}
              sun={view.sunTimes}
              chosen={stakeDate}
              query={nav.query}
              units={view.units}
            />
          </div>
        ) : null}

        {byElevation ? (
          <div className="forecast-wrap forecast-elevations">{byElevation}</div>
        ) : null}

        {/* The day the stake is left on goes in the address, for the other views (MEDI-706). */}
        {showsSection(shown, "hourly") ? (
          <StakeLinkProvider key={view.coordinates} initialDate={stakeDate}>
            <section id="hourly" className="snow-field" aria-labelledby="field-heading">
              <div className="forecast-wrap">
                {/* The field draws its own heading, with the choice of days beside it (MEDI-301). */}
                <FieldSlot
                  view={view}
                  day={chosen}
                  panel={panel}
                  retryProbabilities={retryProbabilities}
                  elevationSwitch={elevationSwitch}
                  otherElevations={otherElevations}
                  savedModels={savedModels}
                  saveModels={saveModels}
                />
              </div>
            </section>
          </StakeLinkProvider>
        ) : null}

        {modelTable || seasonSnowpack || nearby || maps || history || accuracy ? (
          <div className="forecast-wrap forecast-lower">
            {modelTable}
            {seasonSnowpack}
            {nearby}
            {maps}
            {history}
            {accuracy}
          </div>
        ) : null}

        <Forecasters
          avalancheText={avalancheText}
          discussion={discussion}
          videoSummary={videoSummary}
        />

        {snowpackLine}
        {/* In the view, so a press on another tab stops a copy being made of the loading shapes. */}
        {kept}
      </Views>

      <Foot
        credit={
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
        }
      >
        <SourceList nav={nav}>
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
            , because Open-Meteo assumes 7 {metric ? "centimetres" : "inches"} of snow to 1 of
            water.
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
        </SourceList>
        <MoreForecasts links={view.sourceLinks.more} />
        <p className="foot-quiet">
          Forecast for {view.coordinates}, at {view.elevationApproximate ? "about " : ""}
          <Measure text={view.elevationText} />. Times are in {view.timeZone}.
        </p>
        {/* A saved area has its full address in Manage. */}
        {manage ? null : <p className="foot-quiet">The place in full: {view.address}.</p>}
        {view.elevationApproximate ? (
          <p className="foot-quiet">
            The elevation is from Open-Meteo&apos;s 90 m elevation model, because USGS didn&apos;t
            answer. On steep ground it can be{" "}
            {metric ? "a hundred metres or more" : "hundreds of feet"} off.
          </p>
        ) : null}
      </Foot>
    </main>
  );
}

/**
 * What /forecast shows for one state, in one view (MEDI-706). Split from the page so tests render
 * it without the API. `shown` is the view, `tabs` the views this point has and `query` the address's
 * query, which every link between views keeps. `day` is the day chosen on the stake, from the
 * address. `danger` is today's danger beside the Avalanche link. The page passes the parts it
 * streams in for the view shown, and null for the rest:
 * - `alerts`: on Overview a line for each warning in effect, in the Avalanche view the weather
 *   warnings' full text.
 * - `discussion` (Discussion): the weather office's words or the town forecast.
 * - `videoSummary` (Tomer): what Chris Tomer says.
 * - `avalanche`: the danger, short on Overview and in full in the Avalanche view.
 * - `avalancheText` (Avalanche): the AI suggestions, the center's words and the reports nearby.
 * - `aiSummary`, `snowpackLine` and `rightNowSnow` (Overview): a saved area's AI summary (MEDI-186),
 *   the season's percent of normal (MEDI-476) and the snow on the ground (MEDI-299), with
 *   `rightNowStation` for that reading's time (MEDI-756).
 * - `probabilities` (Charts): the ensemble answer the snow field waits for on its own, and
 *   `retryProbabilities`, which asks for it again.
 * - `nearby` and `seasonSnowpack` (Snowpack): the stations and places (MEDI-306), and the season.
 * - `maps` (Maps): NOAA's snow, the stations and the avalanche zones on a map (MEDI-811), also while
 *   there is no weather forecast.
 * - `history` and `accuracy` (History): the danger and problems of past days (MEDI-701), and the forecast
 *   accuracy table (MEDI-346).
 * Every view has `sources`, the streamed lines in Sources for what it asked for (MEDI-425), and the
 * header: `givenName` is the saved area's name or the link's (see headingName), `manage` a saved
 * area's controls, `custom` its tag, `saveArea` the button for a place that isn't saved, `elevationSwitch` a saved
 * area's elevations, which Charts has over its charts instead, under `byElevation`, the table of them
 * (MEDI-653). `dataAge` is the line with Refresh when there is no forecast.
 * `remember` and `kept` draw nothing: they keep a forecast with data as the last one opened
 * (MEDI-645), and a copy of the page for when there is no connection (MEDI-651).
 */
export function ForecastScreen({
  state,
  now,
  shown = "overview",
  tabs = AREA_VIEWS.map((view) => ({ view, has: true })),
  query = "",
  day = null,
  danger = null,
  givenName = null,
  dataAge = null,
  units = UNIT_SYSTEM,
  ...parts
}: Parts & {
  state: ForecastState;
  now: Date;
  shown?: AreaView;
  tabs?: readonly AreaTab[];
  query?: string;
  day?: string | null;
  danger?: ReactNode;
  givenName?: string | null;
  dataAge?: ReactNode;
  /** What the account reads Medi in. */
  units?: UnitSystem;
}) {
  const nav = { shown, tabs, query, danger };
  const { alerts, avalanche, avalancheText, discussion, videoSummary, sources } = parts;
  const { elevationSwitch, byElevation } = parts;
  const words = { avalancheText, discussion, videoSummary };
  const elevations = { elevationSwitch, byElevation };
  const streamed = { nav, dataAge, ...elevations, alerts, avalanche, ...words, sources };
  switch (state.status) {
    case "form":
      return (
        <Ask>
          <NoPointMessage badPoint={Object.keys(state.errors).length > 0} />
        </Ask>
      );
    case "failed":
      return (
        <Ask {...streamed} lower={parts.maps}>
          {state.failure === "rate_limited" ? (
            <FailureMessage failure="rate_limited" retryAfterSeconds={state.retryAfterSeconds} />
          ) : (
            <FailureMessage failure={state.failure} />
          )}
        </Ask>
      );
    case "ready": {
      const view = buildForecastView(state.forecast, now, givenName, units);
      if (!view.hasData) {
        const { nearby, seasonSnowpack, maps, history, accuracy } = parts;
        const lower =
          nearby || seasonSnowpack || maps || history || accuracy ? (
            <>
              {seasonSnowpack}
              {nearby}
              {maps}
              {history}
              {accuracy}
            </>
          ) : null;
        return (
          <Ask {...streamed} lower={lower}>
            <EmptyState heading="No forecast data">
              No weather model has data for this point right now. Try again later, or try another
              point.
            </EmptyState>
          </Ask>
        );
      }
      return <LiveForecast view={view} now={now} nav={nav} day={day} {...parts} />;
    }
  }
}
