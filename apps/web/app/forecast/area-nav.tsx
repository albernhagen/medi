"use client";

// The area page's sub nav (MEDI-706, docs/features/area-views.md): one link per view, pinned under
// the top of the screen while the view scrolls. The links work without JavaScript, except a tab that
// waits for a slow answer. This adds the rest: the pin's state, the way out for the charts' stake row, the fades at a cut-off edge, and
// the move to the view an old link's #section lives in. The rules are in area-view.ts.
import Link, { useLinkStatus } from "next/link";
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

/** A chosen link reads as chosen while its view loads. */
function LinkText({ children }: { children: ReactNode }) {
  const { pending } = useLinkStatus();
  return <span className={pending ? "area-nav-text pending" : "area-nav-text"}>{children}</span>;
}

/** A tab's place in the row, empty: the name is drawn by CSS and hidden, so nothing reads it out. */
function HeldTab({ view }: { view: AreaView }) {
  return <li className="area-nav-held" aria-hidden="true" data-name={VIEW_LABELS[view]} />;
}

/** "held" keeps a tab's place for the page that is loading. */
type NavTab = AreaTab | { view: AreaView; has: "held" };

function LateTab({ has, children }: { has: Promise<boolean>; children: ReactNode }) {
  return use(has) ? children : null;
}

/**
 * The bar's markup, also used by the loading state. A tab that waits for a slow answer holds its
 * place until it comes, so the names after it don't move when it shows (MEDI-757).
 */
export function AreaNavView({
  tabs,
  current,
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
  current: AreaView;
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
  onChoose?: () => void;
}) {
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
              const tab = (
                <li key={view}>
                  {/* No prefetch: each view asks the API for its own data, so only a press loads it.
                      No scroll: the page keeps its place, or goes to the view's top when pinned. */}
                  <Link
                    href={viewHref(query, view)}
                    prefetch={false}
                    scroll={false}
                    aria-current={view === current ? "page" : undefined}
                    {...(onChoose ? { onClick: onChoose } : {})}
                  >
                    <LinkText>{VIEW_LABELS[view]}</LinkText>
                    {view === "avalanche" ? danger : null}
                  </Link>
                </li>
              );
              if (has === true) return tab;
              return (
                <Suspense key={view} fallback={<HeldTab view={view} />}>
                  <LateTab has={has}>{tab}</LateTab>
                </Suspense>
              );
            })}
          </ul>
        </div>
      </div>
    </nav>
  );
}

/** Whether the last press on the bar came while it was pinned. Outside React, so it outlives a view. */
let chosenWhilePinned = false;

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
  const moves = ["wheel", "touchmove", "keydown"] as const;
  const observer = new MutationObserver(() => {
    if (go()) stop();
  });
  const timer = setTimeout(stop, SECTION_WAIT_MS);
  function stop() {
    clearTimeout(timer);
    observer.disconnect();
    for (const move of moves) window.removeEventListener(move, stop);
  }
  observer.observe(document.body, { childList: true, subtree: true });
  for (const move of moves) window.addEventListener(move, stop, { passive: true });
  return stop;
}

export function AreaNav({
  tabs,
  current,
  query,
  danger,
  name,
}: {
  tabs: readonly AreaTab[];
  current: AreaView;
  /** The query the server read. The browser's own is newer once a day is chosen. */
  query: string;
  danger?: ReactNode;
  name: string;
}) {
  const router = useRouter();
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
  }, [current]);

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
  }, [current]);

  // A view chosen from the pinned bar shows from its top, with the bar still pinned.
  useLayoutEffect(() => {
    if (!chosenWhilePinned || !mark.current || !nav.current) return;
    chosenWhilePinned = false;
    const stick = parseFloat(getComputedStyle(nav.current).top) || 0;
    // One pixel past its place in the page, so it is pinned and not just touching the top.
    window.scrollTo(0, mark.current.getBoundingClientRect().top + window.scrollY - stick + 1);
  }, [current]);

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
        current={current}
        query={live ? live : query}
        danger={danger}
        name={pinned ? name : null}
        className={className}
        navRef={nav}
        rowRef={row}
        listRef={list}
        onRowScroll={readEdges}
        onChoose={() => {
          chosenWhilePinned = pinned;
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
    <>
      <div className="forecast-wrap forecast-intro">
        <header className="forecast-head">
          <h1>{checkName(params.get("name") ?? "") ?? "Forecast"}</h1>
        </header>
      </div>
      <AreaNavView
        tabs={tabs}
        danger={<span className="area-nav-danger" />}
        current={current}
        query={params.toString()}
      />
    </>
  );
}
