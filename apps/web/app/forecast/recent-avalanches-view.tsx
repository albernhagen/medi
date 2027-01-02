"use client";
// "Recent reports nearby" in the browser (MEDI-693, MEDI-764): the 7 and 30 day switch, which loads this
// block alone, and what it shows for the range: the avalanches, then the field reports. Everything it says
// is worked out in recent-avalanches.ts. "See on the map" opens the area's Maps view (MEDI-812). Titles, zones and texts are strangers' plain text: React renders
// them as text, never as HTML. No danger colours here (design.md, Colour).
import { useEffect, useState, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import { Measure } from "../../components/measure";
import { UntilExpiry } from "../../components/until-expiry";
import { AspectRose } from "./aspect-rose";
import { MIN_NAME, MIN_URL, type ReportsShown } from "./avalanche-reports";
// The switch has the elevation switch's look, and like it is left out of a page kept for no connection.
import "./by-elevation.css";
import { FreshnessLine } from "./freshness-line";
import { HowToRead } from "./how-to-read";
import { MAP_LINK_CHANGES } from "./maps";
import {
  ACTIVITY_DAYS,
  matchWords,
  publicFieldReports,
  SHOWN_FIRST,
  textPreview,
  withPublicDetails,
  type ActivityDays,
  type FieldReport,
  type ForecastProblems,
  type ListedAvalanche,
  type RecentShown,
  type SourceRead,
} from "./recent-avalanches";
import { ViewLink } from "./view-link";

export function RecentFrame({ children }: { children: ReactNode }) {
  return (
    <section
      id="recent-avalanches"
      className="recent-avalanches"
      aria-labelledby="recent-avalanches-heading"
    >
      <h2 id="recent-avalanches-heading">Recent reports nearby</h2>
      {children}
    </section>
  );
}

export function RecentLoading() {
  return (
    <p className="note quiet" role="status">
      Loading the reports nearby.
    </p>
  );
}

function Avalanche({ avalanche }: { avalanche: ListedAvalanche }) {
  const { day, away, facts, url, original } = avalanche;
  return (
    <li className="report">
      <p>{facts}.</p>
      <p className="note quiet">
        {day}, <Measure text={away} />.{" "}
        <a className="standalone-link" href={url} rel="noreferrer">
          {original ? "Original report" : "Source's reports page"}
          <span className="visually-hidden"> for the avalanche on {day}</span>
        </a>
      </p>
    </li>
  );
}

/** The first lines of a report's text; "Show more" opens all of it, also without JavaScript. */
function ReportText({ text, day }: { text: string; day: string }) {
  const preview = textPreview(text);
  if (preview === null) return <p className="quoted-text">{text}</p>;
  return (
    <div>
      <p className="quoted-text report-preview">{preview}</p>
      <details className="report-text">
        <summary>
          <span className="when-closed">Show more</span>
          <span className="when-open">Show less</span>
          <span className="visually-hidden"> of the report from {day}</span>
        </summary>
        <p className="quoted-text">{text}</p>
      </details>
    </div>
  );
}

function Report({ report }: { report: FieldReport }) {
  const { day, away, title, context, signs, text, url, original } = report;
  return (
    <li className="report">
      <p className="note quiet">
        {day}, <Measure text={away} />
        {report.approximate ? ", location approximate" : ""}.
      </p>
      {title ? <h4>{title}</h4> : null}
      {context ? <p className="note quiet">{context}</p> : null}
      <p className="note">{report.sawAvalanche ? "Avalanche seen" : "No avalanche reported"}</p>
      {report.avalanches.length > 0 ? (
        <ul className="report-avalanches">
          {report.avalanches.map((words, i) => (
            <li key={i}>{words}.</li>
          ))}
        </ul>
      ) : null}
      {signs ? <p>{signs}.</p> : null}
      {text ? <ReportText text={text} day={day} /> : null}
      <p className="note">
        <a className="standalone-link" href={url} rel="noreferrer">
          {original ? "Original report" : "Source's reports page"}
          <span className="visually-hidden"> of the field report from {day}</span>
        </a>
      </p>
    </li>
  );
}

/** The first five, the rest behind "Show all": a native disclosure, so it works without JavaScript. */
function Newest({ items, all }: { items: ReactNode[]; all: string }) {
  return (
    <>
      <ol className="report-list">{items.slice(0, SHOWN_FIRST)}</ol>
      {items.length > SHOWN_FIRST ? (
        <details className="report-more">
          <summary>{all}</summary>
          <ol className="report-list" start={SHOWN_FIRST + 1}>
            {items.slice(SHOWN_FIRST)}
          </ol>
        </details>
      ) : null}
    </>
  );
}

/** The "Field reports" list, or nothing without a report. `count` is how many were found. */
function FieldReports({ reports, count }: { reports: FieldReport[]; count: number }) {
  if (reports.length === 0) return null;
  return (
    <>
      <h3 className="row-heading">Field reports</h3>
      <p className="note quiet">
        In the observers&apos; own words. These are not an avalanche center&apos;s forecasts.
      </p>
      <Newest
        all={`Show all ${reports.length} field reports`}
        items={reports.map((report) => (
          <Report key={`${report.source}-${report.id}`} report={report} />
        ))}
      />
      {count > reports.length ? (
        <p className="note quiet">
          The list has {reports.length} of {count} field reports.
        </p>
      ) : null}
    </>
  );
}

/** "A", "A and B" or "A, B and C", each a link. */
export function Credits({ credits }: { credits: { name: string; url: string }[] }) {
  if (credits.length === 0) return null;
  return (
    <p className="note quiet">
      Counts only what was reported to{" "}
      {credits.map(({ name, url }, i) => (
        <span key={url}>
          {i === 0 ? "" : i === credits.length - 1 ? " and " : ", "}
          <a href={url} rel="noreferrer">
            {name}
          </a>
        </span>
      ))}
      .
    </p>
  );
}

/** A line for each source: when it was last read, and whether reports may be missing. */
export function SourcesRead({ read, className }: { read: SourceRead[]; className: string }) {
  return read.map(({ name, readAt, late }) => (
    <p key={name} className={className}>
      {readAt ? (
        <>
          {late ? "Some reports may be missing. " : null}
          <FreshnessLine what={`${name} reports read`} at={readAt} />.
        </>
      ) : (
        `Medi couldn't read ${name}, so its reports are missing.`
      )}
    </p>
  ));
}

type Shown = Extract<RecentShown, { kind: "shown" }>;

function Found({ shown, forecast }: { shown: Shown; forecast: ForecastProblems | null }) {
  const { count, pattern, rose, places, cells, listed, fieldSentence } = shown;
  const match = forecast ? matchWords(cells, forecast, cells.length < count) : null;
  return (
    <>
      <p>
        <Measure text={pattern} />
      </p>
      {rose.length > 0 ? (
        <div className="problem problem-head">
          <AspectRose locations={new Set(rose)} />
          <div className="problem-facts">
            {match ? (
              <UntilExpiry until={forecast!.until}>
                <p>{match}</p>
              </UntilExpiry>
            ) : null}
            {places.map((line) => (
              <p key={line} className="note quiet">
                {line}
              </p>
            ))}
          </div>
        </div>
      ) : null}
      <p>
        <Measure text={fieldSentence} />
      </p>
      <Newest
        all={`Show all ${listed.length}`}
        items={listed.map((avalanche) => (
          <Avalanche key={avalanche.key} avalanche={avalanche} />
        ))}
      />
      {count > listed.length ? (
        <p className="note quiet">
          The list has the newest {listed.length} of {count}.
        </p>
      ) : null}
    </>
  );
}

function Failure({
  shown,
  failureUrl,
}: {
  shown: Exclude<RecentShown, Shown>;
  failureUrl: string;
}) {
  if (shown.kind === "rate_limited") {
    return <TooManyRequestsState retryAfterSeconds={shown.retryAfterSeconds} url={failureUrl} />;
  }
  return (
    <ErrorState
      source="Recent reports"
      url={failureUrl}
      reason="Medi couldn't load the reports nearby. Try again in a few minutes"
    />
  );
}

function Body({
  shown,
  days,
  forecast,
  published,
  failureUrl,
}: {
  shown: RecentShown;
  days: ActivityDays;
  forecast: ForecastProblems | null;
  published: ReportsShown | null;
  failureUrl: string;
}) {
  if (shown.kind !== "shown") {
    // A Canadian point's public reports still show: they came with the page, for 7 days.
    const own = days === ACTIVITY_DAYS[0] ? publicFieldReports(published) : [];
    return (
      <>
        <Failure shown={shown} failureUrl={failureUrl} />
        <FieldReports
          reports={own}
          count={published?.kind === "list" ? published.total : own.length}
        />
        {/* No activity answer, so no sources to credit: these reports still need theirs. */}
        <Credits credits={own.length > 0 ? [{ name: MIN_NAME, url: MIN_URL }] : []} />
      </>
    );
  }
  const fieldReports = withPublicDetails(shown.fieldReports, published);
  const noDetails = published?.kind === "failed" || published?.kind === "rate_limited";
  return (
    <>
      {shown.count === 0 ? (
        <>
          <p>
            No avalanches reported nearby in the last {shown.days} days. Few people report here, so
            this does not mean none happened.
          </p>
          <p>
            <Measure text={shown.fieldSentence} />
          </p>
        </>
      ) : (
        <Found shown={shown} forecast={forecast} />
      )}
      <FieldReports reports={fieldReports} count={shown.fieldCount} />
      {noDetails && fieldReports.length > 0 ? (
        <p className="note">
          Medi couldn&apos;t load all of the public reports&apos; details, such as the activities.
        </p>
      ) : null}
      <SourcesRead read={shown.read} className="note" />
      <Credits credits={shown.credits} />
    </>
  );
}

type Answers = Partial<Record<ActivityDays, RecentShown>>;

/**
 * The block under its heading. `first` is the page's own answer, for 7 days. A press asks for the other
 * range once and keeps it, so going back asks for nothing; a range that failed is asked for again. A new
 * `first` means the page's data was loaded again (MEDI-647): what was kept goes, and 30 days, when
 * shown, is asked for anew.
 */
export function RecentAvalanches({
  first,
  forecast,
  published = null,
  load,
  failureUrl,
  query,
}: {
  first: RecentShown;
  /** The forecast's problems, or null when none is in force. */
  forecast: ForecastProblems | null;
  /** A Canadian point's public reports, of the last 7 days; null elsewhere. */
  published?: ReportsShown | null;
  load: (days: ActivityDays) => Promise<RecentShown>;
  /** Where to look when Medi has no answer. */
  failureUrl: string;
  /** The page's address, for the link to its Maps view. */
  query: string;
}) {
  const [days, setDays] = useState<ActivityDays>(ACTIVITY_DAYS[0]);
  const [held, setHeld] = useState<{ from: RecentShown; answers: Answers }>({
    from: first,
    answers: {},
  });
  const own = (from: typeof held): Answers => ({
    [ACTIVITY_DAYS[0]]: first,
    ...(from.from === first ? from.answers : {}),
  });
  const shown = own(held)[days];
  const waiting = shown === undefined;

  useEffect(() => {
    if (!waiting) return;
    let current = true;
    load(days)
      .catch((): RecentShown => ({ kind: "failed" }))
      .then((answer) => {
        if (!current) return;
        setHeld((before) => ({ from: first, answers: { ...own(before), [days]: answer } }));
      });
    return () => {
      current = false;
    };
  }, [first, days, waiting]);

  function press(next: ActivityDays) {
    setDays(next);
    const answers = own(held);
    if (answers[next] && answers[next].kind !== "shown") {
      setHeld({ from: first, answers: { ...answers, [next]: undefined } });
    }
  }

  return (
    <>
      <HowToRead>
        <p>
          Each ring of the rose is an elevation band: above treeline in the centre, near treeline in
          the middle and below treeline outside. An avalanche reported without an aspect or an
          elevation isn&apos;t on it.
        </p>
        <p>
          An avalanche matches a problem when its aspect and elevation are on that problem&apos;s
          rose.
        </p>
      </HowToRead>
      <div className="elevation-switch" role="group" aria-label="Days to show">
        <div className="elevation-switch-buttons">
          {ACTIVITY_DAYS.map((option) => (
            <button
              key={option}
              type="button"
              aria-pressed={option === days}
              onClick={() => press(option)}
            >
              {option} days
            </button>
          ))}
        </div>
      </div>
      {shown ? (
        <Body
          shown={shown}
          days={days}
          forecast={forecast}
          published={published}
          failureUrl={failureUrl}
        />
      ) : (
        <RecentLoading />
      )}
      <p>
        <ViewLink
          className="standalone-link"
          query={query}
          view="maps"
          section="maps"
          changes={MAP_LINK_CHANGES}
        >
          See on the map
        </ViewLink>
      </p>
    </>
  );
}
