"use client";
// The Areas page's comparison table (MEDI-318, docs/product/redesign.md, "Areas page"): one row per
// saved area, every column a sort button, names A to Z until the user picks a sort, which
// is kept on the device. Each row's glance is a promise from the Next.js server (the browser never
// calls the API, ADR-0032): a row streams in on its own behind a placeholder of its own height, and
// the table re-sorts as rows arrive. The buttons above the table choose which column group shows
// beside the Area column, which holds the danger in a narrow table (MEDI-641). An area's row
// shows its default elevation (MEDI-652); its other elevations are rows of their own under it, opened
// from its button (MEDI-637). Choosing a row
// marks its pin on the map, and a chosen pin marks its row (MEDI-322, area-choice.tsx). A phone shows
// the table or the map, so "Show on map" switches to the map (MEDI-649).
import { Fragment, Suspense, use, useEffect, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import { expiryMarks, UntilExpiry } from "../../components/until-expiry";
import { ENDED_RATING_OVER, endedForecastNote } from "../../lib/ended-forecast";
import { noNewSince } from "../../lib/no-new-forecast";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { spokenLengths } from "../../lib/units";
import { useAreaChoice } from "./area-choice";
import { areaForecastPath, isCustom, type ApiArea } from "./areas";
import { MAP_ID } from "./areas-map";
import {
  areaFacts,
  bandLevel,
  COLUMN_GROUPS,
  columnLabel,
  columnOf,
  COLUMNS,
  dayCell,
  DEFAULT_SORT,
  goodSnowReason,
  GROUP_LABELS,
  hasRatedDay,
  headingGroup,
  highestDanger,
  leadSentence,
  mainSnowCell,
  measuredSnowText,
  moreElevationsText,
  nextSort,
  readOpenAreas,
  readSort,
  recentSlidesHelp,
  recentSlidesLines,
  recentSlidesSources,
  ROW_FAILED_MESSAGE,
  SAME,
  snowpackCell,
  snowpackSources,
  sortedByText,
  sortRows,
  subRows,
  toggleOpen,
  warningWords,
  weekScale,
  windowOf,
  writeOpenAreas,
  writeSort,
  type AreaSort,
  type CellLine,
  type Column,
  type ColumnGroup,
  type CompareRow,
  type SnowCell as SnowCellWords,
  type SnowWindow,
  type SortKey,
  type SubRow,
} from "./compare";
import { CustomTag } from "./custom-tag";
import {
  dangerLine,
  DANGER_WORDS,
  endedAtText,
  type ApiBandDangers,
  type ApiGlance,
  type ApiSnowRange,
  type GlanceResult,
} from "./glance";
import { isPending, useLoadedGlances, type Glances } from "./loaded-glances";
import { deviceStore, MAP_TAB_ID, onPhone } from "./phone-view";

/** The browser's storage for this tab; null on the server or when reading it throws. */
function tabStore(): Storage | null {
  try {
    return typeof window === "undefined" ? null : window.sessionStorage;
  } catch {
    return null;
  }
}

/** Recent slides shows only with Safety chosen; the danger stays beside every group in a wide table. */
const SLIDES_CLASS = "col-safety col-slides";

/** The class that ties a cell to its column group, which a narrow table shows one at a time. */
const groupClass = (column: Column): string =>
  column.key === "recentSlides" ? SLIDES_CLASS : `col-${column.group}`;

/** The weather and wind columns: the last ones, each cell worded by `dayCell`. */
const DAY_COLUMNS = COLUMNS.filter((c) => c.day !== undefined);

/** The sort's direction in words for the table's caption. */
function sortWords(sort: AreaSort): string {
  if (sort.key === "area") return sort.direction === "ascending" ? "A to Z" : "Z to A";
  if (columnOf(sort.key).day !== undefined) {
    return sort.direction === "ascending" ? "lowest first" : "highest first";
  }
  return sort.direction === "ascending" ? "least first" : "most first";
}

/** One cell's lines: every cell of an area's own row holds at least three, loading or loaded. */
function Lines({ children }: { children?: ReactNode }) {
  return <span className="cell-lines">{children}</span>;
}

function Quiet({ children }: { children: ReactNode }) {
  return <span className="muted">{children}</span>;
}

function DangerDay({
  label,
  day,
  none = "No rating",
}: {
  label: string;
  day: ApiBandDangers | null;
  /** What it says for a day with no rated band. */
  none?: string;
}) {
  const level = highestDanger(day);
  return (
    <span className="danger-line">
      <span className="danger-when muted">{label}</span>{" "}
      {level === null ? (
        <Quiet>{none}</Quiet>
      ) : (
        <strong>
          <span className={`danger-chip danger-swatch-${level}`}>{level}</span>{" "}
          {DANGER_WORDS[level - 1]}
        </strong>
      )}
    </span>
  );
}

/**
 * Today's danger. Once the center's forecast starts tomorrow it is the earlier one's, until midnight,
 * and says so; with none saved it says that, since the center may have rated today (MEDI-885).
 */
function TodaysDanger({ avalanche }: { avalanche: ApiGlance["avalanche"] }) {
  const { today, tomorrow, endedToday } = avalanche;
  if (!endedToday) {
    return (
      <DangerDay
        label="Today"
        day={today}
        none={today === null && tomorrow !== null ? "No saved rating" : "No rating"}
      />
    );
  }
  return (
    <UntilExpiry until={endedToday.until} after={ENDED_RATING_OVER}>
      <DangerDay label="Today" day={today} />
      <Quiet>{endedForecastNote(endedAtText(endedToday.endedAt))}</Quiet>
    </UntilExpiry>
  );
}

/**
 * Today's and tomorrow's danger with the problems when either day is rated, or the center's answer in
 * words.
 */
function DangerLines({ avalanche }: { avalanche: ApiGlance["avalanche"] }) {
  const words = <DangerWords avalanche={avalanche} />;
  if (!hasForecast(avalanche)) return words;
  return (
    <UntilExpiry until={avalanche.expiresAt} after={`${noNewSince(avalanche.issuedDate)}.`}>
      {words}
    </UntilExpiry>
  );
}

/** Whether the danger's words come from a forecast in force, which a kept page drops when it ends. */
function hasForecast({ status }: ApiGlance["avalanche"]): boolean {
  return ["rated", "no_rating", "early_season", "summary", "link_only"].includes(status);
}

function DangerWords({ avalanche }: { avalanche: ApiGlance["avalanche"] }) {
  if (hasRatedDay(avalanche)) {
    return (
      <>
        <TodaysDanger avalanche={avalanche} />
        <DangerDay label="Tomorrow" day={avalanche.tomorrow} />
        {avalanche.problems.length > 0 ? <Quiet>{avalanche.problems.join(", ")}</Quiet> : null}
      </>
    );
  }
  // No band ratings: the same words as the forecast page, a colour only beside a rating.
  const line = dangerLine(avalanche);
  if (line.level === null) return <Quiet>{line.lead}</Quiet>;
  return (
    <span className="danger-line danger-line-words">
      <span className={`glance-swatch danger-swatch-${line.level}`} aria-hidden="true" />
      {line.lead} <strong>{line.rating}</strong>
      {line.tail ? <Quiet>. {line.tail}</Quiet> : null}
    </span>
  );
}

/** Percent of normal, the water and the station, or why not. No danger colour: it isn't a rating. */
function SnowpackCell({ glance }: { glance: ApiGlance }) {
  const cell = snowpackCell(glance, useUnits());
  if (typeof cell === "string") {
    return (
      <Lines>
        <Quiet>
          <Measure text={cell} />
        </Quiet>
      </Lines>
    );
  }
  return (
    <Lines>
      {cell.compared ? cell.percent : <Quiet>{cell.percent}</Quiet>}
      <Measure text={cell.water} />
      <Quiet>
        <Measure text={cell.station} />
      </Quiet>
    </Lines>
  );
}

/** The 7-day likely range as a bar on the scale every row shares, so the column reads at a glance. */
function SnowBar({ week, scale }: { week: ApiSnowRange | null; scale: number }) {
  if (!week?.likely) return null;
  const { low, high } = week.likely;
  const top = Math.max(scale, high, 0.1);
  return (
    <span className="snow-bar" aria-hidden="true">
      <span style={{ left: `${(low / top) * 100}%`, width: `${((high - low) / top) * 100}%` }} />
    </span>
  );
}

/**
 * The likely range: "likely 4–8″". A metric one is wider, "likely 10–20 cm", so it may go under "likely",
 * and in a phone's narrow column the unit may go under its numbers (globals.css).
 */
function LikelySnow({ text }: { text: string }) {
  const [numbers, unit] = text.split(" ");
  if (!unit) {
    return (
      <Quiet>
        likely{" "}
        <span className="cell-part">
          <Measure text={text} />
        </span>
      </Quiet>
    );
  }
  return (
    <span className="muted likely-wraps">
      likely{" "}
      <span className="cell-part">
        <span aria-hidden="true">
          <span className="cell-part">{numbers}</span> {unit}
        </span>
        <span className="visually-hidden">{spokenLengths(text)}</span>
      </span>
    </span>
  );
}

/** A window's average over its likely range, or the words or dash of a cell with no numbers. */
function SnowLines({ cell }: { cell: SnowCellWords | string }) {
  if (typeof cell === "string") return cell;
  return (
    <>
      <span className="cell-main">
        <Measure text={cell.average} />
      </span>
      {cell.likely ? <LikelySnow text={cell.likely} /> : null}
      {cell.models ? <Quiet>{cell.models}</Quiet> : null}
      {cell.modelsSplit ? <Quiet>Models split</Quiet> : null}
    </>
  );
}

const LOOKS = { main: "cell-main", plain: undefined, quiet: "muted" };

/** A weather or wind cell's lines; what a screen reader hears can differ from what shows. */
function DayLines({ lines }: { lines: readonly CellLine[] }) {
  return lines.map(({ parts, spoken, look }, i) => {
    const shown = parts.map((part, n) => (
      <Fragment key={n}>
        {n > 0 ? " " : null}
        <span className="cell-part">{part}</span>
      </Fragment>
    ));
    return (
      <span key={i} className={LOOKS[look]}>
        {spoken === parts.join(" ") ? (
          shown
        ) : (
          <>
            <span aria-hidden="true">{shown}</span>
            <span className="visually-hidden">{spoken}</span>
          </>
        )}
      </span>
    );
  });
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
    if (choice.focus) {
      row.current?.querySelector<HTMLElement>("a")?.focus({ preventScroll: true });
    }
  }, [choice, area.id]);
  return (
    <tr
      ref={row}
      role="row"
      className={className}
      aria-current={chosen || undefined}
      onClick={(event) => {
        if ((event.target as Element).closest("a, button")) return;
        choose({ id: area.id, by: "table" });
      }}
    >
      {children}
    </tr>
  );
}

/**
 * The keyboard's and screen reader's way to choose a row, out of sight until it has focus. A phone
 * shows it on every row: it is the way from a row to its pin.
 */
function ShowOnMap({ area }: { area: ApiArea }) {
  const { choose, show } = useAreaChoice();
  return (
    <button
      type="button"
      className="show-on-map"
      onClick={() => {
        // The map is on the page before it is scrolled to.
        flushSync(() => {
          show("map");
          choose({ id: area.id, by: "table" });
        });
        document.getElementById(MAP_ID)?.scrollIntoView({ block: "nearest" });
        if (!onPhone()) return;
        // This button left the page with the list: go to the switch, with the map under it.
        const tab = document.getElementById(MAP_TAB_ID);
        tab?.focus({ preventScroll: true });
        tab?.scrollIntoView({ block: "start" });
      }}
    >
      Show <span className="visually-hidden">{area.name}</span> on map
    </button>
  );
}

/** The rows of an area's other elevations: whether they show, and the button that shows them. */
interface Disclosure {
  open: boolean;
  /** Null where every sub-row always shows: the page for browsers without JavaScript. */
  toggle: (() => void) | null;
}

function AreaCell({
  area,
  glance,
  loading = false,
  more = null,
}: {
  area: ApiArea;
  glance: ApiGlance | null;
  loading?: boolean;
  /** The disclosure button's words and state; null for no button. */
  more?: { text: string; open: boolean; toggle: () => void } | null;
}) {
  const units = useUnits();
  const facts = areaFacts(area, glance, units);
  const warning = glance ? warningWords(glance.avalanche) : null;
  const goodSnow = glance ? goodSnowReason(glance, units) : null;
  const band = glance ? bandLevel(glance) : null;
  return (
    <th scope="row" role="rowheader" className="col-area">
      {band ? (
        <span
          className={`row-danger-band danger-swatch-${band}`}
          aria-hidden="true"
          {...expiryMarks(glance?.avalanche.endedToday?.until ?? glance?.avalanche.expiresAt)}
        />
      ) : null}
      <Lines>
        <a className="area-name" href={areaForecastPath(area)}>
          {isCustom(area) ? (
            <>
              <span className="tagged-name">{area.name}</span> <CustomTag />
            </>
          ) : (
            area.name
          )}
        </a>
        {facts ? (
          <Quiet>
            <Measure text={facts} />
          </Quiet>
        ) : null}
        {warning ? <strong className="glance-warning">{warning}</strong> : null}
        {/* Shown here only in a narrow table, which has no danger column. */}
        {glance ? (
          <span className="area-danger">
            <DangerLines avalanche={glance.avalanche} />
          </span>
        ) : loading ? (
          <span className="area-danger skeletons" aria-hidden="true">
            <span className="skeleton cell-skeleton" />
            <span className="skeleton cell-skeleton" />
          </span>
        ) : null}
        {glance?.thawNote ? <span>{glance.thawNote.text}</span> : null}
        {goodSnow ? (
          // Medi calls snow good only beside a danger rating below High.
          <span {...expiryMarks(glance?.avalanche.expiresAt)}>
            <strong className="good-snow">Good snow</strong> <Measure text={goodSnow} />
          </span>
        ) : null}
      </Lines>
      {more ? (
        <button
          type="button"
          className="more-elevations"
          aria-expanded={more.open}
          onClick={more.toggle}
        >
          <span className="more-mark" aria-hidden="true">
            {more.open ? "▾" : "▸"}
          </span>
          {more.text}
        </button>
      ) : null}
      <ShowOnMap area={area} />
    </th>
  );
}

/**
 * One of an area's other elevations: the area's name for screen readers, then the elevation, and
 * its own snow under the table's columns. No danger band, tag or place on the map of its own.
 */
function ElevationRow({ area, row, scale }: { area: ApiArea; row: SubRow; scale: number }) {
  return (
    <tr role="row" className="area-elevation">
      <th scope="row" role="rowheader" className="col-area">
        <span className="visually-hidden">{area.name}, </span>
        <Measure text={row.heading} />
      </th>
      {row.cells.map(({ column, cell }) => (
        <td key={column.key} role="cell" className={groupClass(column)}>
          <span className="cell-lines">
            {cell === SAME ? (
              <Quiet>{cell}</Quiet>
            ) : Array.isArray(cell) ? (
              <DayLines lines={cell} />
            ) : (
              <SnowLines cell={cell} />
            )}
            {column.key === "next7d" ? <SnowBar week={row.week} scale={scale} /> : null}
          </span>
        </td>
      ))}
    </tr>
  );
}

/** What every area's rows need besides its glance. */
interface RowProps {
  area: ApiArea;
  scale: number;
  elevations: Disclosure;
}

/** A row whose glance came back: every column's numbers or words, then its open sub-rows. */
function GlanceRow({ area, result, scale, elevations }: RowProps & { result: GlanceResult }) {
  const units = useUnits();
  if (!result.ok && "failure" in result) {
    // The user's per-minute API limit held this row back (MEDI-487): say so once across the row.
    return (
      <AreaRow area={area} className="area-failed">
        <AreaCell area={area} glance={null} />
        <td role="cell" colSpan={COLUMNS.length - 1}>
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
          <td key={c.key} role="cell" className={groupClass(c)}>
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
  const others = subRows(glance, units);
  const { open, toggle } = elevations;
  const snow = (key: SnowWindow) => (
    <td role="cell" className="col-snow">
      <Lines>
        <SnowLines cell={mainSnowCell(glance, key, units)} />
        {key === "next7d" ? <SnowBar week={windowOf(glance, key)} scale={scale} /> : null}
      </Lines>
    </td>
  );
  return (
    <>
      <AreaRow area={area}>
        <AreaCell
          area={area}
          glance={glance}
          more={
            toggle && others.length > 0
              ? { text: moreElevationsText(others.length), open, toggle }
              : null
          }
        />
        <td role="cell" className="col-safety">
          <Lines>
            <DangerLines avalanche={glance.avalanche} />
          </Lines>
        </td>
        <td role="cell" className={SLIDES_CLASS}>
          <Lines>
            <DayLines lines={recentSlidesLines(glance)} />
          </Lines>
        </td>
        <td role="cell" className="col-snow">
          <Lines>
            <Measure text={measuredSnowText(glance, units)} />
            {station && station.newSnow24hInches !== null ? (
              <span className="station-name muted">{station.name}</span>
            ) : null}
          </Lines>
        </td>
        <td role="cell" className="col-snowpack">
          <SnowpackCell glance={glance} />
        </td>
        {snow("next24h")}
        {snow("next3d")}
        {snow("next7d")}
        {snow("next14d")}
        {DAY_COLUMNS.map((c) => (
          <td key={c.key} role="cell" className={groupClass(c)}>
            <Lines>
              <DayLines lines={dayCell(glance, c, units)} />
            </Lines>
          </td>
        ))}
      </AreaRow>
      {open
        ? others.map((row, i) => <ElevationRow key={i} area={area} row={row} scale={scale} />)
        : null}
    </>
  );
}

/** Stands in for a row while its glance loads, at a loaded row's height. */
export function PlaceholderRow({ area }: { area: ApiArea }) {
  return (
    <AreaRow area={area} className="area-loading">
      <AreaCell area={area} glance={null} loading />
      {COLUMNS.slice(1).map((c, i) => (
        <td key={c.key} role="cell" className={groupClass(c)}>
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

function StreamedRow({ glance, ...row }: RowProps & { glance: Promise<GlanceResult> }) {
  return <GlanceRow {...row} result={use(glance)} />;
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

/**
 * Under the table: what Recent slides counts, for a reader with no pointer to rest on its heading, and each
 * source of the reports, linked. Nothing until a row with an answer loads.
 */
export function RecentSlidesNote({ rows }: { rows: readonly CompareRow[] }) {
  const units = useUnits();
  const sources = recentSlidesSources(rows);
  if (sources.length === 0) return null;
  return (
    <p className="areas-credit muted">
      Recent slides: <Measure text={recentSlidesHelp(units)} /> Reports from{" "}
      {sources.map((s, i) => (
        <Fragment key={s.name}>
          {i > 0 ? " and " : null}
          <a href={s.url}>{s.name}</a>
        </Fragment>
      ))}
      .
    </p>
  );
}

/**
 * The lead, the column buttons and the table. `glances` holds each area's glance by
 * area id, still streaming in or already here; `notice` is the page's daily-limit sentence;
 * `allOpen` shows every sub-row with no button, for a page that runs without JavaScript.
 */
export function AreasTable({
  areas,
  glances,
  notice,
  allOpen = false,
}: {
  areas: readonly ApiArea[];
  glances: Glances;
  notice?: ReactNode;
  allOpen?: boolean;
}) {
  const [sort, setSort] = useState<AreaSort>(DEFAULT_SORT);
  const [group, setGroup] = useState<ColumnGroup>("snow");
  const [openAreas, setOpenAreas] = useState<readonly string[]>([]);
  // Each glance is noted as it arrives, so the table sorts by what has loaded so far.
  const loaded = useLoadedGlances(glances);

  // The saved sort and the open areas are read after the first paint, so the server's markup and
  // the browser's agree. The saved sort's column shows, so the rows' order is explained on screen.
  useEffect(() => {
    const saved = readSort(deviceStore());
    if (saved) {
      setSort(saved);
      const { group: sorted } = columnOf(saved.key);
      if (sorted !== "area") setGroup(sorted);
    }
    setOpenAreas(readOpenAreas(tabStore()));
  }, []);

  // An area with no promise has nothing coming: it counts as not loaded, not as loading.
  const rows = areas.map((area) => ({
    area,
    result: loaded[area.id] ?? (glances[area.id] ? null : ({ ok: false } as const)),
  }));
  const sorted = sortRows(rows, sort);
  const units = useUnits();
  const sentence = leadSentence(rows, units);
  const loading = rows.some((row) => row.result === null);
  const scale = weekScale(rows);

  const choose = (key: SortKey) => {
    const next = nextSort(sort, key);
    setSort(next);
    writeSort(deviceStore(), next);
  };
  const toggleArea = (id: string) => {
    const next = toggleOpen(openAreas, id);
    setOpenAreas(next);
    writeOpenAreas(tabStore(), next);
  };

  return (
    <>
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
          <button
            key={g}
            type="button"
            // For the kept copy of the page, where a script of its own changes the columns.
            data-shows-group={g}
            aria-pressed={group === g}
            onClick={() => setGroup(g)}
          >
            {GROUP_LABELS[g]}
          </button>
        ))}
      </div>
      <div className="areas-table-wrap">
        <table className="areas-table" role="table" data-group={group}>
          <caption className="visually-hidden">
            Your areas, sorted by {sortedByText(columnOf(sort.key), rows)}, {sortWords(sort)}
          </caption>
          <thead role="rowgroup">
            <tr role="row">
              {COLUMNS.map((c) => {
                const active = sort.key === c.key;
                return (
                  <th
                    key={c.key}
                    scope="col"
                    role="columnheader"
                    className={groupClass(c)}
                    aria-sort={active ? sort.direction : undefined}
                  >
                    <button
                      type="button"
                      className="sort-button"
                      title={c.key === "recentSlides" ? recentSlidesHelp(units) : undefined}
                      onClick={() => choose(c.key)}
                    >
                      {headingGroup(c) ? (
                        <span className="visually-hidden heading-group">{headingGroup(c)} </span>
                      ) : null}
                      {columnLabel(c, rows)}
                      <span className="sort-mark" aria-hidden="true">
                        {active ? (sort.direction === "ascending" ? "▲" : "▼") : ""}
                      </span>
                    </button>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody role="rowgroup">
            {sorted.map(({ area }) => {
              // An area with no glance has nothing coming: it shows as not loaded.
              const glance = glances[area.id] ?? { ok: false };
              const row: RowProps = {
                area,
                scale,
                elevations: allOpen
                  ? { open: true, toggle: null }
                  : { open: openAreas.includes(area.id), toggle: () => toggleArea(area.id) },
              };
              // Only a row still on its way gets a boundary: React may send a boundary's content
              // apart from the page even when it is ready, and a script puts it in place.
              return isPending(glance) ? (
                <Suspense key={area.id} fallback={<PlaceholderRow area={area} />}>
                  <StreamedRow {...row} glance={glance} />
                </Suspense>
              ) : (
                <GlanceRow key={area.id} {...row} result={glance} />
              );
            })}
          </tbody>
        </table>
      </div>
      <SnowpackCredit rows={rows} />
      <RecentSlidesNote rows={rows} />
    </>
  );
}
