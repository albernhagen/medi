// Avalanche Canada's public reports near a Canadian point (MEDI-77), under the avalanche forecast,
// inside its "Read the full forecast" part (MEDI-290): the section heading is an h3, each report h4.
// Server components. Titles and comments are strangers' plain text: React renders them as text,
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

function Report({ report, top }: { report: ReportShown; top: boolean }) {
  const Title = top ? "h3" : "h4";
  return (
    <li className="report">
      <p className="note quiet">
        {report.day}. {report.distance}.
      </p>
      <Title>{report.title}</Title>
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

function ReportsFrame({ children, top }: { children: ReactNode; top: boolean }) {
  // Inside the center's text the section sits under its h2; on its own it is the h2 (MEDI-290).
  const Heading = top ? "h2" : "h3";
  return (
    <section className="avalanche-reports" aria-labelledby="reports-heading">
      <Heading id="reports-heading">Public reports nearby</Heading>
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
export function AvalancheReports({ shown, top = false }: { shown: ReportsShown; top?: boolean }) {
  switch (shown.kind) {
    case "failed":
      return (
        <ReportsFrame top={top}>
          <ErrorState
            source="Public reports"
            url={MIN_URL}
            reason="Medi couldn't load the public reports. Try again in a few minutes"
          />
        </ReportsFrame>
      );
    case "rate_limited":
      return (
        <ReportsFrame top={top}>
          <TooManyRequestsState retryAfterSeconds={shown.retryAfterSeconds} url={MIN_URL} />
        </ReportsFrame>
      );
    case "none":
      return (
        <ReportsFrame top={top}>
          <p>No one has posted a report within 31 miles in the last 7 days.</p>
        </ReportsFrame>
      );
    case "list": {
      const listed = shown.first.length + shown.rest.length;
      return (
        <ReportsFrame top={top}>
          <ol className="report-list">
            {shown.first.map((r) => (
              <Report key={r.id} report={r} top={top} />
            ))}
          </ol>
          {shown.rest.length > 0 ? (
            <details className="report-more">
              <summary>Show all {listed} reports</summary>
              <ol className="report-list" start={shown.first.length + 1}>
                {shown.rest.map((r) => (
                  <Report key={r.id} report={r} top={top} />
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

async function LiveAvalancheReports({ result, top }: { result: Result; top: boolean }) {
  return <AvalancheReports shown={reportsShown(await result)} top={top} />;
}

/** The public reports under the avalanche forecast, with a loading line until the API answers. */
export function AvalancheReportsSlot({ result, top = false }: { result: Result; top?: boolean }) {
  return (
    <Suspense
      fallback={
        <ReportsFrame top={top}>
          <p className="note quiet" role="status">
            Loading public reports.
          </p>
        </ReportsFrame>
      }
    >
      <LiveAvalancheReports result={result} top={top} />
    </Suspense>
  );
}
