// Avalanche Canada's public reports near a Canadian point (MEDI-77), the last section of
// the Avalanche view (MEDI-707). Server components. Titles and comments are strangers' plain text: React renders them as text,
// never as HTML, and CSS breaks long words so nothing scrolls sideways at 360 px. No danger colours
// here (design.md, Colour). The section streams in from its own API call, apart from the forecast.
import { Suspense, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import {
  MIN_URL,
  reportsShown,
  type PublicReportsResult,
  type ReportShown,
  type ReportsShown,
} from "./avalanche-reports";

type Result = Promise<PublicReportsResult | null>;

function Report({ report }: { report: ReportShown }) {
  return (
    <li className="report">
      <p className="note quiet">
        {report.day}. {report.distance}.
      </p>
      <h3>{report.title}</h3>
      {report.context ? <p className="note quiet">{report.context}</p> : null}
      {report.sawAvalanche ? (
        <>
          <p className="note">Avalanche seen</p>
          {report.avalanches.length > 0 ? (
            <ul className="report-avalanches">
              {report.avalanches.map((a, i) => (
                <li key={i}>{a}.</li>
              ))}
            </ul>
          ) : null}
        </>
      ) : null}
      {report.instability ? <p>{report.instability}.</p> : null}
      {report.comments ? <p className="quoted-text">{report.comments}</p> : null}
    </li>
  );
}

function ReportsFrame({ children }: { children: ReactNode }) {
  return (
    <section className="avalanche-reports" aria-labelledby="reports-heading">
      <h2 id="reports-heading">Public reports nearby</h2>
      <p className="note quiet">
        What members of the public saw in the last 7 days within 31 miles (50 km), as they posted it
        to Avalanche Canada&apos;s{" "}
        <a href={MIN_URL} rel="noreferrer">
          Mountain Information Network
        </a>
        . These are not Avalanche Canada&apos;s forecasts.
      </p>
      {children}
    </section>
  );
}

/** The public reports section: the newest 5, the rest behind "Show all", or why there are none. */
export function AvalancheReports({ shown }: { shown: ReportsShown }) {
  switch (shown.kind) {
    case "failed":
      return (
        <ReportsFrame>
          <ErrorState
            source="Public reports"
            url={MIN_URL}
            reason="Medi couldn't load the public reports. Try again in a few minutes"
          />
        </ReportsFrame>
      );
    case "rate_limited":
      return (
        <ReportsFrame>
          <TooManyRequestsState retryAfterSeconds={shown.retryAfterSeconds} url={MIN_URL} />
        </ReportsFrame>
      );
    case "none":
      return (
        <ReportsFrame>
          <p>No one has posted a report within 31 miles in the last 7 days.</p>
        </ReportsFrame>
      );
    case "list": {
      const listed = shown.first.length + shown.rest.length;
      return (
        <ReportsFrame>
          <ol className="report-list">
            {shown.first.map((r) => (
              <Report key={r.id} report={r} />
            ))}
          </ol>
          {shown.rest.length > 0 ? (
            <details className="report-more">
              <summary>Show all {listed} reports</summary>
              <ol className="report-list" start={shown.first.length + 1}>
                {shown.rest.map((r) => (
                  <Report key={r.id} report={r} />
                ))}
              </ol>
            </details>
          ) : null}
          {shown.total > listed ? (
            <p className="note quiet">
              These are the newest {listed} of {shown.total}. The rest are on{" "}
              <a href={MIN_URL} rel="noreferrer">
                avalanche.ca
              </a>
              .
            </p>
          ) : null}
        </ReportsFrame>
      );
    }
  }
}

async function LiveAvalancheReports({ result }: { result: Result }) {
  return <AvalancheReports shown={reportsShown(await result)} />;
}

/** The public reports under the avalanche forecast, with a loading line until the API answers. */
export function AvalancheReportsSlot({ result }: { result: Result }) {
  return (
    <Suspense
      fallback={
        <ReportsFrame>
          <p className="note quiet" role="status">
            Loading public reports.
          </p>
        </ReportsFrame>
      }
    >
      <LiveAvalancheReports result={result} />
    </Suspense>
  );
}
