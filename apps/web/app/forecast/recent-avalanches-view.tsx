"use client";
// "Recent avalanches nearby" in the browser (MEDI-693): the 7 and 30 day switch, which loads this block
// alone, and what it shows for the range. Everything it says is worked out in recent-avalanches.ts; the
// server sends no reporter's words. No danger colours here (design.md, Colour).
import { useEffect, useState, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import { UntilExpiry } from "../../components/until-expiry";
import { AspectRose } from "./aspect-rose";
// The switch has the elevation switch's look, and like it is left out of a page kept for no connection.
import "./by-elevation.css";
import { FreshnessLine } from "./freshness-line";
import { HowToRead } from "./how-to-read";
import {
  ACTIVITY_DAYS,
  AVALANCHES_SHOWN_FIRST,
  matchWords,
  type ActivityDays,
  type ForecastProblems,
  type ListedAvalanche,
  type RecentShown,
} from "./recent-avalanches";

export function RecentFrame({ children }: { children: ReactNode }) {
  return (
    <section
      id="recent-avalanches"
      className="recent-avalanches"
      aria-labelledby="recent-avalanches-heading"
    >
      <h2 id="recent-avalanches-heading">Recent avalanches nearby</h2>
      {children}
    </section>
  );
}

export function RecentLoading() {
  return (
    <p className="note quiet" role="status">
      Loading the avalanches reported nearby.
    </p>
  );
}

function Avalanche({ avalanche }: { avalanche: ListedAvalanche }) {
  const { day, away, facts, url, original } = avalanche;
  return (
    <li className="report">
      <p>{facts}.</p>
      <p className="note quiet">
        {day}, {away}.{" "}
        <a className="standalone-link" href={url} rel="noreferrer">
          {original ? "Original report" : "Source's reports page"}
          <span className="visually-hidden"> for the avalanche on {day}</span>
        </a>
      </p>
    </li>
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

type Shown = Extract<RecentShown, { kind: "shown" }>;

function Found({ shown, forecast }: { shown: Shown; forecast: ForecastProblems | null }) {
  const { count, pattern, rose, places, cells, listed } = shown;
  const first = listed.slice(0, AVALANCHES_SHOWN_FIRST);
  const rest = listed.slice(AVALANCHES_SHOWN_FIRST);
  const match = forecast ? matchWords(cells, forecast, cells.length < count) : null;
  return (
    <>
      <p>{pattern}</p>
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
      <ol className="report-list">
        {first.map((avalanche) => (
          <Avalanche key={avalanche.key} avalanche={avalanche} />
        ))}
      </ol>
      {rest.length > 0 ? (
        <details className="report-more">
          <summary>Show all {listed.length}</summary>
          <ol className="report-list" start={first.length + 1}>
            {rest.map((avalanche) => (
              <Avalanche key={avalanche.key} avalanche={avalanche} />
            ))}
          </ol>
        </details>
      ) : null}
      {count > listed.length ? (
        <p className="note quiet">
          The list has the newest {listed.length} of {count}.
        </p>
      ) : null}
    </>
  );
}

function Body({
  shown,
  forecast,
  failureUrl,
}: {
  shown: RecentShown;
  forecast: ForecastProblems | null;
  failureUrl: string;
}) {
  if (shown.kind === "rate_limited") {
    return <TooManyRequestsState retryAfterSeconds={shown.retryAfterSeconds} url={failureUrl} />;
  }
  if (shown.kind === "failed") {
    return (
      <ErrorState
        source="Recent avalanches"
        url={failureUrl}
        reason="Medi couldn't load the avalanches reported nearby. Try again in a few minutes"
      />
    );
  }
  return (
    <>
      {shown.count === 0 ? (
        <p>
          No avalanches reported nearby in the last {shown.days} days. Few people report here, so
          this does not mean none happened.
        </p>
      ) : (
        <Found shown={shown} forecast={forecast} />
      )}
      {shown.late.map(({ name, readAt }) => (
        <p key={name} className="note">
          {readAt ? (
            <>
              Some reports may be missing. <FreshnessLine what={`${name} last read`} at={readAt} />.
            </>
          ) : (
            `Medi couldn't read ${name}, so its reports are missing.`
          )}
        </p>
      ))}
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
  load,
  failureUrl,
  mapLink,
}: {
  first: RecentShown;
  /** The forecast's problems, or null when none is in force. */
  forecast: ForecastProblems | null;
  load: (days: ActivityDays) => Promise<RecentShown>;
  /** Where to look when Medi has no answer. */
  failureUrl: string;
  mapLink: string;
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
        <Body shown={shown} forecast={forecast} failureUrl={failureUrl} />
      ) : (
        <RecentLoading />
      )}
      <p>
        <a className="standalone-link" href={mapLink}>
          See on the map
        </a>
      </p>
    </>
  );
}
