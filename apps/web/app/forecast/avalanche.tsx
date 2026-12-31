// The avalanche forecast on the forecast page (MEDI-102; design.md, Components): "Avalanche danger",
// with the warnings, the danger blocks and the problem rows; and "What the avalanche center says",
// its bottom line with the rest behind "Read the full forecast" (MEDI-290). Server components.
// The drawings are plain SVG with the meaning in text beside them, so they are hidden from screen
// readers; each likelihood and size bar is one image with its own
// text alternative (MEDI-281). Danger colours appear only on a current rating, always with
// its number and word. Both parts stream in from one API call, apart from the weather.
import { dayIn, noNewSince } from "../../lib/no-new-forecast";
import { Fragment, Suspense, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import { expiryMarks, UntilExpiry } from "../../components/until-expiry";
import {
  ASPECTS,
  AVALANCHE_CANADA_URL,
  AVALANCHE_ORG_URL,
  avalancheShown,
  dangerLabel,
  dangerText,
  noRating,
  observationsLink,
  todaysDanger,
  toProblems,
  warningsShown,
  zoneName,
  type ApiAvalancheForecast,
  type AvalancheProblem,
  type AvalancheResult,
  type AvalancheShown,
  type Band,
  type DangerRow,
  type ForecastDay,
  type StepScale,
} from "./avalanche-forecast";
import { hasWords, parseCenterHtml, type HtmlNode } from "./center-html";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";

type Result = Promise<AvalancheResult | null>;

function dangerClass(level: number | null): string {
  return level === null ? "danger-none" : `danger-${level}`;
}

/** A mountain cut into three elevation bands, top band first, each in its danger colour. */
export function DangerBlock({ rows }: { rows: DangerRow[] }) {
  // Band edges on a 150 by 126 px mountain, cut into three equal heights. CSS narrows it to 124 px
  // on phones; it carries no text, so scaling it is safe.
  const bands = [
    "M75,2L100,42L50,42Z",
    "M50,42L100,42L125,83L25,83Z",
    "M25,83L125,83L150,124L0,124Z",
  ];
  return (
    <div className="danger-block">
      <svg
        className="danger-mountain"
        width="150"
        height="126"
        viewBox="0 0 150 126"
        aria-hidden="true"
      >
        {rows.map((row, i) => (
          <path key={row.band} className={`band ${dangerClass(row.level)}`} d={bands[i]} />
        ))}
      </svg>
      <ul className="danger-rows">
        {rows.map((row) => (
          <li key={row.band}>
            <span className={row.level === null ? "danger-level quiet" : "danger-level"}>
              {row.label}
            </span>
            <span className="visually-hidden">, </span>
            <span className="danger-band-name quiet">{row.bandName}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

const RINGS: Record<Band, [number, number]> = {
  upper: [0, 18],
  middle: [18, 34],
  lower: [34, 50],
};

function sectorPath(index: number, [inner, outer]: [number, number]): string {
  const start = ((index * 45 - 22.5 - 90) * Math.PI) / 180;
  const end = ((index * 45 + 22.5 - 90) * Math.PI) / 180;
  const point = (r: number, a: number) =>
    `${(r * Math.cos(a)).toFixed(2)},${(r * Math.sin(a)).toFixed(2)}`;
  if (inner === 0) {
    return `M0,0L${point(outer, start)}A${outer},${outer} 0 0 1 ${point(outer, end)}Z`;
  }
  return (
    `M${point(inner, start)}L${point(outer, start)}` +
    `A${outer},${outer} 0 0 1 ${point(outer, end)}` +
    `L${point(inner, end)}A${inner},${inner} 0 0 0 ${point(inner, start)}Z`
  );
}

/** Eight aspects around three rings: above treeline in the centre, below treeline outside. */
export function ProblemRose({ problem }: { problem: AvalancheProblem }) {
  return (
    <svg width="140" height="140" viewBox="-70 -70 140 140" aria-hidden="true">
      {(Object.keys(RINGS) as Band[]).flatMap((band) =>
        ASPECTS.map((aspect, i) => (
          <path
            key={`${aspect}-${band}`}
            className={problem.locations.has(`${aspect} ${band}`) ? "rose-on" : "rose-off"}
            d={sectorPath(i, RINGS[band])}
          />
        )),
      )}
      <text className="axis" x="0" y="-54" textAnchor="middle">
        N
      </text>
      <text className="axis" x="58" y="4" textAnchor="middle">
        E
      </text>
      <text className="axis" x="0" y="64" textAnchor="middle">
        S
      </text>
      <text className="axis" x="-58" y="4" textAnchor="middle">
        W
      </text>
    </svg>
  );
}

// --- The center's text ---

const INLINE = new Set(["strong", "em", "u", "a", "br"]);

function HtmlNodes({ nodes, label }: { nodes: HtmlNode[]; label: string }) {
  return (
    <>
      {nodes.map((node, i) => (
        <HtmlPart key={i} node={node} label={label} />
      ))}
    </>
  );
}

/** One parsed node as a React element. Text is a React text node, so it is never read as HTML. */
function HtmlPart({ node, label }: { node: HtmlNode; label: string }): ReactNode {
  if (typeof node === "string") return node;
  const children = <HtmlNodes nodes={node.children} label={label} />;
  switch (node.tag) {
    case "br":
      return <br />;
    case "hr":
      return <hr />;
    case "a":
      return (
        <a href={node.href} rel="noreferrer">
          {children}
        </a>
      );
    case "table":
      // A wide table scrolls in its own box, so the page never scrolls sideways. The box takes
      // keyboard focus so it can be scrolled without a pointer.
      return (
        <div className="center-table" tabIndex={0} role="region" aria-label={`${label} table`}>
          <table>{children}</table>
        </div>
      );
    default: {
      const Tag = node.tag;
      return <Tag>{children}</Tag>;
    }
  }
}

/**
 * The center's HTML, with its paragraphs, lists, tables and links. Words outside any block go into
 * paragraphs of their own, so the text lays out the same either way.
 */
export function CenterText({ html, label }: { html: string; label: string }) {
  const groups: HtmlNode[][] = [];
  let run: HtmlNode[] | null = null;
  for (const node of parseCenterHtml(html)) {
    const inline = typeof node === "string" || INLINE.has(node.tag);
    if (inline) {
      if (!run) groups.push((run = []));
      run.push(node);
    } else {
      run = null;
      groups.push([node]);
    }
  }
  return (
    <>
      {groups.map((group, i) => {
        const first = group[0]!;
        const inline = typeof first === "string" || INLINE.has(first.tag);
        if (!inline) return <HtmlPart key={i} node={first} label={label} />;
        if (group.every((n) => (typeof n === "string" ? n.trim() === "" : n.tag === "br"))) {
          return <Fragment key={i} />;
        }
        return (
          <p key={i}>
            <HtmlNodes nodes={group} label={label} />
          </p>
        );
      })}
    </>
  );
}

// --- The danger section; Overview has a short one (overview-view.tsx) ---

/** The section's frame: its id is what the Avalanche navigation item opens. */
export function AvalancheFrame({ children }: { children: ReactNode }) {
  return (
    <section id="avalanche" className="danger" aria-labelledby="avalanche-heading">
      <h2 id="avalanche-heading">Avalanche danger</h2>
      {children}
    </section>
  );
}

/** How the line opens when it says which day the forecast is for (MEDI-781). */
const FOR_DAY: Record<ForecastDay, string> = {
  earlier: "Avalanche forecast still in force, issued",
  yesterday: "Yesterday's avalanche forecast, still in force, issued",
  today: "Avalanche forecast for today, issued",
  tomorrow: "Avalanche forecast for tomorrow, issued",
};

/**
 * "Issued Wed, Dec 24, 4:30 PM MST (3 hours ago), expires Thu, Dec 25, 4:30 PM MST. " (MEDI-756), or with
 * the day it is for, "Avalanche forecast for today, issued Wed, …". Old once it has expired, which a page
 * kept open can reach before the server says "No new avalanche forecast since". Nothing without a publish
 * time, so the full stop is part of it.
 */
export function IssuedLine({
  forecast,
  forDay = null,
  zone,
}: {
  forecast: ApiAvalancheForecast;
  forDay?: ForecastDay | null;
  zone: string;
}) {
  const { issuedAt, expiresAt } = forecast;
  if (!issuedAt) return null;
  return (
    <>
      <FreshnessLine
        what={forDay ? FOR_DAY[forDay] : "Issued"}
        whatOld="Issued"
        at={dated("avalanche", issuedAt, zone, expiresAt)}
      />
      .{" "}
    </>
  );
}

/** The issue and expiry times with the original's link. */
function Times(props: {
  forecast: ApiAvalancheForecast;
  forDay: ForecastDay | null;
  zone: string;
}) {
  return (
    <p className="note quiet">
      <IssuedLine {...props} />
      <a className="standalone-link" href={props.forecast.forecastUrl} rel="noreferrer">
        Original forecast
      </a>
    </p>
  );
}

/** The center that issued the forecast, and its zone when the forecast names one. */
function ZoneLine({ forecast }: { forecast: ApiAvalancheForecast }) {
  const name = zoneName(forecast);
  // Some Canadian zone names are 100+ characters joined by hyphens: they wrap anywhere.
  return (
    <p className="quiet zone-name">
      {forecast.center.name}
      {name ? ` · ${name}` : null}
    </p>
  );
}

/**
 * Credit for an Avalanche Canada forecast: Avalanche Canada and the agency that issued it, as its
 * data sharing policy asks. avalanche.org's forecasts credit their center in the zone line.
 */
export function Credit({ forecast }: { forecast: ApiAvalancheForecast }) {
  if (forecast.source.name === "avalanche.org") return null;
  const agency = forecast.center.name;
  const source = (
    <a href={forecast.source.url} rel="noreferrer">
      {forecast.source.name}
    </a>
  );
  if (agency === forecast.source.name) return <p className="note quiet">From {source}.</p>;
  return (
    <p className="note quiet">
      Issued by {agency}, through {source}.
    </p>
  );
}

/** The avalanche warnings, watches and bulletins in effect, above the ratings. */
function Warnings({ forecast }: { forecast: ApiAvalancheForecast }) {
  return warningsShown(forecast).map(({ title, content }, i) => (
    <div key={i} className="avalanche-warning center-text" role="note" aria-label={title}>
      <p className="row-heading">{title}</p>
      {hasWords(content) ? (
        <CenterText html={content} label={`${forecast.center.name} ${title.toLowerCase()}`} />
      ) : (
        <p>
          In effect for this zone, but Medi couldn&apos;t load its text.{" "}
          {forecast.forecastUrl ? (
            <a className="standalone-link" href={forecast.forecastUrl} rel="noreferrer">
              Read it on the center&apos;s site
            </a>
          ) : (
            "Read it on the center's site"
          )}
          .
        </p>
      )}
    </div>
  ));
}

function OtherForecast({ forecast }: { forecast: ApiAvalancheForecast }) {
  const other = forecast.otherForecast;
  if (!other) return null;
  return (
    <p className="note">
      Another center also forecasts for this point:{" "}
      <a href={other.url} rel="noreferrer">
        {other.name}
      </a>
      .
    </p>
  );
}

/** One day's danger, or "No rating" with no danger colour when no band is rated. */
function DayDanger({
  rows,
  forecast,
}: {
  rows: DangerRow[] | null;
  forecast: ApiAvalancheForecast;
}) {
  if (!rows && (hasWords(forecast.message) || hasWords(forecast.bottomLine))) {
    // A forecast that runs for months, rated only for its first days: no old day reads as today.
    // Avalanche Canada puts what applies until then in the highlights, in the center's text.
    return (
      <div className="danger-none-day">
        <p className="danger-level quiet">No rating for today</p>
        {hasWords(forecast.message) ? (
          <div className="note center-text">
            <CenterText html={forecast.message} label={`${forecast.center.name} message`} />
          </div>
        ) : (
          <p className="note quiet">The center&apos;s note for this period is below.</p>
        )}
      </div>
    );
  }
  if (!rows || noRating(rows)) {
    return (
      <div className="danger-none-day">
        <p className="danger-level quiet">No rating</p>
        <p className="note quiet">The center gave no danger rating for this day.</p>
      </div>
    );
  }
  return <DangerBlock rows={rows} />;
}

/** A single danger rating as a small swatch with its number and word, or "No rating". */
function SingleRating({ row }: { row: DangerRow }) {
  return (
    <p className="danger-single">
      {row.level === null ? null : (
        <svg width="28" height="28" viewBox="0 0 28 28" aria-hidden="true">
          <rect className={`band ${dangerClass(row.level)}`} x="1" y="1" width="26" height="26" />
        </svg>
      )}
      <span className={row.level === null ? "danger-level quiet" : "danger-level"}>
        {row.label}
      </span>
    </p>
  );
}

const noNew = (forecast: ApiAvalancheForecast, zone: string) =>
  `${noNewSince(dayIn(forecast.issuedAt ?? "", zone))}, so there is no danger rating to show.`;

/** What a kept page drops when the forecast's valid time passes, for the sentence below (MEDI-651). */
export function WhileValid({
  forecast,
  zone,
  children,
}: {
  forecast: ApiAvalancheForecast;
  zone: string;
  children: ReactNode;
}) {
  return (
    <UntilExpiry until={forecast.expiresAt} after={noNew(forecast, zone)}>
      {children}
    </UntilExpiry>
  );
}

/** In place of an expired forecast: since when there has been no new one, and where to look. */
export function NoNewForecast({
  forecast,
  zone,
}: {
  forecast: ApiAvalancheForecast;
  zone: string;
}) {
  return (
    <p>
      {noNew(forecast, zone)} Check the center:{" "}
      <a href={forecast.forecastUrl} rel="noreferrer">
        {forecast.center.name}
      </a>
      .
    </p>
  );
}

/** The danger section's content for each answer. None of the messages carries a danger colour. */
export function AvalancheTop({
  shown,
  zone,
  canadian = false,
}: {
  shown: AvalancheShown;
  zone: string;
  /** Whether the point is known to be in Canada: a failure then links Avalanche Canada. */
  canadian?: boolean;
}) {
  switch (shown.kind) {
    case "forecast": {
      const { forecast } = shown;
      return (
        <AvalancheFrame>
          <Warnings forecast={forecast} />
          <ZoneLine forecast={forecast} />
          <WhileValid forecast={forecast} zone={zone}>
            <Times forecast={forecast} forDay={shown.forDay} zone={zone} />
            <Credit forecast={forecast} />
            {shown.days.length === 0 ? (
              <DayDanger rows={null} forecast={forecast} />
            ) : (
              <div className={shown.days.length > 1 ? "danger-days" : "danger-days one-day"}>
                {shown.days.map((day, i) => (
                  <div key={i} className="danger-day">
                    <h3 className="row-heading">{day.heading}</h3>
                    <DayDanger rows={day.rows} forecast={forecast} />
                  </div>
                ))}
              </div>
            )}
            {shown.later.map((day, i) => (
              <p key={i} className="note">
                {day.heading}: {dangerText(day.rows)}.
              </p>
            ))}
            {forecast.confidence ? (
              <p className="note quiet">Confidence: {forecast.confidence}.</p>
            ) : null}
            <Problems forecast={forecast} />
            <OtherForecast forecast={forecast} />
          </WhileValid>
        </AvalancheFrame>
      );
    }
    case "link_only": {
      const { forecast } = shown;
      return (
        <AvalancheFrame>
          <Warnings forecast={forecast} />
          <ZoneLine forecast={forecast} />
          <WhileValid forecast={forecast} zone={zone}>
            <Times forecast={forecast} forDay={shown.forDay} zone={zone} />
            <p className="row-heading">The zone&apos;s single rating</p>
            <SingleRating row={shown.overall} />
            <p>
              One rating for the whole zone, from avalanche.org&apos;s map. {forecast.center.name}{" "}
              publishes the full forecast, with the danger by elevation and the problems, on its own
              site.{" "}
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
          <Warnings forecast={forecast} />
          <ZoneLine forecast={forecast} />
          <WhileValid forecast={forecast} zone={zone}>
            <Times forecast={forecast} forDay={shown.forDay} zone={zone} />
            <p>
              {forecast.center.name} published a summary and gave no danger ratings. Its full text
              is under &ldquo;What the avalanche center says&rdquo;, below.
            </p>
            <Problems forecast={forecast} />
          </WhileValid>
        </AvalancheFrame>
      );
    }
    case "expired": {
      const { forecast } = shown;
      return (
        <AvalancheFrame>
          <Warnings forecast={forecast} />
          <ZoneLine forecast={forecast} />
          <NoNewForecast forecast={forecast} zone={zone} />
        </AvalancheFrame>
      );
    }
    case "no_zone":
      return (
        <AvalancheFrame>
          <p>
            There is no avalanche forecast zone at this point. Medi gets avalanche forecasts from{" "}
            <a href={AVALANCHE_ORG_URL} rel="noreferrer">
              avalanche.org
            </a>{" "}
            in the US and{" "}
            <a href={AVALANCHE_CANADA_URL} rel="noreferrer">
              Avalanche Canada
            </a>{" "}
            in Canada.
          </p>
        </AvalancheFrame>
      );
    case "off_season":
      return (
        <AvalancheFrame>
          <p>
            The avalanche center for this point is off-season and has no current forecast. Its last
            word is on{" "}
            <a href={AVALANCHE_ORG_URL} rel="noreferrer">
              avalanche.org
            </a>
            .
          </p>
        </AvalancheFrame>
      );
    case "no_forecast":
      return (
        <AvalancheFrame>
          <p>
            The avalanche center for this point has no forecast for its zone right now. Check{" "}
            <a href={AVALANCHE_ORG_URL} rel="noreferrer">
              avalanche.org
            </a>{" "}
            before you go.
          </p>
        </AvalancheFrame>
      );
    case "rate_limited":
      return (
        <AvalancheFrame>
          <TooManyRequestsState
            retryAfterSeconds={shown.retryAfterSeconds}
            url={canadian ? AVALANCHE_CANADA_URL : AVALANCHE_ORG_URL}
          />
        </AvalancheFrame>
      );
    case "failed":
      return (
        <AvalancheFrame>
          <ErrorState
            source="The avalanche forecast"
            url={canadian ? AVALANCHE_CANADA_URL : AVALANCHE_ORG_URL}
            reason="Medi couldn't load this avalanche forecast. Try again in a few minutes"
          />
        </AvalancheFrame>
      );
  }
}

interface SlotProps {
  result: Result;
  zone: string;
  canadian: boolean;
  /** The page's clock, so a day reads "Today" or "Tomorrow" against the point's own date. */
  now: Date;
}

async function LiveAvalancheTop({ result, zone, canadian, now }: SlotProps) {
  return (
    <AvalancheTop
      shown={avalancheShown(await result, { now, zone })}
      zone={zone}
      canadian={canadian}
    />
  );
}

/** The section while the API answers. */
export function AvalancheLoading() {
  return (
    <AvalancheFrame>
      <p className="note quiet" role="status">
        Loading the avalanche forecast.
      </p>
    </AvalancheFrame>
  );
}

/** The danger section, with a loading line until the API answers. */
export function AvalancheSlot(props: SlotProps) {
  return (
    <Suspense fallback={<AvalancheLoading />}>
      <LiveAvalancheTop {...props} />
    </Suspense>
  );
}

async function LiveDanger({ result, now, zone }: Pick<SlotProps, "result" | "now" | "zone">) {
  const answer = await result;
  const level = todaysDanger(answer, { now, zone });
  if (level === null) return null;
  const [number, word] = dangerLabel(level).split(" ");
  return (
    <span
      className="area-nav-danger"
      {...expiryMarks(answer?.ok ? answer.forecast.expiresAt : null)}
    >
      <span>
        <span className="visually-hidden">, danger </span>
        <span className={`danger-chip danger-swatch-${level}`}>{number}</span> {word}
      </span>
    </span>
  );
}

/**
 * Today's highest danger beside the sub nav's "Avalanche" (MEDI-706), so the link is named
 * "Avalanche, danger 4 High". Until the forecast loads, an empty space as wide as the longest word, so
 * the tabs after it don't move when the rating arrives (MEDI-757). Without a current rating, nothing.
 */
export function DangerChipSlot(props: Pick<SlotProps, "result" | "now" | "zone">) {
  return (
    <Suspense fallback={<span className="area-nav-danger" />}>
      <LiveDanger {...props} />
    </Suspense>
  );
}

// --- The problem rows, and the center's words under "What the avalanche center says" ---

/**
 * A five-step bar in the link colour, never a danger colour, with the center's words under it. The
 * bar is one image to a screen reader, named "Likelihood: possible". Words that name no step show
 * as words alone.
 */
function StepBar({ title, scale }: { title: string; scale: StepScale }) {
  if (!scale.steps) {
    return (
      <p className="step-bar">
        <span className="step-title quiet">{title}</span> {scale.words}
      </p>
    );
  }
  return (
    <div className="step-bar" role="img" aria-label={scale.label}>
      <span className="step-title quiet">{title}</span>
      <span className="steps">
        {scale.steps.map((on, i) => (
          <span key={i} className={on ? "step step-on" : "step"} />
        ))}
      </span>
      <span className="step-words">{scale.words}</span>
    </div>
  );
}

function capitalised(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** One problem's row: its rose, name, where it is and two bars. Its notes are in the full text. */
function ProblemRow({ problem }: { problem: AvalancheProblem }) {
  return (
    <li className="problem">
      <div className="problem-head">
        <ProblemRose problem={problem} />
        <div className="problem-facts">
          <h3>{problem.name}</h3>
          {problem.locationText ? (
            <p className="note quiet">{capitalised(problem.locationText)}.</p>
          ) : null}
          {problem.likelihoodScale || problem.sizeScale ? (
            <div className="problem-bars">
              {problem.likelihoodScale ? (
                <StepBar title="Likelihood" scale={problem.likelihoodScale} />
              ) : null}
              {problem.sizeScale ? <StepBar title="Size" scale={problem.sizeScale} /> : null}
            </div>
          ) : null}
        </div>
      </div>
    </li>
  );
}

/** The problem rows in the danger section, under the danger blocks. */
function Problems({ forecast }: { forecast: ApiAvalancheForecast }) {
  const problems = toProblems(forecast.problems);
  if (problems.length === 0) return null;
  return (
    <>
      <h3 className="row-heading">Avalanche problems</h3>
      <ul className="problem-list">
        {problems.map((problem) => (
          <ProblemRow key={`${problem.rank}-${problem.name}`} problem={problem} />
        ))}
      </ul>
      <p className="note quiet">
        Each rose shows the compass directions of the slopes a problem is on. Each ring is an
        elevation band: above treeline in the centre, near treeline in the middle and below treeline
        outside.
      </p>
    </>
  );
}

function Observations({ forecast }: { forecast: ApiAvalancheForecast }) {
  const link = observationsLink(forecast.center);
  if (!link) return null;
  return (
    <p className="note">
      {link.reports ? "Recent field reports and observations: " : "For field reports, see "}
      <a href={link.url} rel="noreferrer">
        {link.reports ? `${forecast.center.name} field reports` : forecast.center.name}
      </a>
      .
    </p>
  );
}

/** The section's frame. Links to the avalanche forecast name the danger section, not this one. */
function CenterSaysFrame({ until, children }: { until: string | null; children: ReactNode }) {
  return (
    <section
      id="avalanche-text"
      className="avalanche-text"
      aria-labelledby="avalanche-text-heading"
      {...expiryMarks(until)}
    >
      <h2 id="avalanche-text-heading">What the avalanche center says</h2>
      {children}
    </section>
  );
}

/**
 * "What the avalanche center says": the bottom line, then the rest of the center's text behind
 * "Read the full forecast", a native <details> that works without scripts. `more` is CAIC's Regional
 * Discussion, which goes inside that part. With no center text to show, `moreAlone` shows instead:
 * the same text headed h2, so the page's outline never jumps from h2 to h3.
 */
export function AvalancheDetails({
  shown,
  zone,
  more = null,
  moreAlone = more,
}: {
  shown: AvalancheShown;
  zone: string;
  more?: ReactNode;
  moreAlone?: ReactNode;
}) {
  if (shown.kind === "link_only") {
    return (
      <>
        <section
          id="avalanche-text"
          className="avalanche-text"
          aria-label="Avalanche field reports"
        >
          <Observations forecast={shown.forecast} />
        </section>
        {moreAlone}
      </>
    );
  }
  if (shown.kind !== "forecast" && shown.kind !== "summary") return <>{moreAlone}</>;
  const { forecast } = shown;
  const center = forecast.center.name;
  // Parks Canada and others sign with the center's own name: don't say it twice.
  const author = forecast.author.trim();
  const notes = toProblems(forecast.problems).filter((p) => hasWords(p.discussion));
  return (
    <CenterSaysFrame until={forecast.expiresAt}>
      <p className="note quiet">
        Word for word from {center}
        {author && author !== center ? `, by ${author}` : ""}.{" "}
        <IssuedLine forecast={forecast} zone={zone} />
        <a className="standalone-link" href={forecast.forecastUrl} rel="noreferrer">
          Original forecast
        </a>
        {forecast.source.name === "avalanche.org" ? null : ", with its photos"}
      </p>
      <Credit forecast={forecast} />
      {hasWords(forecast.bottomLine) ? (
        <blockquote className="quote center-text">
          <CenterText html={forecast.bottomLine} label={`${center} bottom line`} />
        </blockquote>
      ) : (
        <p className="note quiet">
          {center} sent no bottom line. Its text is in the full forecast.
        </p>
      )}
      <details className="read-more">
        <summary>Read the full forecast</summary>
        <div className="read-more-body">
          {forecast.travelAdvice.length > 0 ? (
            <div className="full-text">
              <h3>Terrain and travel advice</h3>
              <ul className="travel-advice">
                {forecast.travelAdvice.map((advice, i) => (
                  <li key={i}>{advice}</li>
                ))}
              </ul>
            </div>
          ) : null}
          {forecast.summaries
            .filter((t) => hasWords(t.content))
            .map((t, i) => (
              <div key={i} className="full-text center-text">
                <h3>{t.title || "Summary"}</h3>
                <CenterText html={t.content} label={`${center} ${t.title}`} />
              </div>
            ))}
          {forecast.notices
            .filter((n) => n.kind === "info" && hasWords(n.content))
            .map((n, i) => (
              <div key={i} className="note center-text">
                <CenterText html={n.content} label={`${center} note`} />
              </div>
            ))}
          {shown.kind === "forecast" && forecast.danger.length > 0 && hasWords(forecast.message) ? (
            <div className="full-text center-text">
              <h3>Message</h3>
              <CenterText html={forecast.message} label={`${center} message`} />
            </div>
          ) : null}
          {notes.map((problem) => (
            <div key={`${problem.rank}-${problem.name}`} className="full-text center-text">
              <h3>{problem.name}</h3>
              <CenterText html={problem.discussion} label={`${center} ${problem.name}`} />
            </div>
          ))}
          {hasWords(forecast.discussion) ? (
            <div className="full-text center-text">
              <h3>Discussion</h3>
              <CenterText html={forecast.discussion} label={`${center} discussion`} />
            </div>
          ) : forecast.summaries.length > 0 ? null : (
            <p>
              {center}&apos;s full discussion is on its site.{" "}
              <a className="standalone-link" href={forecast.forecastUrl} rel="noreferrer">
                Read it there
              </a>
              .
            </p>
          )}
          <Observations forecast={forecast} />
          {more}
        </div>
      </details>
    </CenterSaysFrame>
  );
}

async function LiveAvalancheDetails({
  result,
  zone,
  more,
  moreAlone,
}: {
  result: Result;
  zone: string;
  more: ReactNode;
  moreAlone: ReactNode;
}) {
  return (
    <AvalancheDetails
      shown={avalancheShown(await result)}
      zone={zone}
      more={more}
      moreAlone={moreAlone}
    />
  );
}

/**
 * "What the avalanche center says". Nothing shows while it loads: the danger section says so.
 * `more` keeps its own loading and error states; it shows once the forecast says where it goes.
 */
export function AvalancheDetailsSlot({
  result,
  zone,
  more = null,
  moreAlone = more,
}: {
  result: Result;
  zone: string;
  more?: ReactNode;
  moreAlone?: ReactNode;
}) {
  return (
    <Suspense fallback={null}>
      <LiveAvalancheDetails result={result} zone={zone} more={more} moreAlone={moreAlone} />
    </Suspense>
  );
}
