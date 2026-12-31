// The benchmark page's body (MEDI-369): for each benchmark site, how each model's water forecast
// compared with the station's measured water, by days ahead. A site with nothing to score says so
// in one sentence instead of a table of zeros. Server-rendered.
import { tooManyRequestsText } from "../../lib/rate-limit";
import { DAYS_AHEAD, siteView, type BenchmarkResult, type SiteView } from "./benchmark";

function aheadText(days: number): string {
  return `${days} ${days === 1 ? "day" : "days"} ahead`;
}

function Site({ view }: { view: SiteView }) {
  const headingId = `benchmark-${view.id}`;
  return (
    <section className="benchmark-site" aria-labelledby={headingId}>
      <h2 id={headingId}>{view.name}</h2>
      {view.kind === "message" ? (
        <p role={view.alert ? "alert" : undefined}>{view.text}</p>
      ) : (
        <>
          <p className="muted">
            {view.station}, {view.period}.{" "}
            <a className="standalone-link" href={view.url} rel="noreferrer">
              Station page
            </a>
          </p>
          {view.attribution ? <p className="muted">{view.attribution}</p> : null}
          <table className="snow-table benchmark-table">
            <caption className="visually-hidden">
              Forecast water as a share of measured water at {view.name}, by model and days ahead
            </caption>
            <thead>
              <tr>
                <th scope="col">Model</th>
                {DAYS_AHEAD.map((days) => (
                  <th scope="col" key={days}>
                    {aheadText(days)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {view.rows.map((row) => (
                <tr key={row.id}>
                  <th scope="row">{row.name}</th>
                  {row.cells.map((cell, i) => (
                    <td key={DAYS_AHEAD[i]}>
                      {cell.main}
                      {cell.detail ? <span className="benchmark-detail">{cell.detail}</span> : null}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </section>
  );
}

export function BenchmarkView({ result }: { result: BenchmarkResult }) {
  return (
    <main className="areas benchmark">
      <h1>Benchmark sites</h1>
      <p className="muted">
        How each weather model&apos;s water forecast (rain and snow as water) compared with what the
        nearest snow station measured over the last 60 days. 100% is right; above 100% the model
        forecast too much, below it too little. Days with no measurement are left out.
      </p>
      {result.ok ? (
        result.scores.sites.length === 0 ? (
          <p>No benchmark sites are set up.</p>
        ) : (
          result.scores.sites.map((site) => <Site key={site.id} view={siteView(site)} />)
        )
      ) : (
        <section className="state-message" role="alert">
          <p>
            {result.failure === "rate_limited"
              ? tooManyRequestsText(result.retryAfterSeconds)
              : "The benchmark scores didn't load. Reload the page in a few minutes."}
          </p>
        </section>
      )}
    </main>
  );
}
