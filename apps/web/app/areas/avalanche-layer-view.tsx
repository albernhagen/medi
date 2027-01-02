"use client";
// The Avalanches layer in the browser (MEDI-695). useAvalanches is what the Areas map and an area's Maps
// view (forecast/maps-view.tsx, MEDI-812) share: when to ask, the dots, the key, the list and the card for
// one avalanche. It asks only while it is on and the base map has stood still, once for each view, range and
// set of filters, and drops a request the map has moved past. On an area's map the same request brings the
// field reports too, when they are switched on (MEDI-813, field-reports-view.tsx). useAvalancheLayer adds the
// Areas map's own switch, time range, filters and pattern. The rules and sentences are in avalanche-layer.ts.
import {
  memo,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";
import { avalanchesFromBrowser } from "../../lib/avalanche-map-client";
import { AspectRose } from "../forecast/aspect-rose";
import { avalancheFacts, roseOf } from "../forecast/recent-avalanches";
import { Credits } from "../forecast/recent-avalanches-view";
import { DASHBOARD_PATH, signInPath } from "../sign-in/session";
import { MAP_ID } from "./areas-map";
import {
  atSamePoint,
  avalancheDay,
  cardFacts,
  CIRCLES,
  countSentence,
  countText,
  failureText,
  FILTERS,
  fitsOneRequest,
  groupCircles,
  LAYER_UNAVAILABLE,
  monthBars,
  NEAR_RANGES,
  NEEDS_BASE_MAP,
  NO_FILTERS,
  NONE_REPORTED,
  pastSeasons,
  queryParams,
  rangeDays,
  rangeWords,
  TOO_WIDE,
  utcDay,
  type AreaInView,
  type AvalancheFilters,
  type AvalancheMap,
  type AvalancheMapResult,
  type AvalancheRange,
  type MapAvalanche,
} from "./avalanche-layer";
import {
  NO_REPORTS,
  ON_THE_AVALANCHE,
  REPORT_GROUPS,
  REPORTS_LOADING,
  REPORTS_NEED_BASE_MAP,
  REPORTS_TOO_WIDE,
  REPORTS_UNAVAILABLE,
  reportsFailure,
  reportsSentence,
  type MapArea,
  type MapFieldReport,
} from "./field-reports";
import { AvalancheReport, ReportCardBody, ReportKey } from "./field-reports-view";
import { dotRadius, TRIGGER_KEY, type AvalancheMarks } from "./avalanche-layer-style";
import "./avalanche-layer.css";
import { onPhone } from "./phone-view";
import type { MapLayer } from "./zone-map";

/** How long the map stands still before the layer asks: a drag or a few zooms in a row ask once. */
export const STILL_MS = 400;

const FILTERS_ID = `${MAP_ID}-avalanche-filters`;

/** An answer, with the view, the range and the page's data it is for. */
interface Answer {
  key: string;
  loadedAt: string | undefined;
  area: AreaInView;
  when: string;
  result: AvalancheMapResult;
}

function Controls({
  on,
  setOn,
  range,
  setRange,
  filterCount,
  filtersOpen,
  openFilters,
  filtersButton,
}: {
  on: boolean;
  setOn: (on: boolean) => void;
  range: AvalancheRange;
  setRange: (range: AvalancheRange) => void;
  filterCount: number;
  filtersOpen: boolean;
  openFilters: () => void;
  filtersButton: RefObject<HTMLButtonElement | null>;
}) {
  return (
    <div className="avalanche-controls">
      <label className="avalanche-switch">
        <input type="checkbox" checked={on} onChange={(event) => setOn(event.target.checked)} />
        Avalanches
      </label>
      {on ? (
        <>
          <select
            className="avalanche-select"
            aria-label="Time range"
            value={range}
            onChange={(event) => setRange(event.target.value)}
          >
            {NEAR_RANGES.map(([value, words]) => (
              <option key={value} value={value}>
                {words}
              </option>
            ))}
            <option value="all">All seasons</option>
            <optgroup label="One season">
              {pastSeasons(utcDay(new Date())).map(({ value, words }) => (
                <option key={value} value={value}>
                  {words}
                </option>
              ))}
            </optgroup>
          </select>
          <button
            ref={filtersButton}
            type="button"
            className="button-quiet avalanche-filters-button"
            aria-expanded={filtersOpen}
            aria-controls={FILTERS_ID}
            onClick={openFilters}
          >
            Filters{filterCount > 0 ? ` (${filterCount})` : ""}
          </button>
        </>
      ) : null}
    </div>
  );
}

/** The five filters: in the page on a wide screen, a sheet at the foot of a phone's. */
function Filters({
  filters,
  setFilters,
  filterCount,
  open,
  onClose,
}: {
  filters: AvalancheFilters;
  setFilters: (filters: AvalancheFilters) => void;
  filterCount: number;
  /** On a phone: whether the sheet shows. */
  open: boolean;
  onClose: () => void;
}) {
  const heading = useRef<HTMLHeadingElement | null>(null);
  useEffect(() => {
    if (open) heading.current?.focus();
  }, [open]);
  return (
    <section
      id={FILTERS_ID}
      className="avalanche-filters avalanche-sheet"
      data-open={open}
      aria-labelledby={`${FILTERS_ID}-heading`}
    >
      <div className="avalanche-sheet-head">
        <h3 id={`${FILTERS_ID}-heading`} ref={heading} tabIndex={-1}>
          Filter avalanches
        </h3>
        {filterCount > 0 ? (
          <button type="button" className="button-quiet" onClick={() => setFilters(NO_FILTERS)}>
            Clear
          </button>
        ) : null}
        <button type="button" className="button-quiet avalanche-sheet-close" onClick={onClose}>
          Close
        </button>
      </div>
      <div className="avalanche-filter-fields">
        {FILTERS.map(({ name, label, options }) => (
          <label key={name}>
            {label}
            <select
              className="avalanche-select"
              value={filters[name]}
              onChange={(event) => setFilters({ ...filters, [name]: event.target.value })}
            >
              {options.map(([value, words]) => (
                <option key={value} value={value}>
                  {words}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
    </section>
  );
}

/** A dot as the map draws it, on the map's own light ground in both themes. */
function Dot({ mark, size }: { mark: string; size: number | null }) {
  const across = 2 * dotRadius(size);
  return (
    <span className="avalanche-swatch" aria-hidden="true">
      <span
        className={`avalanche-dot avalanche-dot-${mark}`}
        style={{ width: across, height: across }}
      />
    </span>
  );
}

function AvalancheKey() {
  return (
    <div className="avalanche-key">
      <ul className="map-key" aria-label="Avalanche trigger key">
        {TRIGGER_KEY.map(({ mark, words }) => (
          <li key={mark}>
            <Dot mark={mark} size={2} />
            {words}
          </li>
        ))}
      </ul>
      <ul className="map-key" aria-label="Avalanche size key">
        {[null, 1, 3, 5].map((size) => (
          <li key={size ?? "none"}>
            <Dot mark="natural" size={size} />
            {size === null ? "No size" : `Size ${size}`}
          </li>
        ))}
      </ul>
    </div>
  );
}

function Pattern({ map }: { map: AvalancheMap }) {
  const rose = roseOf(map.summary.rose);
  const months = monthBars(map.summary.months);
  return (
    <>
      {rose.cells.length > 0 ? (
        <>
          <h4>By aspect and elevation</h4>
          <div className="problem problem-head">
            <AspectRose locations={new Set(rose.cells)} strengths={rose.strengths} />
            <div className="problem-facts">
              {rose.places.map((line) => (
                <p key={line} className="note">
                  {line}
                </p>
              ))}
              <p className="note quiet">
                The centre is above treeline, the outside below it. Stronger colour means more
                avalanches. One reported without an aspect or an elevation isn&apos;t on it.
              </p>
            </div>
          </div>
        </>
      ) : null}
      {months.length > 0 ? (
        <>
          <h4>By month</h4>
          <ul className="avalanche-months">
            {months.map(({ month, count, share }) => (
              <li key={month}>
                <span>{month}</span>
                <span className="avalanche-month-track" aria-hidden="true">
                  <span style={{ width: `${share * 100}%` }} />
                </span>
                <span className="avalanche-month-count">{countText(count)}</span>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </>
  );
}

/** Every dot as a button: the dots are drawn, so this is the way in from a keyboard or screen reader. */
export const AvalancheList = memo(function AvalancheList({
  avalanches,
  onOpen,
}: {
  avalanches: readonly MapAvalanche[];
  onOpen: (id: string) => void;
}) {
  return (
    <details className="avalanche-list">
      <summary>List of these avalanches</summary>
      <ul>
        {avalanches.map((avalanche) => (
          <li key={avalanche.id}>
            <button type="button" onClick={() => onOpen(avalanche.id)}>
              {avalancheDay(avalanche.date)}
              <span className="quiet"> {avalancheFacts(avalanche)}</span>
            </button>
          </li>
        ))}
      </ul>
    </details>
  );
});

/** Any source that couldn't be read, and who the avalanches and field reports were reported to. */
export function ReportedTo({ map }: { map: AvalancheMap }) {
  return (
    <>
      {map.sources
        .filter((source) => source.status !== "ok")
        .map(({ id, name, status }) => (
          <p key={id} className="map-note">
            {status === "stale"
              ? `Some reports to ${name} may be missing.`
              : `Medi couldn't read ${name}, so its reports are missing.`}
          </p>
        ))}
      <Credits credits={map.sources} />
    </>
  );
}

/** The pattern of everything in view, then the list and the sources. */
function Found({ map, onOpen }: { map: AvalancheMap; onOpen: (id: string) => void }) {
  const count = map.summary.avalanches;
  return (
    <section className="avalanche-panel" aria-label="Avalanche pattern">
      {count > 0 ? (
        <>
          <h3>
            {count === 1
              ? "Where this avalanche was"
              : `Pattern of these ${countText(count)} avalanches`}
          </h3>
          <Pattern map={map} />
        </>
      ) : null}
      {map.avalanches.length > 0 ? (
        <AvalancheList avalanches={map.avalanches} onOpen={onOpen} />
      ) : null}
      <ReportedTo map={map} />
    </section>
  );
}

/**
 * The card for one avalanche or field report: what the caller says of it, the link to the original, and a
 * step to the next one at the same point.
 */
function MarkCard({
  mark,
  label,
  sources,
  together,
  onOpen,
  onClose,
  children,
}: {
  mark: MapAvalanche | MapFieldReport;
  label: string;
  sources: AvalancheMap["sources"];
  /** The id of every avalanche and field report drawn at this point, this one's included. */
  together: readonly string[];
  onOpen: (id: string) => void;
  onClose: () => void;
  children: ReactNode;
}) {
  const card = useRef<HTMLElement | null>(null);
  useEffect(() => {
    // In braces: newer browsers answer with a promise, which React would take for the effect's clean-up.
    card.current?.scrollIntoView({ block: "nearest" });
    // Opened from the list below it, the card takes the focus, so the next Tab is on its buttons.
    if (document.activeElement?.closest(".avalanche-list")) card.current?.focus();
  }, [mark.id]);
  const source = sources.find((s) => s.id === mark.source);
  const at = together.indexOf(mark.id);
  const next = together[(at + 1) % together.length]!;
  return (
    <section
      ref={card}
      tabIndex={-1}
      className="map-card avalanche-card avalanche-sheet"
      aria-label={label}
      aria-live="polite"
    >
      {children}
      <div className="map-card-actions">
        <a className="map-open" href={mark.url} rel="noreferrer">
          {source?.url === mark.url ? "Source's reports page" : "Original report"}
        </a>
        {together.length > 1 ? (
          <button type="button" className="button-quiet" onClick={() => onOpen(next)}>
            Next here ({at + 1} of {together.length})
          </button>
        ) : null}
        <button type="button" className="button-quiet" onClick={onClose}>
          Close
        </button>
      </div>
    </section>
  );
}

/** One avalanche: its facts, the reporter's words as plain text, and the field report that tells of it. */
function AvalancheBody({
  avalanche,
  fieldReport,
  area,
  sources,
}: {
  avalanche: MapAvalanche;
  /** Missing while the field reports are off. */
  fieldReport: MapFieldReport | undefined;
  area: MapArea | undefined;
  sources: AvalancheMap["sources"];
}) {
  const { text } = avalanche;
  const source = sources.find((s) => s.id === avalanche.source);
  return (
    <>
      <p className="map-card-name">Avalanche on {avalancheDay(avalanche.date)}</p>
      <dl>
        {cardFacts(avalanche).map(({ name, value }) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      {text ? <p className="avalanche-text">{text}</p> : null}
      {source ? <p className="quiet">Reported to {source.name}.</p> : null}
      {fieldReport ? (
        <AvalancheReport report={fieldReport} area={area} avalanche={avalanche} />
      ) : null}
    </>
  );
}

/**
 * The layer's data and presses: it asks for what the still map shows while `on`, and gives the map its
 * dots, the page the key with the sentence about them, and the card for the one pressed. With `reports` it
 * does the same for the field reports, in the same request, also while the avalanches are off.
 */
export function useAvalanches({
  on,
  reports = false,
  area: about,
  range,
  filters = NO_FILTERS,
  signInTo,
  ringed = false,
  loadedAt,
}: {
  on: boolean;
  /** The field reports' switch. */
  reports?: boolean;
  /** The area the map is about: a field report's card says how far from it that was. */
  area?: MapArea;
  range: AvalancheRange;
  filters?: AvalancheFilters;
  /** Where to come back to after a sign-in, when the session has ended. */
  signInTo: string;
  /** Each dot has a ring round it, for a map with other colours under it. */
  ringed?: boolean;
  /** When the page's data was loaded: a new one asks again where the map stands (MEDI-647). */
  loadedAt?: string;
}) {
  /** What the map shows since it stopped; null while it moves and before it has drawn. */
  const [area, setArea] = useState<AreaInView | null>(null);
  const [noBaseMap, setNoBaseMap] = useState(false);
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [chosenId, setChosenId] = useState<string | null>(null);
  /** What had the focus when the card opened, to give it back. */
  const opener = useRef<Element | null>(null);
  const still = useRef<ReturnType<typeof setTimeout>>(undefined);

  const onArea = useCallback((next: AreaInView | null) => {
    clearTimeout(still.current);
    if (next) still.current = setTimeout(() => setArea(next), STILL_MS);
    else setArea(null);
  }, []);
  useEffect(() => () => clearTimeout(still.current), []);

  const tooWide = area !== null && !fitsOneRequest(area);
  const key =
    (on || reports) && area && !tooWide
      ? queryParams({
          ...area,
          ...rangeDays(range, utcDay(new Date())),
          ...filters,
          include: !reports ? undefined : on ? "reports" : "onlyReports",
        }).toString()
      : null;
  const answered = key !== null && answer?.key === key && answer.loadedAt === loadedAt;
  useEffect(() => {
    if (!key || !area || answered) return;
    const stop = new AbortController();
    avalanchesFromBrowser((input, init) => fetch(input, init), key, stop.signal).then((result) => {
      if (stop.signal.aborted) return;
      if (result === "signed_out") {
        window.location.assign(signInPath(signInTo));
        return;
      }
      setAnswer({ key, loadedAt, area, when: rangeWords(range), result });
    });
    return () => stop.abort();
  }, [key, answered, loadedAt]);

  const shown = (on || reports) && !tooWide && answer?.result.ok ? answer.result.map : null;
  // Missing in the last answer until the one that was asked for with them is in.
  const found = reports ? shown?.fieldReports : undefined;
  const chosenAvalanche = shown?.avalanches.find((avalanche) => avalanche.id === chosenId);
  const chosenReport = found?.reports.find((report) => report.id === chosenId);
  const chosen = chosenAvalanche ?? chosenReport;
  // One that has left the view is forgotten, or its card would come back without a press.
  if (chosenId !== null && !chosen) setChosenId(null);
  const circles = useMemo(
    () => (shown && answer ? groupCircles(shown.groups, answer.area) : []),
    [shown],
  );
  const reportMarks = useMemo(
    () =>
      found &&
      answer && {
        reports: found.reports,
        circles: groupCircles(found.groups, answer.area, "report-group"),
      },
    [found],
  );
  const marks = useMemo<AvalancheMarks | null>(
    () =>
      shown && {
        ...{ avalanches: shown.avalanches, circles, chosen: chosen?.id ?? null, ringed },
        fieldReports: reportMarks ?? undefined,
      },
    [shown, circles, chosen, ringed, reportMarks],
  );

  const open = useCallback((id: string) => {
    // A step to the next avalanche at the point keeps the first one's opener.
    if (!(document.activeElement as HTMLElement | null)?.closest(".avalanche-card")) {
      opener.current = document.activeElement;
    }
    setChosenId(id);
  }, []);
  const dismiss = useCallback(() => setChosenId(null), []);
  const closeCard = () => {
    setChosenId(null);
    (opener.current as HTMLElement | null)?.focus({ preventScroll: true });
  };

  const failure = answered && !answer.result.ok ? answer.result : null;
  const unread =
    shown?.summary.avalanches === 0 && shown.sources.every((s) => s.status === "failed");
  const status = () => {
    if (noBaseMap) return NEEDS_BASE_MAP;
    if (tooWide) return TOO_WIDE;
    if (!answered) return "Loading avalanches.";
    if (failure) return failureText(failure);
    // Nothing was ever read, so "none reported" would be made up.
    if (unread) return LAYER_UNAVAILABLE;
    const { grouped, summary } = shown!;
    if (summary.avalanches === 0) return NONE_REPORTED;
    return `${countSentence(summary.avalanches, answer.when)}${grouped ? ` ${CIRCLES}` : ""}`;
  };
  const reportsUnread = found?.count === 0 && shown!.sources.every((s) => s.status === "failed");
  const reportsStatus = () => {
    if (noBaseMap) return REPORTS_NEED_BASE_MAP;
    if (tooWide) return REPORTS_TOO_WIDE;
    if (failure) return reportsFailure(failure);
    if (!answered || !found) return REPORTS_LOADING;
    if (reportsUnread) return REPORTS_UNAVAILABLE;
    return found.count === 0 ? NO_REPORTS : reportsSentence(found, answer.when);
  };
  const tryAgain = (
    <button type="button" className="button-quiet" onClick={() => setAnswer(null)}>
      Try again
    </button>
  );
  const together = chosen
    ? [...atSamePoint(shown!.avalanches, chosen), ...atSamePoint(found?.reports ?? [], chosen)]
    : [];

  return {
    marks,
    shown,
    /** The field reports on the map one by one; empty while they are off or grouped. */
    reports: found?.reports ?? [],
    chosen,
    onArea,
    onNoBaseMap: () => setNoBaseMap(true),
    open,
    /** Closes the card and leaves the focus where it is: something else takes the card's place. */
    dismiss,
    /** Closes the card and gives the focus back. */
    closeCard,
    /** Drops the answer and the card, for when the layer is turned on or off. */
    forget: () => {
      setAnswer(null);
      setChosenId(null);
    },
    card: chosen ? (
      <MarkCard
        mark={chosen}
        label={chosenAvalanche ? "Selected avalanche" : "Selected field report"}
        sources={shown!.sources}
        together={together.map(({ id }) => id)}
        onOpen={open}
        onClose={closeCard}
      >
        {chosenAvalanche ? (
          <AvalancheBody
            avalanche={chosenAvalanche}
            fieldReport={reports ? chosenAvalanche.fieldReport : undefined}
            area={about}
            sources={shown!.sources}
          />
        ) : (
          <ReportCardBody report={chosenReport!} area={about} sources={shown!.sources} />
        )}
      </MarkCard>
    ) : null,
    /** The sentence about what is on the map, Try again when it didn't load, and the dots' key. */
    summary: (
      <>
        <p className="map-note avalanche-status" role="status">
          {status()}
        </p>
        {failure || unread ? tryAgain : null}
        <AvalancheKey />
      </>
    ),
    /** The same for the field reports. */
    reportsSummary: (
      <>
        <p className="map-note avalanche-status" role="status">
          {reportsStatus()}
        </p>
        {/* One button asks for both: the avalanches' while they are on. */}
        {!on && (failure || reportsUnread) ? tryAgain : null}
        {found?.grouped ? <p className="map-note">{REPORT_GROUPS}</p> : null}
        {/* Grouped avalanches have no cards, so every report is then counted here. */}
        {found && on && !shown!.grouped ? <p className="map-note">{ON_THE_AVALANCHE}</p> : null}
        <ReportKey />
      </>
    ),
  };
}

/** The Areas map's layer for zone-map.tsx. `startOn` opens it turned on: the address named a point. */
export function useAvalancheLayer(startOn: boolean): MapLayer {
  const [on, setOn] = useState(startOn);
  const [range, setRange] = useState<AvalancheRange>("7");
  const [filters, setFilters] = useState(NO_FILTERS);
  const [filtersOpen, setFiltersOpen] = useState(false);
  const filtersButton = useRef<HTMLButtonElement | null>(null);
  const layer = useAvalanches({ on, range, filters, signInTo: DASHBOARD_PATH });
  const { chosen, shown } = layer;

  const closeFilters = () => {
    setFiltersOpen(false);
    filtersButton.current?.focus({ preventScroll: true });
  };
  const turn = (next: boolean) => {
    setOn(next);
    layer.forget();
    setFiltersOpen(false);
  };
  const filterCount = Object.values(filters).filter(Boolean).length;

  return {
    marks: layer.marks,
    onAvalanche: layer.open,
    onArea: layer.onArea,
    onNoBaseMap: layer.onNoBaseMap,
    close: () => {
      layer.dismiss();
      setFiltersOpen(false);
    },
    // The key does what the Close button does, so the focus goes back where it came from.
    escape: () => {
      if (chosen) layer.closeCard();
      else if (filtersOpen) closeFilters();
      else return false;
      return true;
    },
    controls: (
      <Controls
        on={on}
        setOn={turn}
        range={range}
        setRange={setRange}
        filterCount={filterCount}
        filtersOpen={filtersOpen}
        openFilters={() => {
          layer.dismiss();
          setFiltersOpen(true);
          // The sheet covers the foot of the screen, so the map goes to its top.
          if (onPhone()) document.getElementById(MAP_ID)?.scrollIntoView({ block: "start" });
        }}
        filtersButton={filtersButton}
      />
    ),
    card: layer.card,
    panel: on ? (
      <div className="avalanche-panel">
        {layer.summary}
        <Filters
          filters={filters}
          setFilters={setFilters}
          filterCount={filterCount}
          open={filtersOpen && !chosen}
          onClose={closeFilters}
        />
      </div>
    ) : null,
    pattern: shown ? <Found map={shown} onOpen={layer.open} /> : null,
  };
}
