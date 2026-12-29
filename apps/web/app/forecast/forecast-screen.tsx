// The live forecast screen and its other states (MEDI-88). Rendered on the server by page.tsx.
import type { ReactNode } from "react";
import { EmptyState, ErrorState, NotCoveredState } from "../../components/states";
import { PointForm } from "../point-form";
import { SnowField, type ProbabilityPanel } from "./charts";
import { StreamedSnowField } from "./streamed-snow-field";
import type { ForecastFailure, ForecastState } from "./forecast";
import { probabilityFailureText, toProbabilityView, type ProbabilityResult } from "./probabilities";
import { snowTable, startHour } from "./stake";
import { buildForecastView, PHONE_TABLE_DAYS, type ForecastView } from "./view";

const OPEN_METEO_URL = "https://open-meteo.com/";
const FORECAST_SOURCE = "The weather forecast";

/** A dash for a missing value, heard as "no data", so it never reads as 0. */
function Cell({ text }: { text: string | null }) {
  if (text !== null) return <>{text}</>;
  return (
    <>
      <span aria-hidden="true">—</span>
      <span className="visually-hidden">no data</span>
    </>
  );
}

/** A separate message for each reason the forecast didn't come back. */
export function FailureMessage({ failure }: { failure: ForecastFailure }) {
  switch (failure) {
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

/** The page frame for everything that isn't a forecast: a heading, the message and the form. */
function Ask({
  state,
  children,
  alerts,
  avalanche,
  avalancheText,
  discussion,
  sources,
}: {
  state: ForecastState;
  children?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  sources?: ReactNode;
}) {
  const errors = state.status === "form" ? state.errors : {};
  return (
    <main className="forecast">
      <div className="forecast-wrap forecast-top">
        <header className="forecast-head">
          <h1>Forecast</h1>
          {children ? null : (
            <p>Enter a latitude and longitude to see every weather model&apos;s forecast.</p>
          )}
        </header>
        {avalanche}
      </div>
      {alerts}
      {children}
      {avalancheText ? (
        <div className="forecast-wrap forecast-lower">
          <div className="forecast-left">{avalancheText}</div>
        </div>
      ) : null}
      <div className="forecast-wrap forecast-ask">
        <PointForm input={state.input} errors={errors} />
      </div>
      {discussion}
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
  if (!result.ok) return { status: "failed", message: probabilityFailureText(result.failure) };
  const view = toProbabilityView(result.probabilities, times);
  return view
    ? { status: "ready", view }
    : { status: "failed", message: probabilityFailureText("out_of_step") };
}

/**
 * The snow field. With probabilities on the way, the models view shows at once and the same field
 * gains its Probability choice when they arrive. Without them there is no choice.
 */
function FieldSlot({
  view,
  probabilities,
}: {
  view: ForecastView;
  probabilities?: Promise<ProbabilityResult | null> | undefined;
}) {
  const field = {
    hourly: view.hourly,
    days: view.fieldDays,
    start: startHour(view.hourly.times, view.fieldDays),
    modelKey: (
      <ul className="model-key" aria-label="Models">
        {view.named.map((model) => (
          <li key={model.id}>
            <span className={`swatch model-${model.key}`} aria-hidden="true" />
            {model.name}
          </li>
        ))}
        <li className="field-quiet">{view.shading}</li>
      </ul>
    ),
  };
  if (!probabilities) return <SnowField {...field} />;
  // A rejected promise would reach the browser as an error, so it becomes a failed panel here.
  const panel = probabilities.then(
    (result) => probabilityPanel(result, view.hourly.times),
    () => probabilityPanel(null, view.hourly.times),
  );
  // The key starts a new field for a new point, so it never shows the last point's bands.
  return <StreamedSnowField key={view.coordinates} {...field} panel={panel} />;
}

export function LiveForecast({
  view,
  aiSummary,
  saveArea,
  measuredDepth,
  alerts,
  avalanche,
  avalancheText,
  discussion,
  sources,
  probabilities,
}: {
  view: ForecastView;
  aiSummary?: ReactNode;
  saveArea?: ReactNode;
  measuredDepth?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  sources?: ReactNode;
  probabilities?: Promise<ProbabilityResult | null> | undefined;
}) {
  const table = snowTable(view.tableDays);
  const byModel = (
    <section className="by-model" aria-labelledby="by-model-heading">
      <h2 id="by-model-heading">Snow by model</h2>
      <table className="snow-table">
        <caption className="note quiet">
          Each model&apos;s snow by day, in inches, with its water below it: rain and snow as water,
          in inches. A dash means the model has no full day of data.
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
            <tr key={row.name} className={row.key === "median" ? "median-row" : undefined}>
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
      <details className="snow-math">
        <summary>{view.snowMath.title}</summary>
        {view.snowMath.paragraphs.map((text) => (
          <p key={text}>{text}</p>
        ))}
      </details>
    </section>
  );
  return (
    <main className="forecast">
      <div className="forecast-wrap forecast-top">
        <header className="forecast-head">
          <h1>{view.name}</h1>
          {view.region ? <p className="quiet">{view.region}</p> : null}
          <p className="summary">{view.summary}</p>
          {aiSummary}
          {saveArea}
          {view.stale && view.fetched ? (
            <p className="note quiet">
              This data was fetched from Open-Meteo {view.fetched.text}, more than an hour ago. Medi
              couldn&apos;t get newer data.
            </p>
          ) : null}
        </header>
        {avalanche}
      </div>

      {alerts}

      <section className="snow-field" aria-labelledby="field-heading">
        <div className="forecast-wrap">
          <h2 id="field-heading">Snow, hour by hour</h2>
          <p className="field-quiet">Drag the snow stake to read every chart at that hour.</p>
          <FieldSlot view={view} probabilities={probabilities} />
        </div>
      </section>

      {measuredDepth}

      <div className="forecast-wrap forecast-lower">
        {avalancheText ? (
          <>
            <div className="forecast-left">{avalancheText}</div>
            <div className="forecast-right">{byModel}</div>
          </>
        ) : (
          byModel
        )}
      </div>

      {discussion}

      <footer className="forecast-foot">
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
            {sources}
          </ul>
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
 * streams in on its own. `alerts` (above the snow field) and `sources` (a line in Sources) are the
 * Canadian page's other streamed parts. `avalanche` (the danger section beside the summary) and
 * `avalancheText` (the center's words beside the table) are the page's avalanche forecast, from
 * one call of their own. `probabilities` is the ensemble answer the snow field
 * waits for on its own. `saveArea` is the "Save this area" link under the summary (MEDI-97).
 * `aiSummary` is a saved area's AI summary section under the summary sentence (MEDI-186); it shows
 * only with a forecast, so the other states never ask for it. `measuredDepth` is a US point's
 * measured snow depth section under the snow field (MEDI-192); it too shows only with a forecast.
 */
export function ForecastScreen({
  state,
  now,
  aiSummary = null,
  saveArea = null,
  measuredDepth = null,
  alerts = null,
  avalanche = null,
  avalancheText = null,
  discussion = null,
  sources = null,
  probabilities,
}: {
  state: ForecastState;
  now: Date;
  aiSummary?: ReactNode;
  saveArea?: ReactNode;
  measuredDepth?: ReactNode;
  alerts?: ReactNode;
  avalanche?: ReactNode;
  avalancheText?: ReactNode;
  discussion?: ReactNode;
  sources?: ReactNode;
  probabilities?: Promise<ProbabilityResult | null> | undefined;
}) {
  const streamed = { alerts, avalanche, avalancheText, discussion, sources };
  switch (state.status) {
    case "form":
      return <Ask state={state} />;
    case "failed":
      return (
        <Ask state={state} {...streamed}>
          <FailureMessage failure={state.failure} />
        </Ask>
      );
    case "ready": {
      const view = buildForecastView(state.forecast, now);
      if (!view.hasData) {
        return (
          <Ask state={state} {...streamed}>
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
          aiSummary={aiSummary}
          saveArea={saveArea}
          measuredDepth={measuredDepth}
          {...streamed}
          probabilities={probabilities}
        />
      );
    }
  }
}
