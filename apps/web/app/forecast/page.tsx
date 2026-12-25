import type { Metadata } from "next";
import { Suspense } from "react";
import { DangerBlock, ProblemRose } from "./avalanche";
import { SnowField } from "./charts";
import { AI_PLACEHOLDER, buildForecastView, SAMPLE } from "./sample";
import { snowTable, startHour } from "./stake";
import { StatePreview } from "./state-preview";

export const metadata: Metadata = {
  title: "Grand Mesa forecast (sample) | Medi",
  description: "A mock forecast screen built from committed sample data, for design review.",
};

// The sample never changes, so the page is built once at build time.
export const dynamic = "force-static";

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

export default function ForecastPage() {
  const view = buildForecastView(SAMPLE);
  const elevation = view.forecastElevationFeet.toLocaleString("en-US");
  const table = snowTable(view.days);
  const content = forecast(view, table, elevation);
  return (
    <main className="forecast">
      {/* The page is built once, so the preview reads the query on the client. Until it has, the
          static HTML is the full forecast. */}
      <Suspense fallback={content}>
        <StatePreview>{content}</StatePreview>
      </Suspense>
    </main>
  );
}

function forecast(
  view: ReturnType<typeof buildForecastView>,
  table: ReturnType<typeof snowTable>,
  elevation: string,
) {
  const { avalanche, discussion } = view;
  return (
    <>
      <div className="forecast-wrap forecast-top">
        <header className="forecast-head">
          <h1>{view.point.name}</h1>
          <p className="summary">{view.summary}</p>
          <p className="quiet ai-placeholder">{AI_PLACEHOLDER}</p>
        </header>

        <section className="danger" aria-labelledby="danger-heading">
          <h2 id="danger-heading">Avalanche danger</h2>
          {avalanche.current ? (
            <>
              <DangerBlock rows={avalanche.danger} />
              {avalanche.tomorrow ? (
                <p>
                  <strong>Tomorrow:</strong> {avalanche.tomorrow}.
                </p>
              ) : null}
              <p className="note quiet">
                {avalanche.center.name}. Expires {avalanche.expires}.
              </p>
            </>
          ) : (
            <p>This avalanche forecast has expired, so no danger rating is shown.</p>
          )}
        </section>
      </div>

      <section className="snow-field" aria-labelledby="field-heading">
        <div className="forecast-wrap">
          <h2 id="field-heading">Snow, hour by hour</h2>
          <p className="field-quiet">Drag the snow stake to read each model at that hour.</p>
          <ul className="model-key" aria-label="Models">
            {(["nbm", "ecmwf", "gem", "gfs"] as const).map((key) => (
              <li key={key}>
                <span className={`swatch model-${key}`} aria-hidden="true" />
                {key.toUpperCase()}
              </li>
            ))}
            <li className="field-quiet">
              Shading: lowest to highest of all seven models. Dotted line: their middle.
            </li>
          </ul>
          <SnowField
            hourly={view.hourly}
            days={view.days}
            start={startHour(view.hourly.times, view.days)}
          />
        </div>
      </section>

      <div className="forecast-wrap forecast-lower">
        <div className="forecast-left">
          {avalanche.current ? (
            <section className="center-quote" aria-labelledby="quote-heading">
              <h2 id="quote-heading">From the avalanche center</h2>
              <blockquote className="quote">
                <p>“{avalanche.bottomLine}”</p>
              </blockquote>
              {avalanche.discussion.length > 0 ? (
                <div className="full-text">
                  {avalanche.discussion.map((paragraph, i) => (
                    <p key={i}>{paragraph}</p>
                  ))}
                </div>
              ) : null}
              <p className="note quiet">
                {avalanche.author ? `${avalanche.author}, ` : ""}
                {avalanche.center.name}, {avalanche.zone}. Issued {avalanche.published}, expires{" "}
                {avalanche.expires}.{" "}
                <a href={avalanche.center.url} rel="noreferrer">
                  Original forecast
                </a>
              </p>
              {avalanche.discussion.length > 0 ? null : (
                <p>
                  <a href={avalanche.center.url} rel="noreferrer">
                    Read any longer discussion on the center&apos;s site
                  </a>
                  . None came with this forecast.
                </p>
              )}
            </section>
          ) : null}

          <section className="problems" aria-labelledby="problems-heading">
            <h2 id="problems-heading">Avalanche problems</h2>
            <ol className="problem-list">
              {avalanche.problems.map((problem) => (
                <li key={problem.rank} className="problem">
                  <ProblemRose problem={problem} />
                  <div>
                    <h3>{problem.name}</h3>
                    <p>
                      {problem.likelihood}. {problem.size}.
                    </p>
                    <p className="note quiet">Where: {problem.locationText}.</p>
                    {problem.notes.map((note, i) => (
                      <p key={i}>{note}</p>
                    ))}
                  </div>
                </li>
              ))}
            </ol>
          </section>
        </div>

        <div className="forecast-right">
          <section className="by-model" aria-labelledby="by-model-heading">
            <h2 id="by-model-heading">Snow by model</h2>
            <table className="snow-table">
              <caption className="note quiet">
                Each model&apos;s snow by day, in inches. A dash means the model&apos;s run ended
                before the day did.
              </caption>
              <thead>
                <tr>
                  <th scope="col">Model</th>
                  {view.days.map((day) => (
                    <th key={day.date} scope="col">
                      <abbr title={day.dayName}>{day.dayName.slice(0, 3)}</abbr>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {table.map((row) => (
                  <tr key={row.name}>
                    <th scope="row">{row.name}</th>
                    {row.cells.map((cell, i) => (
                      <td key={view.days[i]!.date}>
                        <Cell text={cell} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        </div>
      </div>

      <section className="forecast-wrap discussion" aria-labelledby="discussion-heading">
        <h2 id="discussion-heading">Forecast discussion</h2>
        <p className="note quiet">
          The full text, word for word, from National Weather Service {discussion.office}. Issued{" "}
          {discussion.issued}.{" "}
          <a href={discussion.url} rel="noreferrer">
            Original discussion
          </a>
        </p>
        {discussion.sections.map((section, i) => (
          <div key={i} className="discussion-part">
            <div>
              <h3>{section.title}</h3>
              {section.period ? <p className="note quiet">{section.period}</p> : null}
              {section.issued ? <p className="note quiet">{section.issued}</p> : null}
            </div>
            <div className="full-text">
              {section.paragraphs.map((paragraph, k) => (
                <p key={k}>{paragraph}</p>
              ))}
            </div>
          </div>
        ))}
      </section>

      <footer className="forecast-foot">
        <div className="forecast-wrap">
          <h2 id="sources-heading">Sources</h2>
          <ul className="sources" aria-labelledby="sources-heading">
            <li>
              <a href="https://open-meteo.com/" rel="noreferrer">
                Open-Meteo
              </a>
              : NBM, ECMWF, GEM, GFS, GraphCast, AIFS and NAM hourly forecasts.
            </li>
            <li>
              <a href={avalanche.center.url} rel="noreferrer">
                {avalanche.center.name}
              </a>
              : avalanche forecast for {avalanche.zone}, through avalanche.org.
            </li>
            <li>
              <a href={discussion.url} rel="noreferrer">
                National Weather Service {discussion.office}
              </a>
              : {discussion.productName}.
            </li>
          </ul>
          <p className="foot-quiet">
            <strong>Sample data</strong> from Grand Mesa on 19 February 2026, at{" "}
            {view.point.latitude}, {view.point.longitude}. Forecast elevation: {elevation} ft. The
            point is at about {view.point.elevationFeet.toLocaleString("en-US")} ft, so these
            temperatures read too warm.
          </p>
          <p>
            Weather data by{" "}
            <a href="https://open-meteo.com/" rel="noreferrer">
              Open-Meteo.com
            </a>
            ,{" "}
            <a href="https://creativecommons.org/licenses/by/4.0/" rel="noreferrer">
              CC BY 4.0
            </a>
            .
          </p>
        </div>
      </footer>
    </>
  );
}
