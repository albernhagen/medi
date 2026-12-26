// The avalanche forecast on the forecast page (MEDI-102; design.md, Components): the danger block
// beside the summary, and the center's quote, problems and discussion beside the snow by model
// table. Server components. The drawings are plain SVG with the meaning in text beside them, so
// they are hidden from screen readers. Danger colours appear only on a current rating, always with
// its number and word. Both parts stream in from one API call, apart from the weather.
import { Fragment, Suspense, type ReactNode } from "react";
import { ErrorState } from "../../components/states";
import {
  ASPECTS,
  AVALANCHE_ORG_URL,
  avalancheShown,
  dangerText,
  noRating,
  observationsLink,
  toProblems,
  zoneName,
  type ApiAvalancheForecast,
  type AvalancheProblem,
  type AvalancheResult,
  type AvalancheShown,
  type Band,
  type DangerRow,
} from "./avalanche-forecast";
import { hasWords, parseCenterHtml, type HtmlNode } from "./center-html";
import { formatTime } from "./view";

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
            <span className="danger-band quiet">{row.bandName}</span>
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

// --- The danger section, beside the summary ---

/** The section's frame: its id is what the Avalanche navigation item opens. */
export function AvalancheFrame({
  heading = "Avalanche forecast",
  children,
}: {
  heading?: string;
  children: ReactNode;
}) {
  return (
    <section id="avalanche" className="danger" aria-labelledby="avalanche-heading">
      <h2 id="avalanche-heading">{heading}</h2>
      {children}
    </section>
  );
}

/** "Issued Wed, Dec 24, 4:30 PM MST. Expires Thu, Dec 25, 4:30 PM MST." with the original's link. */
function Times({ forecast, zone }: { forecast: ApiAvalancheForecast; zone: string }) {
  return (
    <p className="note quiet">
      Issued {formatTime(forecast.issuedAt, zone)}.
      {forecast.expiresAt ? ` Expires ${formatTime(forecast.expiresAt, zone)}.` : null}{" "}
      <a href={forecast.forecastUrl} rel="noreferrer">
        Original forecast
      </a>
    </p>
  );
}

function ZoneLine({ forecast }: { forecast: ApiAvalancheForecast }) {
  const name = zoneName(forecast);
  return name ? <p className="quiet">{name}</p> : null;
}

/** One day's danger, or "No rating" with no danger colour when no band is rated. */
function DayDanger({ rows }: { rows: DangerRow[] | null }) {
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

/** The danger section's content for each answer. None of the messages carries a danger colour. */
export function AvalancheTop({ shown, zone }: { shown: AvalancheShown; zone: string }) {
  switch (shown.kind) {
    case "forecast": {
      const { forecast } = shown;
      return (
        <AvalancheFrame heading={forecast.center.name}>
          <ZoneLine forecast={forecast} />
          <Times forecast={forecast} zone={zone} />
          <p className="row-heading">Danger on the forecast day</p>
          <DayDanger rows={shown.today} />
          {shown.tomorrow ? <p className="note">Next day: {dangerText(shown.tomorrow)}.</p> : null}
        </AvalancheFrame>
      );
    }
    case "link_only": {
      const { forecast } = shown;
      return (
        <AvalancheFrame heading={forecast.center.name}>
          <ZoneLine forecast={forecast} />
          <Times forecast={forecast} zone={zone} />
          <p className="row-heading">The zone&apos;s single rating</p>
          <SingleRating row={shown.overall} />
          <p>
            One rating for the whole zone, from avalanche.org&apos;s map. {forecast.center.name}{" "}
            publishes the full forecast, with the danger by elevation and the problems, on its own
            site.{" "}
            <a href={forecast.forecastUrl} rel="noreferrer">
              Read the full forecast
            </a>
          </p>
        </AvalancheFrame>
      );
    }
    case "summary": {
      const { forecast } = shown;
      return (
        <AvalancheFrame heading={forecast.center.name}>
          <ZoneLine forecast={forecast} />
          <Times forecast={forecast} zone={zone} />
          <p>
            {forecast.center.name} published a summary and gave no danger ratings. Its full text is
            below.
          </p>
        </AvalancheFrame>
      );
    }
    case "expired": {
      const { forecast } = shown;
      return (
        <AvalancheFrame heading={forecast.center.name}>
          <ZoneLine forecast={forecast} />
          <p>
            {forecast.expiresAt
              ? `This avalanche forecast expired ${formatTime(forecast.expiresAt, zone)}, so Medi shows no danger rating.`
              : "This avalanche forecast has no expiry time, so Medi counts it as expired and shows no danger rating."}{" "}
            Check the center for a newer one:{" "}
            <a href={forecast.forecastUrl} rel="noreferrer">
              {forecast.center.name}
            </a>
            .
          </p>
        </AvalancheFrame>
      );
    }
    case "no_zone":
      return (
        <AvalancheFrame>
          <p>
            No US avalanche center forecasts for this point. Medi gets avalanche forecasts from{" "}
            <a href={AVALANCHE_ORG_URL} rel="noreferrer">
              avalanche.org
            </a>
            , which covers US forecast zones only.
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
    case "failed":
      return (
        <AvalancheFrame>
          <ErrorState
            source="The avalanche forecast"
            url={AVALANCHE_ORG_URL}
            reason="Medi couldn't get it from avalanche.org. Try again in a few minutes"
          />
        </AvalancheFrame>
      );
  }
}

async function LiveAvalancheTop({ result, zone }: { result: Result; zone: string }) {
  return <AvalancheTop shown={avalancheShown(await result)} zone={zone} />;
}

/** The danger section beside the summary, with a loading line until the API answers. */
export function AvalancheSlot({ result, zone }: { result: Result; zone: string }) {
  return (
    <Suspense
      fallback={
        <AvalancheFrame>
          <p className="note quiet" role="status">
            Loading the avalanche forecast from avalanche.org.
          </p>
        </AvalancheFrame>
      }
    >
      <LiveAvalancheTop result={result} zone={zone} />
    </Suspense>
  );
}

// --- The center's words, beside the snow by model table ---

function Problem({ problem, center }: { problem: AvalancheProblem; center: string }) {
  const facts = [problem.likelihood, problem.size].filter(Boolean).join(". ");
  return (
    <li className="problem">
      <ProblemRose problem={problem} />
      <div>
        <h3>{problem.name}</h3>
        {facts ? <p>{facts}.</p> : null}
        {problem.locationText ? (
          <p className="visually-hidden">Where: {problem.locationText}.</p>
        ) : null}
      </div>
      {hasWords(problem.discussion) ? (
        <div className="full-text center-text">
          <CenterText html={problem.discussion} label={`${center} ${problem.name}`} />
        </div>
      ) : null}
    </li>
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

/** The quote, problems and full discussion of a current forecast or summary. */
export function AvalancheDetails({ shown, zone }: { shown: AvalancheShown; zone: string }) {
  if (shown.kind === "link_only") {
    return (
      <section className="avalanche-text" aria-label="Avalanche field reports">
        <Observations forecast={shown.forecast} />
      </section>
    );
  }
  if (shown.kind !== "forecast" && shown.kind !== "summary") return null;
  const { forecast } = shown;
  const center = forecast.center.name;
  const problems = toProblems(forecast.problems);
  return (
    <section className="avalanche-text" aria-labelledby="avalanche-text-heading">
      <h2 id="avalanche-text-heading">Avalanche forecast</h2>
      <p className="note quiet">
        Word for word from {center}
        {forecast.author.trim() ? `, by ${forecast.author.trim()}` : ""}. Issued{" "}
        {formatTime(forecast.issuedAt, zone)}.{" "}
        <a href={forecast.forecastUrl} rel="noreferrer">
          Original forecast
        </a>
      </p>
      {hasWords(forecast.bottomLine) ? (
        <blockquote className="quote center-text">
          <CenterText html={forecast.bottomLine} label={`${center} bottom line`} />
        </blockquote>
      ) : null}
      {problems.length > 0 ? (
        <>
          <h3 className="row-heading">Avalanche problems</h3>
          <ul className="problem-list">
            {problems.map((problem) => (
              <Problem key={`${problem.rank}-${problem.name}`} problem={problem} center={center} />
            ))}
          </ul>
        </>
      ) : null}
      {hasWords(forecast.discussion) ? (
        <div className="full-text center-text">
          <h3>Discussion</h3>
          <CenterText html={forecast.discussion} label={`${center} discussion`} />
        </div>
      ) : (
        <p>
          {center}&apos;s full discussion is on its site.{" "}
          <a href={forecast.forecastUrl} rel="noreferrer">
            Read it there
          </a>
          .
        </p>
      )}
      <Observations forecast={forecast} />
    </section>
  );
}

async function LiveAvalancheDetails({ result, zone }: { result: Result; zone: string }) {
  return <AvalancheDetails shown={avalancheShown(await result)} zone={zone} />;
}

/** The center's words beside the table. Nothing shows while it loads: the danger section says so. */
export function AvalancheDetailsSlot({ result, zone }: { result: Result; zone: string }) {
  return (
    <Suspense fallback={null}>
      <LiveAvalancheDetails result={result} zone={zone} />
    </Suspense>
  );
}
