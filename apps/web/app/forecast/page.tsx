import type { Metadata } from "next";
import { DangerBlock, ProblemRose } from "./avalanche";
import { HourlyCharts, SnowByDay } from "./charts";
import { AI_PLACEHOLDER, buildForecastView, SAMPLE } from "./sample";

export const metadata: Metadata = {
  title: "Grand Mesa forecast (sample) | Medi",
  description: "A mock forecast screen built from committed sample data, for design review.",
};

// The sample never changes, so the page is built once at build time.
export const dynamic = "force-static";

export default function ForecastPage() {
  const view = buildForecastView(SAMPLE);
  const { avalanche, discussion } = view;
  const elevation = view.forecastElevationFeet.toLocaleString("en-US");
  return (
    <main className="forecast">
      <header className="forecast-head">
        <h1>{view.point.name}</h1>
        <p className="summary">{view.summary}</p>
        <p className="note quiet ai-placeholder">{AI_PLACEHOLDER}</p>
      </header>

      <div className="forecast-columns">
        <div className="forecast-main">
          <section className="snow" aria-labelledby="snow-heading">
            <h2 id="snow-heading">Snow by day</h2>
            <p className="note quiet">
              Bar: lowest to highest model. Dots: NBM, ECMWF, GEM and GFS, left to right.
            </p>
            <SnowByDay days={view.days} />
          </section>

          <section className="hourly-section" aria-labelledby="hourly-heading">
            <h2 id="hourly-heading">Hourly, by model</h2>
            <HourlyCharts hourly={view.hourly} />
          </section>
        </div>

        <div className="forecast-side">
          <section className="danger" aria-labelledby="danger-heading">
            <h2 id="danger-heading">Avalanche danger</h2>
            {avalanche.current ? (
              <>
                <DangerBlock rows={avalanche.danger} />
                <blockquote className="quote">
                  <p>{avalanche.bottomLine}</p>
                </blockquote>
                <p className="note quiet">
                  {avalanche.center.name}, {avalanche.zone}. Issued {avalanche.published}, expires{" "}
                  {avalanche.expires}.{" "}
                  <a href={avalanche.center.url} rel="noreferrer">
                    Read the full forecast
                  </a>
                </p>
              </>
            ) : (
              <p>This avalanche forecast has expired, so no danger rating is shown.</p>
            )}
          </section>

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
                  </div>
                </li>
              ))}
            </ol>
          </section>

          <section className="discussion" aria-labelledby="discussion-heading">
            <h2 id="discussion-heading">Forecast discussion</h2>
            <p className="note quiet">Key messages, word for word.</p>
            <ul className="key-messages">
              {discussion.keyMessages.map((message) => (
                <li key={message}>{message}</li>
              ))}
            </ul>
            <p className="note quiet">
              National Weather Service {discussion.office}, {discussion.productName}. Issued{" "}
              {discussion.issued}.{" "}
              <a href={discussion.url} rel="noreferrer">
                Read the full discussion
              </a>
            </p>
          </section>
        </div>
      </div>

      <section className="sources" aria-labelledby="sources-heading">
        <h2 id="sources-heading">Sources</h2>
        <ul>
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
      </section>

      <footer className="forecast-foot note quiet">
        <p>
          <strong>Sample data</strong> from Grand Mesa on 19 February 2026, at {view.point.latitude}
          , {view.point.longitude}. Forecast elevation: {elevation} ft. The point is at about{" "}
          {view.point.elevationFeet.toLocaleString("en-US")} ft, so these temperatures read too
          warm.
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
      </footer>
    </main>
  );
}
