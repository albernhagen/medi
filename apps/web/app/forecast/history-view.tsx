"use client";
// "History" in the browser (MEDI-701): the switch of 7 days, 30 days and the season, which loads this section
// alone, and the strips for the range. What they say is worked out in history.ts. Plain boxes on one grid, a
// column a day, so a later strip shares the same days: it is one more HistoryRow in the panel.
import { useSearchParams } from "next/navigation";
import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { forecastHref } from "./area-view";
import { DANGER_WORDS } from "./avalanche-forecast";
// The switch has the elevation switch's look, and like it is left out of a page kept for no connection.
import "./by-elevation.css";
import "./history.css";
import {
  HISTORY_PARAM,
  HISTORY_RANGES,
  historyRange,
  RANGE_LABELS,
  type HistoryRange,
  type HistoryShown,
  type HistoryStrips,
} from "./history";

const LOADING: Record<HistoryRange, string> = {
  "7": "Loading the last 7 days.",
  "30": "Loading the last 30 days.",
  season: "Loading the season.",
};

export function HistoryLoading({ range }: { range: HistoryRange }) {
  return (
    <p className="note quiet" role="status">
      {LOADING[range]}
    </p>
  );
}

/** One line of the panel: its name, left of the days or above them on a phone, and a column for each day. */
function HistoryRow({
  name,
  spoken,
  children,
}: {
  name: string;
  spoken: string;
  children: ReactNode;
}) {
  return (
    <div className="history-row" role="group" aria-label={spoken}>
      <span className="history-name" aria-hidden="true">
        {name}
      </span>
      <div className="history-days">{children}</div>
    </div>
  );
}

const atDay = (day: number): CSSProperties => ({ gridColumnStart: day + 1 });
const likelihoodClass = (step: number | null) => `history-likelihood-${step ?? "none"}`;

function Axis({ ticks }: { ticks: HistoryStrips["ticks"] }) {
  return (
    <div className="history-row history-axis" aria-hidden="true">
      <span className="history-name" />
      <div className="history-days">
        {ticks.map(({ day, text, weekday, late }) => (
          <span
            key={day}
            className={weekday ? "history-day-name" : late ? "history-tick late" : "history-tick"}
            style={atDay(day)}
          >
            {weekday ? <span>{weekday}</span> : null}
            <span>{text}</span>
          </span>
        ))}
      </div>
    </div>
  );
}

/** What the colours and outlines mean. In the panel, because white bars can't show on a light page. */
function Legend({ shown }: { shown: HistoryStrips }) {
  return (
    <div className="history-legend">
      <ul aria-label="Danger levels">
        {DANGER_WORDS.map((word, i) => (
          <li key={word}>
            <span className={`history-swatch danger-swatch-${i + 1}`}>{i + 1}</span>
            {word}
          </li>
        ))}
        <li>
          <span className="history-swatch history-empty" />
          {shown.emptyWords}
        </li>
      </ul>
      {shown.likelihoods.length > 0 ? (
        <ul aria-label="Likelihood of a problem">
          {shown.likelihoods.map(({ step, words }) => (
            <li key={words}>
              <span className={`history-bar ${likelihoodClass(step)}`} />
              {words}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

/** Hidden by a wrapper: a table ignores a 1 px width and would scroll a phone sideways. */
function DaysTable({ shown }: { shown: HistoryStrips }) {
  return (
    <div className="visually-hidden">
      <table>
        <caption>Avalanche danger and problems, day by day</caption>
        <thead>
          <tr>
            <th scope="col">Date</th>
            {shown.danger.map(({ band }) => (
              <th key={band} scope="col">
                {band}
              </th>
            ))}
            <th scope="col">Problems</th>
          </tr>
        </thead>
        <tbody>
          {shown.rows.map(({ date, danger, problems }) => (
            <tr key={date}>
              <th scope="row">{date}</th>
              {danger.map((words, i) => (
                <td key={i} colSpan={danger.length === 1 ? shown.danger.length : undefined}>
                  {words}
                </td>
              ))}
              <td>{problems}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Strips({ shown }: { shown: HistoryStrips }) {
  const { range, count, ticks, danger, problems, notes, centers } = shown;
  return (
    <>
      <div
        className={range === "season" ? "history-field season" : "history-field"}
        style={{ "--days": count } as CSSProperties}
      >
        <Axis ticks={ticks} />
        <h3 className="row-heading">Avalanche danger</h3>
        {danger.map(({ band, cells }) => (
          <HistoryRow key={band} name={band} spoken={`Danger, ${band}`}>
            {cells.map(({ level, name }, day) => (
              <span
                key={day}
                role="img"
                aria-label={name}
                className={
                  level === null
                    ? "history-cell history-empty"
                    : `history-cell danger-swatch-${level}`
                }
              >
                {level === null ? null : <span className="history-level">{level}</span>}
              </span>
            ))}
          </HistoryRow>
        ))}
        {problems.length > 0 ? <h3 className="row-heading">Avalanche problems</h3> : null}
        {problems.map(({ name: problem, bars }) => (
          <HistoryRow key={problem} name={problem} spoken={`Problem, ${problem}`}>
            {bars.map(({ day, likelihood, name }) => (
              <span
                key={day}
                role="img"
                aria-label={name}
                className={`history-bar ${likelihoodClass(likelihood)}`}
                style={atDay(day)}
              />
            ))}
          </HistoryRow>
        ))}
        <Legend shown={shown} />
      </div>
      <DaysTable shown={shown} />
      {notes.map((note) => (
        <p key={note}>{note}</p>
      ))}
      <p className="note quiet">
        Danger and problems are each day&apos;s forecast for the whole zone, as issued, from{" "}
        {centers.map(({ name, url }, i) => (
          <span key={name}>
            {i === 0 ? "" : i === centers.length - 1 ? " and " : ", "}
            <a href={url} rel="noreferrer">
              {name}
            </a>
          </span>
        ))}
        . A forecast for several days shows on its first day only.
      </p>
    </>
  );
}

function Body({ shown }: { shown: HistoryShown }) {
  switch (shown.kind) {
    case "shown":
      return <Strips shown={shown} />;
    case "empty":
      return (
        <p>
          Medi has no avalanche forecast saved for these days.{" "}
          {shown.range === "season"
            ? "History starts on the first day it saves one for this zone."
            : "It saves one on each day the avalanche center issues one."}
        </p>
      );
    case "rate_limited":
      return <p role="alert">{tooManyRequestsText(shown.retryAfterSeconds)}</p>;
    case "daily_limit":
      return (
        <p role="alert">
          The history didn&apos;t load: Medi has used all of today&apos;s history reads. Try again
          tomorrow.
        </p>
      );
    case "failed":
      return <p role="alert">The history didn&apos;t load. Try again in a few minutes.</p>;
  }
}

/** Puts the range in the address, with no request and no new entry in the browser's history. */
function rememberRange(range: HistoryRange): void {
  const { search, hash } = window.location;
  const value = range === HISTORY_RANGES[0] ? null : range;
  try {
    window.history.replaceState(null, "", forecastHref(search, { [HISTORY_PARAM]: value }) + hash);
  } catch {
    // Safari refuses too many changes in a short time: the link just doesn't keep the range.
  }
}

type Answers = Partial<Record<HistoryRange, HistoryShown>>;

/**
 * The switch and the strips. `first` is the page's own answer, for the range the address named. A press asks
 * for another range once and keeps it, so going back asks for nothing; one that failed is asked for again. A
 * new `first` means the page's data was loaded again (MEDI-647): what was kept goes.
 */
export function History({
  first,
  load,
}: {
  first: HistoryShown;
  load: (range: HistoryRange) => Promise<HistoryShown>;
}) {
  // The address wins over the page's answer: Back can bring the view as it was before a press.
  const address = useSearchParams();
  const [range, setRange] = useState<HistoryRange>(() =>
    address ? historyRange(address.get(HISTORY_PARAM)) : first.range,
  );
  const [held, setHeld] = useState<{ from: HistoryShown; answers: Answers }>({
    from: first,
    answers: {},
  });
  const own = (from: typeof held): Answers => ({
    [first.range]: first,
    ...(from.from === first ? from.answers : {}),
  });
  const shown = own(held)[range];
  const waiting = shown === undefined;

  useEffect(() => {
    if (!waiting) return;
    let current = true;
    load(range)
      .catch((): HistoryShown => ({ kind: "failed", range }))
      .then((answer) => {
        if (!current) return;
        setHeld((before) => ({ from: first, answers: { ...own(before), [range]: answer } }));
      });
    return () => {
      current = false;
    };
  }, [first, range, waiting]);

  function press(next: HistoryRange) {
    setRange(next);
    rememberRange(next);
    const answers = own(held);
    const before = answers[next];
    if (before && before.kind !== "shown" && before.kind !== "empty") {
      setHeld({ from: first, answers: { ...answers, [next]: undefined } });
    }
  }

  return (
    <>
      <div className="elevation-switch" role="group" aria-label="Days to show">
        <div className="elevation-switch-buttons">
          {HISTORY_RANGES.map((option) => (
            <button
              key={option}
              type="button"
              aria-pressed={option === range}
              onClick={() => press(option)}
            >
              {RANGE_LABELS[option]}
            </button>
          ))}
        </div>
      </div>
      {shown ? <Body shown={shown} /> : <HistoryLoading range={range} />}
    </>
  );
}
