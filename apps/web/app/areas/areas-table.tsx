"use client";
// The Areas page's comparison table (MEDI-318, docs/product/redesign.md, "Areas page"): one row per
// saved area, every column a sort button, names A to Z until the user picks a sort, which
// is kept on the device. Each row's glance is a promise from the Next.js server (the browser never
// calls the API, ADR-0032): a row streams in on its own behind a placeholder of its own height, and
// the table re-sorts as rows arrive. Where eight columns don't fit, Snow, Safety, Freezing level and
// Snowpack buttons choose which column group shows beside the Area column. Choosing a row marks its
// pin on the map, and a chosen pin marks its row (MEDI-322, area-choice.tsx).
import { Suspense, use, useEffect, useRef, useState, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { useAreaChoice } from "./area-choice";
import { AREA_LIMIT, areaForecastPath, type ApiArea } from "./areas";
import { MAP_ID } from "./areas-map";
import {
  areaFacts,
  COLUMN_GROUPS,
  COLUMNS,
  DEFAULT_SORT,
  elevationLines,
  fetchTimeText,
  freezingAgainstArea,
  freezingText,
  GROUP_LABELS,
  highestDanger,
  leadSentence,
  measuredSnowText,
  nextSort,
  readSort,
  ROW_FAILED_MESSAGE,
  snowCellText,
  snowpackCell,
  snowpackSources,
  sortRows,
  warningWords,
  windowOf,
  writeSort,
  type AreaSort,
  type Column,
  type ColumnGroup,
  type CompareRow,
  type SortKey,
} from "./compare";
import {
  dangerLine,
  DANGER_WORDS,
  type ApiBandDangers,
  type ApiGlance,
  type GlanceResult,
} from "./glance";
import { isPending, useLoadedGlances, type Glances } from "./loaded-glances";

/** The browser's localStorage, or null on the server or when reading it throws. */
function storage(): Storage | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

/** The class that ties a cell to its column group, which phones show one at a time. */
function groupClass(column: Column): string {
  return column.group ? `col-${column.group}` : "col-area";
}

const column = (key: SortKey): Column => COLUMNS.find((c) => c.key === key) ?? COLUMNS[0]!;

/** The sort's direction in words for the table's caption. */
function sortWords(sort: AreaSort): string {
  if (sort.key === "area") return sort.direction === "ascending" ? "A to Z" : "Z to A";
  return sort.direction === "ascending" ? "least first" : "most first";
}

/** One cell's lines: every cell holds three, so a placeholder row is as tall as a loaded one. */
function Lines({ children }: { children?: ReactNode }) {
  return <span className="cell-lines">{children}</span>;
}

function Quiet({ children }: { children: ReactNode }) {
  return <span className="muted">{children}</span>;
}

/** A day's three bands as a small mark, top band first. The words beside it carry the meaning. */
function DangerMark({ day }: { day: ApiBandDangers }) {
  return (
    <span className="danger-mark" aria-hidden="true">
      {[day.above, day.near, day.below].map((level, i) => (
        <span
          key={i}
          className={level !== null && level >= 1 && level <= 5 ? `danger-swatch-${level}` : ""}
        />
      ))}
    </span>
  );
}

function DangerDay({ label, day }: { label: string; day: ApiBandDangers | null }) {
  const level = highestDanger(day);
  if (!day || level === null) {
    return (
      <span className="danger-line">
        <span className="danger-when muted">{label}</span> <Quiet>No rating</Quiet>
      </span>
    );
  }
  return (
    <span className="danger-line">
      <span className="danger-when muted">{label}</span>{" "}
      <span className="danger-rating">
        <DangerMark day={day} />
        <strong>
          {level} {DANGER_WORDS[level - 1]}
        </strong>
      </span>
    </span>
  );
}

/** Today's and tomorrow's danger with today's problems, or the center's answer in words. */
function DangerCell({ glance }: { glance: ApiGlance }) {
  const { avalanche } = glance;
  if (highestDanger(avalanche.today) !== null) {
    return (
      <Lines>
        <DangerDay label="Today" day={avalanche.today} />
        <DangerDay label="Tomorrow" day={avalanche.tomorrow} />
        {avalanche.problems.length > 0 ? <Quiet>{avalanche.problems.join(", ")}</Quiet> : null}
      </Lines>
    );
  }
  // No band ratings: the same words as the forecast page, a colour only beside a rating.
  const line = dangerLine(avalanche);
  return (
    <Lines>
      {line.level === null ? (
        <Quiet>{line.lead}</Quiet>
      ) : (
        <span className="danger-line danger-line-words">
          <span className={`glance-swatch danger-swatch-${line.level}`} aria-hidden="true" />
          {line.lead} <strong>{line.rating}</strong>
          {line.tail ? <Quiet>. {line.tail}</Quiet> : null}
        </span>
      )}
    </Lines>
  );
}

/** Percent of normal, the water and the station, or a dash. No danger colour: it isn't a rating. */
function SnowpackCell({ glance }: { glance: ApiGlance }) {
  const cell = snowpackCell(glance);
  if (!cell) {
    return <Lines>–</Lines>;
  }
  return (
    <Lines>
      {cell.compared ? cell.percent : <Quiet>{cell.percent}</Quiet>}
      <Measure text={cell.water} />
      <Quiet>{cell.station}</Quiet>
    </Lines>
  );
}

/** Today's and tomorrow's freezing level, each lowest to highest, then how today sits against the area. */
function FreezingCell({ glance }: { glance: ApiGlance }) {
  if (glance.weather.status !== "ok") {
    return (
      <Lines>
        <Quiet>{freezingText(glance, "freezingToday")}</Quiet>
      </Lines>
    );
  }
  const against = freezingAgainstArea(glance);
  return (
    <Lines>
      <span className="danger-line">
        <span className="danger-when muted">Today</span>{" "}
        <span className="freezing-feet">{freezingText(glance, "freezingToday")}</span>
      </span>
      <span className="danger-line">
        <span className="danger-when muted">Tomorrow</span>{" "}
        <span className="freezing-feet">{freezingText(glance, "freezingTomorrow")}</span>
      </span>
      {against ? <Quiet>{against}</Quiet> : null}
    </Lines>
  );
}

/** The 7-day range as a bar against the snowiest area, so the column reads at a glance. */
function SnowBar({ glance, scale }: { glance: ApiGlance; scale: number }) {
  const week = windowOf(glance, "next7d");
  if (!week) return null;
  const top = Math.max(scale, week.high, 0.1);
  return (
    <span className="snow-bar" aria-hidden="true">
      <span
        style={{
          left: `${(week.low / top) * 100}%`,
          width: `${((week.high - week.low) / top) * 100}%`,
        }}
      />
    </span>
  );
}

/**
 * An area's row. A press anywhere but on its links and buttons chooses it, and "Show on map" does
 * the same from the keyboard. The chosen row carries `aria-current` and a ring; one chosen from its
 * pin scrolls into view.
 */
function AreaRow({
  area,
  className,
  children,
}: {
  area: ApiArea;
  className?: string;
  children: ReactNode;
}) {
  const { choice, choose } = useAreaChoice();
  const row = useRef<HTMLTableRowElement | null>(null);
  const chosen = choice?.id === area.id;
  useEffect(() => {
    if (choice?.id !== area.id || choice.by !== "map") return;
    const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    row.current?.scrollIntoView({ block: "center", behavior: still ? "auto" : "smooth" });
  }, [choice, area.id]);
  return (
    <tr
      ref={row}
      className={className}
      aria-current={chosen || undefined}
      onClick={(event) => {
        if ((event.target as Element).closest("a, button, summary")) return;
        choose({ id: area.id, by: "table" });
      }}
    >
      {children}
    </tr>
  );
}

/** The keyboard's and screen reader's way to choose a row: out of sight until it has focus. */
function ShowOnMap({ area }: { area: ApiArea }) {
  const { choose } = useAreaChoice();
  return (
    <button
      type="button"
      className="show-on-map"
      onClick={() => {
        choose({ id: area.id, by: "table" });
        document.getElementById(MAP_ID)?.scrollIntoView({ block: "nearest" });
      }}
    >
      Show <span className="visually-hidden">{area.name}</span> on map
    </button>
  );
}

function AreaCell({ area, glance }: { area: ApiArea; glance: ApiGlance | null }) {
  const facts = glance ? areaFacts(glance) : "";
  const warning = glance ? warningWords(glance.avalanche) : null;
  // An area that follows more than one elevation lists each one's snow (MEDI-350); the snow
  // columns show the range across them.
  const elevations = glance ? elevationLines(glance) : [];
  return (
    <th scope="row" className="col-area">
      <Lines>
        <a className="area-name" href={areaForecastPath(area)}>
          {area.name}
        </a>
        {facts ? <Quiet>{facts}</Quiet> : null}
        {warning ? <strong className="glance-warning">{warning}</strong> : null}
      </Lines>
      {elevations.length > 0 ? (
        <details className="area-elevations">
          <summary>Snow at {elevations.length} elevations</summary>
          <ul>
            {elevations.map((line) => (
              <li key={line}>
                <Measure text={line} />
              </li>
            ))}
          </ul>
        </details>
      ) : null}
      <ShowOnMap area={area} />
    </th>
  );
}

/** A row whose glance came back: every column's numbers or words. */
function GlanceRow({
  area,
  result,
  scale,
}: {
  area: ApiArea;
  result: GlanceResult;
  scale: number;
}) {
  if (!result.ok && "failure" in result) {
    // The user's per-minute API limit held this row back (MEDI-487): say so once across the row.
    return (
      <AreaRow area={area} className="area-failed">
        <AreaCell area={area} glance={null} />
        <td colSpan={COLUMNS.length - 1}>
          <Lines>
            <Quiet>{tooManyRequestsText(result.retryAfterSeconds)}</Quiet>
          </Lines>
        </td>
      </AreaRow>
    );
  }
  if (!result.ok) {
    return (
      <AreaRow area={area} className="area-failed">
        <AreaCell area={area} glance={null} />
        {COLUMNS.slice(1).map((c) => (
          <td key={c.key} className={groupClass(c)}>
            <Lines>
              <Quiet>{ROW_FAILED_MESSAGE}</Quiet>
            </Lines>
          </td>
        ))}
      </AreaRow>
    );
  }
  const { glance } = result;
  const station = glance.station;
  return (
    <AreaRow area={area}>
      <AreaCell area={area} glance={glance} />
      <td className="col-safety">
        <DangerCell glance={glance} />
      </td>
      <td className="col-snow">
        <Lines>
          <Measure text={measuredSnowText(glance)} />
          {station && station.newSnow24hInches !== null ? <Quiet>{station.name}</Quiet> : null}
        </Lines>
      </td>
      <td className="col-snowpack">
        <SnowpackCell glance={glance} />
      </td>
      <td className="col-snow">
        <Lines>
          <Measure text={snowCellText(glance, "next24h")} />
        </Lines>
      </td>
      <td className="col-snow">
        <Lines>
          <Measure text={snowCellText(glance, "next3d")} />
        </Lines>
      </td>
      <td className="col-snow">
        <Lines>
          <Measure text={snowCellText(glance, "next7d")} />
          <SnowBar glance={glance} scale={scale} />
        </Lines>
      </td>
      <td className="col-freezing">
        <FreezingCell glance={glance} />
      </td>
    </AreaRow>
  );
}

/** Stands in for a row while its glance loads, at a loaded row's height. */
export function PlaceholderRow({ area }: { area: ApiArea }) {
  return (
    <AreaRow area={area} className="area-loading">
      <AreaCell area={area} glance={null} />
      {COLUMNS.slice(1).map((c, i) => (
        <td key={c.key} className={groupClass(c)}>
          {i === 0 ? <span className="visually-hidden">Loading</span> : null}
          <span className="cell-lines skeletons" aria-hidden="true">
            <span className="skeleton cell-skeleton" />
            <span className="skeleton cell-skeleton cell-skeleton-short" />
          </span>
        </td>
      ))}
    </AreaRow>
  );
}

function StreamedRow({
  area,
  glance,
  scale,
}: {
  area: ApiArea;
  glance: Promise<GlanceResult>;
  scale: number;
}) {
  return <GlanceRow area={area} result={use(glance)} scale={scale} />;
}

/**
 * Under the table: each snowpack source among the loaded rows, linked, with the statement a licence
 * asks for (British Columbia's Open Government Licence). Nothing until a row with a snowpack loads.
 */
export function SnowpackCredit({ rows }: { rows: readonly CompareRow[] }) {
  const credits = snowpackSources(rows);
  if (credits.length === 0) return null;
  return (
    <p className="areas-credit muted">
      Snowpack from{" "}
      {credits.map((s, i) => (
        <span key={s.name}>
          {i > 0 ? " and " : null}
          {s.url ? <a href={s.url}>{s.name}</a> : s.name}
        </span>
      ))}
      .
      {credits
        .filter((s) => s.attribution)
        .map((s) => (
          <span key={`${s.name}-attribution`}> {s.attribution}</span>
        ))}
    </p>
  );
}

/** The fetch time in the browser's own time zone; UTC on the server and the first paint. */
function FetchTime({ at }: { at: string }) {
  const [zone, setZone] = useState<string | undefined>("UTC");
  useEffect(() => setZone(undefined), []);
  return <time dateTime={at}>{fetchTimeText(at, zone)}</time>;
}

/**
 * The lead, the phone's column buttons and the table. `glances` holds each area's glance by area
 * id, still streaming in or already here; `fetchedAt` is when the server asked for them; `notice` is the page's daily-limit sentence.
 */
export function AreasTable({
  areas,
  glances,
  fetchedAt,
  notice,
}: {
  areas: readonly ApiArea[];
  glances: Glances;
  fetchedAt: string;
  notice?: ReactNode;
}) {
  const [sort, setSort] = useState<AreaSort>(DEFAULT_SORT);
  const [group, setGroup] = useState<ColumnGroup>("snow");
  // Each glance is noted as it arrives, so the table sorts by what has loaded so far.
  const loaded = useLoadedGlances(glances);

  // The saved sort is read after the first paint, so the server's markup and the browser's agree.
  useEffect(() => {
    const saved = readSort(storage());
    if (saved) setSort(saved);
  }, []);

  // An area with no promise has nothing coming: it counts as not loaded, not as loading.
  const rows = areas.map((area) => ({
    area,
    result: loaded[area.id] ?? (glances[area.id] ? null : ({ ok: false } as const)),
  }));
  const sorted = sortRows(rows, sort);
  const sentence = leadSentence(rows);
  const loading = rows.some((row) => row.result === null);
  const scale = Math.max(
    0,
    ...rows.map(({ result }) => (result?.ok ? (windowOf(result.glance, "next7d")?.high ?? 0) : 0)),
  );

  const choose = (key: SortKey) => {
    const next = nextSort(sort, key);
    setSort(next);
    writeSort(storage(), next);
  };
  const sortedBy = column(sort.key);

  return (
    <>
      <p className="areas-lead muted">
        Fetched <FetchTime at={fetchedAt} />. {areas.length} of {AREA_LIMIT} areas.
      </p>
      {sentence ? (
        <p className="areas-sentence">
          <Measure text={sentence} />
        </p>
      ) : loading ? (
        <p className="areas-sentence skeletons" aria-hidden="true">
          <span className="skeleton areas-sentence-skeleton" />
        </p>
      ) : null}
      {notice}
      <div className="areas-groups" role="group" aria-label="Columns to show">
        {COLUMN_GROUPS.map((g) => (
          <button key={g} type="button" aria-pressed={group === g} onClick={() => setGroup(g)}>
            {GROUP_LABELS[g]}
          </button>
        ))}
      </div>
      <div className="areas-table-wrap">
        <table className="areas-table" data-group={group}>
          <caption className="visually-hidden">
            Your areas, sorted by {sortedBy.label}, {sortWords(sort)}
          </caption>
          <thead>
            <tr>
              {COLUMNS.map((c) => {
                const active = sort.key === c.key;
                return (
                  <th
                    key={c.key}
                    scope="col"
                    className={groupClass(c)}
                    aria-sort={active ? sort.direction : undefined}
                  >
                    <button type="button" className="sort-button" onClick={() => choose(c.key)}>
                      {c.label}
                      <span className="sort-mark" aria-hidden="true">
                        {active ? (sort.direction === "ascending" ? "▲" : "▼") : ""}
                      </span>
                    </button>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {sorted.map(({ area }) => {
              // An area with no glance has nothing coming: it shows as not loaded.
              const glance = glances[area.id] ?? { ok: false };
              // Only a row still on its way gets a boundary: React may send a boundary's content
              // apart from the page even when it is ready, and a script puts it in place.
              return isPending(glance) ? (
                <Suspense key={area.id} fallback={<PlaceholderRow area={area} />}>
                  <StreamedRow area={area} glance={glance} scale={scale} />
                </Suspense>
              ) : (
                <GlanceRow key={area.id} area={area} result={glance} scale={scale} />
              );
            })}
          </tbody>
        </table>
      </div>
      <SnowpackCredit rows={rows} />
    </>
  );
}
