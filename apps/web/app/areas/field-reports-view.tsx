"use client";
// The field reports under an area's map (MEDI-813): the key, the list and the card for one report. When to ask
// is in avalanche-layer-view.tsx, because they come in the avalanches' answer. The words are in field-reports.ts.
import { memo, type ReactNode } from "react";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import { avalancheDay, type AvalancheMap } from "./avalanche-layer";
import "./field-reports.css";
import {
  APPROXIMATE,
  REPORT_KEY,
  reportFacts,
  signsText,
  type MapArea,
  type MapFieldReport,
} from "./field-reports";

export function ReportKey() {
  return (
    <ul className="map-key report-key" aria-label="Field report key">
      {REPORT_KEY.map(({ unstable, words }) => (
        <li key={words}>
          <span className="avalanche-swatch" aria-hidden="true">
            <span className={unstable ? "report-mark report-mark-unstable" : "report-mark"} />
          </span>
          {words}
        </li>
      ))}
    </ul>
  );
}

/** Every diamond as a button: they are drawn, so this is the way in from a keyboard or screen reader. */
export const ReportList = memo(function ReportList({
  reports,
  onOpen,
}: {
  reports: readonly MapFieldReport[];
  onOpen: (id: string) => void;
}) {
  return (
    <details className="avalanche-list">
      <summary>List of these field reports</summary>
      <ul>
        {reports.map((report) => (
          <li key={report.id}>
            <button type="button" onClick={() => onOpen(report.id)}>
              {avalancheDay(report.date)}
              <span className="quiet"> Signs: {signsText(report).toLowerCase()}</span>
            </button>
          </li>
        ))}
      </ul>
    </details>
  );
});

/** What a report says: its facts, whether its place is exact, and the reporter's words as plain text. */
function ReportWords({
  report,
  area,
  text,
}: {
  report: MapFieldReport;
  area: MapArea | undefined;
  text: string;
}) {
  const system = useUnits();
  return (
    <>
      <dl>
        {reportFacts(report, area, system).map(({ name, value }) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>
              <Measure text={value} />
            </dd>
          </div>
        ))}
      </dl>
      {report.approximateLocation ? <p>{APPROXIMATE}</p> : null}
      {text ? <p className="avalanche-text">{text}</p> : null}
    </>
  );
}

/** A field report's own card, in the frame every mark's card shares. */
export function ReportCardBody({
  report,
  area,
  sources,
}: {
  report: MapFieldReport;
  area: MapArea | undefined;
  sources: AvalancheMap["sources"];
}) {
  const source = sources.find(({ id }) => id === report.source);
  return (
    <>
      <p className="map-card-name">Field report on {avalancheDay(report.date)}</p>
      <ReportWords report={report} area={area} text={report.text} />
      {source ? <p className="quiet">Reported to {source.name}.</p> : null}
    </>
  );
}

/** The field report that tells of an avalanche, on the avalanche's card. Words the card has already stay out. */
export function AvalancheReport({
  report,
  area,
  avalanche,
}: {
  report: MapFieldReport;
  area: MapArea | undefined;
  avalanche: { text: string; url: string };
}): ReactNode {
  const said = avalanche.text.startsWith(report.text.replace(/…$/, ""));
  return (
    <section className="avalanche-report" aria-label="Its field report">
      <p className="avalanche-report-name">Field report on {avalancheDay(report.date)}</p>
      <ReportWords
        report={{ ...report, sawAvalanche: false }}
        area={area}
        text={said ? "" : report.text}
      />
      {report.url !== avalanche.url ? (
        <p>
          <a className="standalone-link" href={report.url} rel="noreferrer">
            Original field report
          </a>
        </p>
      ) : null}
    </section>
  );
}
