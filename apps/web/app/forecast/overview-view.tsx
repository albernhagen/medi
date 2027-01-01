// Overview's own parts (MEDI-707, docs/features/area-views.md): the warning lines and the short danger
// summary, each with a link to the view that has the rest, and the storm's links to the forecasters. Server components, streamed in apart from
// the weather. A danger colour appears only on a current rating's chip, beside its word.
import { Suspense, type ReactNode } from "react";
import type { AreaTab } from "./area-tabs";
import {
  AvalancheFrame,
  AvalancheLoading,
  AvalancheTop,
  Credit,
  endedMarks,
  EndedNote,
  IssuedLine,
  NoNewForecast,
  WhileValid,
} from "./avalanche";
import {
  avalancheShown,
  noRating,
  toProblems,
  zoneName,
  type ApiAvalancheForecast,
  type AvalancheResult,
  type AvalancheShown,
  type DangerDayShown,
  type DangerRow,
  type ForecastDay,
} from "./avalanche-forecast";
import { hasWords } from "./center-html";
import {
  avalancheWarningLines,
  dangerWord,
  problemFacts,
  weatherWarningLines,
  type WarningLine,
} from "./overview";
import { AlertsUnchecked } from "./town";
import { alertsShown, type TownForecastResult } from "./town-forecast";
import { ViewLink } from "./view-link";

// --- Warnings ---

/** Each warning's name and how long it runs, then one link to their full text. */
function WarningLines({
  lines,
  query,
  section,
}: {
  lines: WarningLine[];
  query: string;
  section: "alerts" | "avalanche";
}) {
  if (lines.length === 0) return null;
  return (
    <div className="forecast-wrap warning-lines" role="note" aria-label="Warnings">
      {lines.map(({ title, runs }, i) => (
        <p key={i}>
          <strong>{title}</strong>
          {runs ? `, ${runs}.` : "."}{" "}
          {i === lines.length - 1 ? (
            <ViewLink className="standalone-link" query={query} view="avalanche" section={section}>
              {lines.length === 1 ? "Read the warning" : "Read the warnings"}
            </ViewLink>
          ) : null}
        </p>
      ))}
    </div>
  );
}

interface WarningsProps {
  /** Environment Canada's answer, or null for a point that doesn't ask it. */
  town: Promise<TownForecastResult | null> | null;
  avalanche: Promise<AvalancheResult | null> | null;
  zone: string;
  query: string;
}

async function LiveWeatherWarnings({
  town,
  zone,
  query,
}: Pick<WarningsProps, "town" | "zone" | "query">) {
  const answer = await town;
  const shown = answer ? alertsShown(answer) : null;
  if (!shown) return null;
  if (shown.kind === "failed") {
    return (
      <div className="forecast-wrap warning-lines">
        <AlertsUnchecked />
      </div>
    );
  }
  return (
    <WarningLines lines={weatherWarningLines(shown.items, zone)} query={query} section="alerts" />
  );
}

async function LiveAvalancheWarnings({
  avalanche,
  zone,
  query,
}: Pick<WarningsProps, "avalanche" | "zone" | "query">) {
  const answer = await avalanche;
  if (!answer?.ok) return null;
  return (
    <WarningLines
      lines={avalancheWarningLines(answer.forecast, zone)}
      query={query}
      section="avalanche"
    />
  );
}

/**
 * The warning lines at the top of Overview: nothing at all without a warning. The two sources stream
 * in on their own. `announce` says the weather's are being checked, once the point is known Canadian.
 */
export function WarningsSlot({
  town,
  avalanche,
  zone,
  query,
  announce,
}: WarningsProps & { announce: boolean }) {
  return (
    <>
      <Suspense
        fallback={
          announce ? (
            <div className="forecast-wrap warning-lines">
              <p className="note quiet" role="status">
                Checking Environment Canada for weather alerts.
              </p>
            </div>
          ) : null
        }
      >
        <LiveWeatherWarnings town={town} zone={zone} query={query} />
      </Suspense>
      <Suspense fallback={null}>
        <LiveAvalancheWarnings avalanche={avalanche} zone={zone} query={query} />
      </Suspense>
    </>
  );
}

// --- The storm's links ---

const FORECASTER_LINKS = {
  discussion: { section: "discussion", words: "What the weather office says" },
  tomer: { section: "video-summary", words: "What Chris Tomer says" },
} as const;

async function OnceTrue({ has, children }: { has: Promise<boolean>; children: ReactNode }) {
  return (await has) ? children : null;
}

/** Under Next storm, the link to a forecaster's own view, only when the point has it (MEDI-757). */
export function ForecasterLink({
  tabs,
  query,
  view,
}: {
  tabs: readonly AreaTab[];
  query: string;
  view: keyof typeof FORECASTER_LINKS;
}) {
  const has = tabs.find((tab) => tab.view === view)?.has;
  if (!has) return null;
  const { section, words } = FORECASTER_LINKS[view];
  const link = (
    <ViewLink query={query} view={view} section={section}>
      {words}
    </ViewLink>
  );
  if (has === true) return link;
  return (
    <Suspense fallback={null}>
      <OnceTrue has={has}>{link}</OnceTrue>
    </Suspense>
  );
}

// --- Danger ---

/** Whose forecast it is: the center, its zone, its day, when it was issued and expires, and the original. */
function CenterLine({
  forecast,
  forDay,
  zone,
}: {
  forecast: ApiAvalancheForecast;
  forDay: ForecastDay | null;
  zone: string;
}) {
  const name = zoneName(forecast);
  return (
    <p className="note quiet zone-name">
      {forecast.center.name}
      {name ? ` · ${name}` : null}. <IssuedLine forecast={forecast} forDay={forDay} zone={zone} />
      <a className="standalone-link" href={forecast.forecastUrl} rel="noreferrer">
        Original forecast
      </a>
    </p>
  );
}

/** A band's danger in one row: the number on its colour, the word, then the band. */
function DangerLevel({ row }: { row: DangerRow }) {
  return (
    <li>
      {row.level === null ? null : (
        <span className={`danger-chip danger-swatch-${row.level}`}>{row.level}</span>
      )}{" "}
      <span>
        <span className={row.level === null ? "quiet" : "short-word"}>{dangerWord(row)}</span>
        <span className="visually-hidden">, </span>
        <span className="note quiet short-band">{row.bandName}</span>
      </span>
    </li>
  );
}

function ShortDay({ day }: { day: DangerDayShown }) {
  return (
    <div {...endedMarks(day)}>
      <h3>{day.heading}</h3>
      <EndedNote {...day} />
      {noRating(day.rows) ? (
        <p className="quiet">No rating</p>
      ) : (
        <ul className="short-bands">
          {day.rows.map((row) => (
            <DangerLevel key={row.band} row={row} />
          ))}
        </ul>
      )}
    </div>
  );
}

/** One line a problem: its name, then how likely, how big and on which slopes. */
function ProblemLines({ forecast }: { forecast: ApiAvalancheForecast }) {
  const problems = toProblems(forecast.problems);
  if (problems.length === 0) return null;
  return (
    <ul className="problem-lines" aria-label="Avalanche problems">
      {problems.map((problem) => (
        <li key={`${problem.rank}-${problem.name}`}>
          <strong>{problem.name}</strong> <span className="quiet">{problemFacts(problem)}</span>
        </li>
      ))}
    </ul>
  );
}

/** The forecast sent no day still to come: what the center wrote for the period is in its text. */
function NoDays({ forecast, text }: { forecast: ApiAvalancheForecast; text: ReactNode }) {
  return (
    <p>
      No rating for today.
      {hasWords(forecast.message) || hasWords(forecast.bottomLine) ? (
        <> The center&apos;s note for this period is under {text}, in the Avalanche view.</>
      ) : null}
    </p>
  );
}

/** The danger summary for each answer. No drawings here: they are in the Avalanche view. */
export function DangerSummary({
  shown,
  zone,
  canadian,
  query,
}: {
  shown: AvalancheShown;
  zone: string;
  canadian: boolean;
  query: string;
}) {
  const text = (
    <ViewLink query={query} view="avalanche" section="avalanche-text">
      What the avalanche center says
    </ViewLink>
  );
  switch (shown.kind) {
    case "forecast": {
      const { forecast, days } = shown;
      return (
        <AvalancheFrame>
          <WhileValid forecast={forecast} zone={zone}>
            <CenterLine forecast={forecast} forDay={shown.forDay} zone={zone} />
            {shown.noToday ? <p>{shown.noToday}</p> : null}
            {days.length === 0 ? (
              <NoDays forecast={forecast} text={text} />
            ) : (
              <div className="short-days">
                {days.map((day, i) => (
                  <ShortDay key={i} day={day} />
                ))}
              </div>
            )}
            <ProblemLines forecast={forecast} />
            <p className="link-line">
              <ViewLink query={query} view="avalanche" section="avalanche">
                Problems, the center&apos;s forecast and recent avalanches
              </ViewLink>
            </p>
            <Credit forecast={forecast} />
          </WhileValid>
        </AvalancheFrame>
      );
    }
    case "link_only": {
      const { forecast, overall } = shown;
      return (
        <AvalancheFrame>
          <WhileValid forecast={forecast} zone={zone}>
            <CenterLine forecast={forecast} forDay={shown.forDay} zone={zone} />
            <ul className="short-bands">
              <DangerLevel row={overall} />
            </ul>
            <p>
              One rating for the whole zone. {forecast.center.name} publishes the full forecast on
              its own site.{" "}
              <a className="standalone-link" href={forecast.forecastUrl} rel="noreferrer">
                Read the full forecast
              </a>
            </p>
          </WhileValid>
        </AvalancheFrame>
      );
    }
    case "summary": {
      const { forecast } = shown;
      return (
        <AvalancheFrame>
          <WhileValid forecast={forecast} zone={zone}>
            <CenterLine forecast={forecast} forDay={shown.forDay} zone={zone} />
            <p>
              {forecast.center.name} published a summary and gave no danger ratings. Its full text
              is under {text}, in the Avalanche view.
            </p>
            <ProblemLines forecast={forecast} />
          </WhileValid>
        </AvalancheFrame>
      );
    }
    case "expired":
      return (
        <AvalancheFrame>
          <NoNewForecast forecast={shown.forecast} zone={zone} />
        </AvalancheFrame>
      );
    default:
      // No zone, off-season or a failure: the same one sentence as in the Avalanche view.
      return <AvalancheTop shown={shown} zone={zone} canadian={canadian} />;
  }
}

interface DangerProps {
  result: Promise<AvalancheResult | null>;
  now: Date;
  zone: string;
  canadian: boolean;
  query: string;
}

async function LiveDangerSummary({ result, now, ...rest }: DangerProps) {
  return <DangerSummary shown={avalancheShown(await result, { now, zone: rest.zone })} {...rest} />;
}

/** The danger summary, with a loading line until the API answers. */
export function DangerSummarySlot(props: DangerProps) {
  return (
    <Suspense fallback={<AvalancheLoading />}>
      <LiveDangerSummary {...props} />
    </Suspense>
  );
}
