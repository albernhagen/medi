"use client";

// Links the 14-day strip to the snow field's stake (MEDI-298). They are in different views of the
// page (MEDI-706), so the day also goes in the address, where the next view reads it. In a view with
// the field, the field owns the stake's hour and tells this provider which date it is on, and a day
// card asks it to move. In a view without one, a pressed card is the day. Without a provider (a test
// of the field alone) both sides do nothing.
import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { DAY_PARAM, forecastHref } from "./area-view";

type Move = (date: string) => void;

interface StakeLink {
  /** The date the stake is on, such as "2026-02-20". */
  stakeDate: string | null;
  /** The field tells the strip where the stake is. */
  report: (date: string | null) => void;
  /** The field registers how to move the stake; it returns the call that removes it. */
  register: (move: Move) => () => void;
  /** A day card asks for its day: the field moves the stake there, or with no field it is the day. */
  moveTo: Move;
}

/**
 * The link's state, kept outside React so its rules can be tested without a browser: where the
 * stake is, who is listening, and the one field that can move it.
 */
export interface StakeLinkStore {
  getDate: () => string | null;
  subscribe: (listener: () => void) => () => void;
  report: (date: string | null) => void;
  register: (move: Move) => () => void;
  moveTo: Move;
}

export function createStakeLinkStore(initialDate: string | null): StakeLinkStore {
  let date = initialDate;
  let mover: Move | null = null;
  const listeners = new Set<() => void>();
  const report = (next: string | null) => {
    if (next === date) return;
    date = next;
    for (const listener of listeners) listener();
  };
  return {
    getDate: () => date,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    report,
    register(move) {
      mover = move;
      // A field that unmounts after another one registered must not remove the newer one.
      return () => {
        if (mover === move) mover = null;
      };
    },
    moveTo(target) {
      if (mover) mover(target);
      else report(target);
    },
  };
}

/** Long enough that dragging the stake writes the address once, when it stops on a day. */
const DAY_SETTLES_MS = 200;

/** Puts the chosen day in the address, with no request and no new entry in the history. */
function rememberDay(date: string): void {
  const { pathname, search, hash } = window.location;
  // The page may have changed while the day settled.
  if (pathname.replace(/\/+$/, "") !== "/forecast") return;
  try {
    window.history.replaceState(null, "", forecastHref(search, { [DAY_PARAM]: date }) + hash);
  } catch {
    // Safari refuses too many changes in a short time: the day just doesn't carry over.
  }
}

const Context = createContext<StakeLink | null>(null);

export function StakeLinkProvider({
  initialDate,
  children,
}: {
  /** The stake's date on the first render, so the server already marks that day's card. */
  initialDate: string | null;
  children: ReactNode;
}) {
  const [store] = useState(() => createStakeLinkStore(initialDate));
  const stakeDate = useSyncExternalStore(store.subscribe, store.getDate, () => initialDate);
  const written = useRef(initialDate);
  useEffect(() => {
    if (stakeDate === null || stakeDate === written.current) return;
    const timer = setTimeout(() => {
      written.current = stakeDate;
      rememberDay(stakeDate);
    }, DAY_SETTLES_MS);
    return () => clearTimeout(timer);
  }, [stakeDate]);
  const value = useMemo(
    () => ({ stakeDate, report: store.report, register: store.register, moveTo: store.moveTo }),
    [stakeDate, store],
  );
  return <Context.Provider value={value}>{children}</Context.Provider>;
}

export function useStakeLink(): StakeLink | null {
  return useContext(Context);
}
