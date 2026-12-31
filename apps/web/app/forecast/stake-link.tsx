"use client";

// Keeps the snow stake's day in the address (MEDI-298, MEDI-706), so the 14 days on Overview mark it
// and the next view reads it. The snow field reports which date its stake is on. Without a provider (a
// test of the field alone) nothing is kept.
import { createContext, useCallback, useContext, useEffect, useRef, type ReactNode } from "react";
import { DAY_PARAM, forecastHref } from "./area-view";

type Report = (date: string | null) => void;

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

const Context = createContext<Report | null>(null);

export function StakeLinkProvider({
  initialDate,
  children,
}: {
  /** The stake's date on the first render: it isn't the reader's choice, so it isn't written. */
  initialDate: string | null;
  children: ReactNode;
}) {
  const written = useRef(initialDate);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const report = useCallback<Report>((date) => {
    clearTimeout(timer.current);
    if (date === null || date === written.current) return;
    timer.current = setTimeout(() => {
      written.current = date;
      rememberDay(date);
    }, DAY_SETTLES_MS);
  }, []);
  useEffect(() => () => clearTimeout(timer.current), []);
  return <Context.Provider value={report}>{children}</Context.Provider>;
}

/** Tells the address which date the stake is on, or null without a provider. */
export function useStakeReport(): Report | null {
  return useContext(Context);
}
