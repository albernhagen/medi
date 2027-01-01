"use client";

// Moves every hourly chart sideways together on a phone (MEDI-916). Each drawing sits in a track, and
// one finger's swipe, or the glide after it, sets every track's transform in the same frame. React
// draws the charts once more when the scroll stops, not on the way. The rules are in chart-scroll.ts.
//
// No native scroller: each chart would need its own, they would drift apart while one glides, and one
// around them all would stop the stake row sticking.
import {
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type PointerEvent,
  type ReactNode,
} from "react";
import { flushSync } from "react-dom";
import {
  clampFirst,
  cutWords,
  glideLeft,
  restAfter,
  SPEED_MS,
  trackShift,
  type HourWindow,
} from "./chart-scroll";
import { isSideways } from "./stake";

/** The first whole hour on screen while the charts move, for the few parts that follow it; else null. */
interface Live {
  get: () => number | null;
  set: (first: number | null) => void;
  subscribe: (listener: () => void) => () => void;
}

function createLive(): Live {
  let first: number | null = null;
  const listeners = new Set<() => void>();
  return {
    get: () => first,
    set: (next) => {
      if (next === first) return;
      first = next;
      for (const listener of listeners) listener();
    },
    subscribe: (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}

/** What the charts need to draw only a part of their hours on screen. */
export interface ScrollView extends HourWindow {
  /** The width on screen, in px. */
  width: number;
  live: Live;
}

const NOTHING = () => () => {};

/** The first hour on screen, whole, kept up while the charts move. */
export function useLiveFirst(view: ScrollView | null): number {
  const moving = useSyncExternalStore(
    view?.live.subscribe ?? NOTHING,
    () => view?.live.get() ?? null,
    () => null,
  );
  return moving ?? view?.first ?? 0;
}

interface Press {
  id: number;
  x: number;
  y: number;
  /** The first hour on screen where the press began. */
  from: number;
  swiping: boolean;
  trail: { x: number; ms: number }[];
}

/**
 * The swipe itself. `window` is null when there is nothing to scroll. `onRest` gets the first hour on
 * screen once the charts stand still.
 */
export function useChartScroll(
  window: HourWindow | null,
  width: number,
  onRest: (first: number) => void,
) {
  const root = useRef<HTMLDivElement>(null);
  const [live] = useState(createLive);
  const now = useRef({ window, pxPerHour: 1, onRest });
  const motion = useRef({
    /** The first hour on screen while it moves or is held, in parts of an hour; null at rest. */
    at: null as number | null,
    frame: 0,
    press: null as Press | null,
    caught: false,
  });
  const { first = 0, hours = 1, total = 1 } = window ?? {};

  const place = (at: number) => {
    const { window } = now.current;
    if (!root.current || !window) return;
    motion.current.at = at;
    for (const track of root.current.querySelectorAll<HTMLElement>(".chart-track")) {
      track.style.transform = trackShift(at, window.total);
    }
    root.current.setAttribute("data-cut", cutWords({ ...window, first: at }));
    live.set(Math.round(at));
  };
  const stop = () => {
    if (motion.current.frame) cancelAnimationFrame(motion.current.frame);
    Object.assign(motion.current, { at: null, frame: 0, press: null });
    root.current?.removeAttribute("data-moving");
    live.set(null);
  };
  const rest = (at: number) => {
    // Drawn before the live hour goes, so nothing shows the old place for a frame.
    flushSync(() => now.current.onRest(at));
    place(at);
    stop();
  };
  const glide = (to: number) => {
    const from = motion.current.at ?? to;
    const began = performance.now();
    const step = (ms: number) => {
      const left = (from - to) * glideLeft(ms - began);
      if (Math.abs(left) * now.current.pxPerHour < 0.5) {
        motion.current.frame = 0;
        rest(to);
        return;
      }
      place(to + left);
      motion.current.frame = requestAnimationFrame(step);
    };
    motion.current.frame = requestAnimationFrame(step);
  };

  useLayoutEffect(() => {
    now.current = { window, pxPerHour: width / hours, onRest };
  });
  // Another range, width or forecast: what moved stops, and the tracks stand where React drew them.
  useLayoutEffect(() => {
    if (total > hours) place(first);
    stop();
    return stop;
  }, [first, hours, total, width]);

  /** The end of a press, `to` being where the charts go from here. */
  const lift = (to: (press: Press, at: number) => number) => {
    const { press, at } = motion.current;
    motion.current.press = null;
    if (press && at !== null) glide(to(press, at));
  };
  const mine = (e: PointerEvent) => motion.current.press?.id === e.pointerId;
  return {
    root,
    live,
    /** The first hour on screen now, in parts of an hour. */
    at: () => motion.current.at ?? first,
    /** Whether the press only stopped a glide, as on any phone: it is no tap. */
    caught: () => motion.current.caught,
    /** Goes straight to `to`. */
    jump: (to: number) => {
      const moving = motion.current.at !== null;
      if (moving) {
        place(to);
        stop();
      }
      if (moving || to !== first) onRest(to);
    },
    handlers: {
      onPointerDown: (e: PointerEvent<HTMLDivElement>) => {
        const { press, at, frame } = motion.current;
        // A second finger. A first one is always a new press, even if the last one's end was lost.
        if (press && !e.isPrimary) return;
        motion.current.caught = false;
        const onChart = (e.target as Element).closest(".chart-window") !== null;
        if (!window || e.pointerType === "mouse" || !onChart) return;
        motion.current.caught = at !== null;
        if (frame) cancelAnimationFrame(frame);
        motion.current.frame = 0;
        motion.current.press = {
          id: e.pointerId,
          x: e.clientX,
          y: e.clientY,
          from: at ?? first,
          swiping: false,
          trail: [],
        };
      },
      onPointerMove: (e: PointerEvent<HTMLDivElement>) => {
        const { press } = motion.current;
        if (!press || !window || !mine(e)) return;
        if (!press.swiping) {
          if (!isSideways(e.clientX - press.x, e.clientY - press.y)) return;
          // From here, so the charts don't jump by the way it took to be sure.
          Object.assign(press, { swiping: true, x: e.clientX });
          e.currentTarget.setAttribute("data-moving", "");
        }
        press.trail = [
          ...press.trail.filter(({ ms }) => e.timeStamp - ms <= SPEED_MS),
          { x: e.clientX, ms: e.timeStamp },
        ];
        const moved = (e.clientX - press.x) / now.current.pxPerHour;
        place(clampFirst(press.from - moved, window));
      },
      onPointerUp: (e: PointerEvent<HTMLDivElement>) => {
        if (!mine(e) || !window) return;
        lift((press, at) => {
          const since = press.trail.find(({ ms }) => e.timeStamp - ms <= SPEED_MS);
          const ms = since ? e.timeStamp - since.ms : 0;
          const speed = since && ms > 0 ? (e.clientX - since.x) / ms : 0;
          return restAfter(speed, now.current.pxPerHour, { ...window, first: at });
        });
      },
      // The browser took the finger over to scroll the page: the charts go back where they were.
      onPointerCancel: (e: PointerEvent<HTMLDivElement>) => {
        if (mine(e)) lift((press) => Math.round(press.from));
      },
    },
  };
}

/**
 * A drawing as wide as all the hours, in a window as wide as the screen. Without a view it all fits,
 * and the drawing stands alone.
 */
export function Scrolled({
  view,
  width,
  children,
}: {
  view: ScrollView | null;
  /** The drawing's whole width, in px. */
  width: number;
  children: ReactNode;
}) {
  if (!view) return children;
  return (
    <div className="chart-window">
      <div className="chart-track" style={{ width, transform: trackShift(view.first, view.total) }}>
        {children}
      </div>
    </div>
  );
}
