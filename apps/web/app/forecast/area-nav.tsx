"use client";

// The area page's sub nav (MEDI-706, docs/features/area-views.md): one link per view, pinned under
// the top of the screen while the view scrolls. The links work without JavaScript, except a tab that
// waits for a slow answer. This adds the rest: the pin's state, the way out for the charts' stake row, the fades at a cut-off edge, and
// the move to the view an old link's #section lives in. The rules are in area-view.ts, and what a press
// on a tab does to the view under the bar is in view-change.tsx.
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import {
  Suspense,
  use,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type Ref,
  type UIEventHandler,
} from "react";
import { checkName } from "../areas/areas";
import type { AreaTab } from "./area-tabs";
import { centred, cutEdges, placeBar, viewForSection, viewHref, viewNamed } from "./area-view";
import { AREA_VIEWS, sectionNamed, VIEW_LABELS, type AreaView } from "./page-sections";
import { useViewChange, ViewChange } from "./view-change";

/** A tab's place in the row, empty: the name is drawn by CSS and hidden, so nothing reads it out. */
function HeldTab({ view }: { view: AreaView }) {
  return <li className="area-nav-held" aria-hidden="true" data-name={VIEW_LABELS[view]} />;
}

/** "held" keeps a tab's place for the page that is loading. */
type NavTab = AreaTab | { view: AreaView; has: "held" };

const isLate = <T,>(answer: T | Promise<T>): answer is Promise<T> =>
  typeof (answer as Promise<T> | null)?.then === "function";

/**
 * What a slow answer says, for a part that stays on screen while another view loads. It waits for the
 * first answer only: each view asks again, and the last answer shows until the next one is in, so
 * nothing blinks and the new view isn't held back. An answer that never comes changes nothing.
 */
function useLastAnswer<T>(next: T | Promise<T>): T {
  const [first] = useState<{ answer: T | Promise<T> }>({ answer: next });
  const [last, setLast] = useState<{ answer: T } | null>(null);
  useEffect(() => {
    let current = true;
    const keep = (answer: T) => {
      if (current) setLast({ answer });
    };
    if (isLate(next)) next.then(keep, () => {});
    else keep(next);
    return () => {
      current = false;
    };
  }, [next]);
  if (!isLate(next)) return next;
  if (last) return last.answer;
  return isLate(first.answer) ? use(first.answer) : first.answer;
}

function WhenHas({ has, children }: { has: AreaTab["has"]; children: ReactNode }) {
  return useLastAnswer<boolean>(has) ? children : null;
}

/** A tab, or its place held empty while only a slow answer can say if the point has it. */
function Tab({ view, has, children }: AreaTab & { children: ReactNode }) {
  // Whatever it first stood in stays around it: another frame would make a new link, without the focus.
  const [late] = useState(has !== true);
  const tab = <WhenHas has={has}>{children}</WhenHas>;
  return late ? <Suspense fallback={<HeldTab view={view} />}>{tab}</Suspense> : tab;
}

function LastDanger({ chip }: { chip: Promise<ReactNode> }) {
  return useLastAnswer<ReactNode>(chip);
}

/** Today's danger beside "Avalanche", with its place held until the first answer. */
export function LateDanger({ chip }: { chip: Promise<ReactNode> }) {
  return (
    <Suspense fallback={<span className="area-nav-danger" />}>
      <LastDanger chip={chip} />
    </Suspense>
  );
}

/**
 * The bar's markup, also used by the loading state. A tab that waits for a slow answer holds its
 * place until it comes, so the names after it don't move when it shows (MEDI-757).
 */
export function AreaNavView({
  tabs,
  query,
  danger = null,
  name = null,
  className = "area-nav",
  navRef,
  rowRef,
  listRef,
  onRowScroll,
  onChoose,
}: {
  tabs: readonly NavTab[];
  /** The address's query, which every link keeps. */
  query: string;
  /** Today's danger, after the word "Avalanche". */
  danger?: ReactNode;
  /** The area's name, on a pinned bar only. */
  name?: string | null;
  className?: string;
  navRef?: Ref<HTMLElement>;
  rowRef?: Ref<HTMLDivElement>;
  listRef?: Ref<HTMLUListElement>;
  onRowScroll?: UIEventHandler<HTMLDivElement>;
  /** Called with the view whose tab was pressed, before the page starts to load it. */
  onChoose?: (view: AreaView) => void;
}) {
  const { marked, choose } = useViewChange();
  return (
    <nav ref={navRef} className={className} aria-label="Area sections">
      <div className="forecast-wrap area-nav-inner">
        {name ? (
          // The heading already says it to a screen reader.
          <span className="area-nav-name" aria-hidden="true">
            {name}
          </span>
        ) : null}
        <div ref={rowRef} className="area-nav-row" onScroll={onRowScroll}>
          <ul ref={listRef}>
            {tabs.map(({ view, has }) => {
              if (has === "held") return <HeldTab key={view} view={view} />;
              const href = viewHref(query, view);
              return (
                <Tab key={view} view={view} has={has}>
                  <li>
                    {/* No prefetch: each view asks the API for its own data, so only a press loads it.
                        A press that opens a new tab or window never gets to onNavigate. */}
                    <Link
                      href={href}
                      prefetch={false}
                      aria-current={view === marked ? "page" : undefined}
                      onNavigate={(event) => {
                        event.preventDefault();
                        onChoose?.(view);
                        choose(view, href);
                      }}
                    >
                      <span className="area-nav-text">{VIEW_LABELS[view]}</span>
                      {view === "avalanche" ? danger : null}
                    </Link>
                  </li>
                </Tab>
              );
            })}
          </ul>
        </div>
      </div>
    </nav>
  );
}

/** From a press on the pinned bar until its view has come. Outside React, so it outlives the bar. */
let opensAtTop = false;

/** What a reader does to move the page. */
const READER_MOVES = ["wheel", "touchmove", "keydown"] as const;

/** How long to wait for a section that streams in late, before leaving the page where it is. */
const SECTION_WAIT_MS = 15_000;

/** Scrolls to an element once the page has it, unless the reader moves first. Returns the way out. */
function scrollToSection(id: string): () => void {
  const go = () => {
    const section = document.getElementById(id);
    section?.scrollIntoView({ block: "start" });
    return section !== null;
  };
  if (go()) return () => {};
  const observer = new MutationObserver(() => {
    if (go()) stop();
  });
  const timer = setTimeout(stop, SECTION_WAIT_MS);
  function stop() {
    clearTimeout(timer);
    observer.disconnect();
    for (const move of READER_MOVES) window.removeEventListener(move, stop);
  }
  observer.observe(document.body, { childList: true, subtree: true });
  for (const move of READER_MOVES) window.addEventListener(move, stop, { passive: true });
  return stop;
}

export function AreaNav({
  tabs,
  query,
  danger,
  name,
}: {
  tabs: readonly AreaTab[];
  /** The query the server read. The browser's own is newer once a day is chosen. */
  query: string;
  danger?: ReactNode;
  name: string;
}) {
  const router = useRouter();
  const { current, marked } = useViewChange();
  const live = useSearchParams()?.toString();
  const mark = useRef<HTMLDivElement>(null);
  const nav = useRef<HTMLElement>(null);
  const row = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const [pinned, setPinned] = useState(false);
  // Until the browser has looked, the bar sticks by CSS alone.
  const [away, setAway] = useState(false);
  const [edges, setEdges] = useState({ start: false, end: false });

  const readEdges = () => {
    if (!row.current) return;
    const next = cutEdges(row.current);
    setEdges((last) => (last.start === next.start && last.end === next.end ? last : next));
  };

  useEffect(() => {
    let frame = 0;
    const place = () => {
      frame = 0;
      if (!mark.current || !nav.current) return;
      const stick = parseFloat(getComputedStyle(nav.current).top) || 0;
      const markTop = mark.current.getBoundingClientRect().top;
      const stake = document.querySelector(".field-sticky")?.getBoundingClientRect() ?? null;
      const bar = { mark: markTop, height: nav.current.offsetHeight, stick, row: stake };
      const next = placeBar(bar);
      nav.current.style.transform = next.shift === 0 ? "" : `translateY(${next.shift}px)`;
      setPinned(next.pinned);
      setAway(markTop < stick - 0.5 && !next.pinned);
    };
    const soon = () => {
      frame ||= requestAnimationFrame(place);
    };
    place();
    window.addEventListener("scroll", soon, { passive: true });
    window.addEventListener("resize", soon);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", soon);
      window.removeEventListener("resize", soon);
    };
  }, [current, marked]);

  // The current link starts in view, and again when a late answer changes the row's width.
  useEffect(() => {
    const show = () => {
      const link = list.current?.querySelector<HTMLElement>('[aria-current="page"]');
      if (!link || !row.current) return;
      const from = row.current.getBoundingClientRect().left - row.current.scrollLeft;
      const box = link.getBoundingClientRect();
      row.current.scrollLeft = centred(
        { left: box.left - from, width: box.width },
        row.current.clientWidth,
      );
      readEdges();
    };
    show();
    if (!list.current || !row.current) return;
    const observer = new ResizeObserver(show);
    observer.observe(list.current);
    observer.observe(row.current);
    return () => observer.disconnect();
  }, [marked]);

  // A view chosen from the pinned bar shows from its top, with the bar still pinned: its loading shapes
  // first, then the view itself, because the header above may change height with it.
  useLayoutEffect(() => {
    if (!opensAtTop || !mark.current || !nav.current) return;
    const stick = parseFloat(getComputedStyle(nav.current).top) || 0;
    const top = mark.current.getBoundingClientRect().top + window.scrollY - stick;
    // One pixel past its place in the page, so it is pinned and not just touching the top. A whole
    // number, because a browser may round a fraction down to less than that.
    window.scrollTo(0, Math.ceil(top) + 1);
    if (marked === current) {
      opensAtTop = false;
      return;
    }
    // A reader who scrolls while it loads is left where they are.
    const stay = () => {
      opensAtTop = false;
    };
    for (const move of READER_MOVES) window.addEventListener(move, stay, { passive: true });
    return () => {
      for (const move of READER_MOVES) window.removeEventListener(move, stay);
    };
  }, [current, marked]);

  const views = tabs.map((tab) => tab.view).join();
  useEffect(() => {
    let stop = () => {};
    const open = () => {
      stop();
      const { hash, search } = window.location;
      const asked = new URLSearchParams(search).get("view");
      const home = viewForSection(hash, asked, current, views.split(",") as AreaView[]);
      if (home) {
        router.replace(viewHref(search, home, hash.slice(1)), { scroll: false });
      } else if (sectionNamed(hash.slice(1))) {
        stop = scrollToSection(hash.slice(1));
      }
    };
    open();
    window.addEventListener("hashchange", open);
    return () => {
      stop();
      window.removeEventListener("hashchange", open);
    };
  }, [current, views, router]);

  const className = [
    "area-nav",
    pinned ? "pinned" : "",
    away ? "away" : "",
    edges.start ? "cut-start" : "",
    edges.end ? "cut-end" : "",
  ]
    .filter(Boolean)
    .join(" ");
  return (
    <>
      <div ref={mark} aria-hidden="true" />
      <AreaNavView
        tabs={tabs}
        query={live ? live : query}
        danger={danger}
        name={pinned ? name : null}
        className={className}
        navRef={nav}
        rowRef={row}
        listRef={list}
        onRowScroll={readEdges}
        onChoose={(view) => {
          if (view !== marked) opensAtTop = pinned;
        }}
      />
    </>
  );
}

/**
 * Loading: the name the link gave, and every view a point usually has, with the asked one marked. The
 * danger's place is held, and Tomer's for a saved area, so the names stay put when the page comes.
 */
export function AreaLoadingHead() {
  const params = useSearchParams();
  // An address with no point has no area, so it has no views either.
  if (!params?.get("latitude") || !params.get("longitude")) return null;
  const current = viewNamed(params.get("view")) ?? "overview";
  const tabs = AREA_VIEWS.flatMap((view): NavTab[] => {
    if (view === current || (view !== "tomer" && view !== "history")) return [{ view, has: true }];
    return view === "tomer" && params.get("area") ? [{ view, has: "held" }] : [];
  });
  return (
    <ViewChange current={current}>
      <div className="forecast-wrap forecast-intro">
        <header className="forecast-head">
          <h1>{checkName(params.get("name") ?? "") ?? "Forecast"}</h1>
        </header>
      </div>
      <AreaNavView
        tabs={tabs}
        danger={<span className="area-nav-danger" />}
        query={params.toString()}
      />
    </ViewChange>
  );
}
