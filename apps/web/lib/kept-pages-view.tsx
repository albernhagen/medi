"use client";
// What a kept page shows of its own (MEDI-651): the banner with its age, and no avalanche rating past
// its forecast's valid time. The rules are in kept-pages.ts and what reads the browser in kept-pages-browser.ts.
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { daysSince, isOver, keptText } from "./kept-pages";
import {
  endKept,
  forgetKeptPages,
  keptAt,
  keptForSlow,
  startKeeping,
  useKeptNow,
} from "./kept-pages-browser";

/** On every signed-in page: starts keeping pages in the installed app, and a kept page's banner. */
export function KeptPages() {
  const path = usePathname();
  const opened = useRef(path);
  const now = useKeptNow();
  useEffect(() => void startKeeping(), []);
  useEffect(() => {
    // The router got another page from the network. A move it can't make loads a whole page.
    if (path !== opened.current) endKept();
  }, [path]);
  const at = now === null ? null : keptAt();
  return (
    // Always there, so a screen reader announces the words when they come.
    <p className="kept-banner" role="status">
      {now === null || at === null
        ? null
        : keptText({
            at,
            now,
            slow: keptForSlow(),
            what: path === "/areas" ? "forecasts" : "forecast",
          })}
    </p>
  );
}

/** On the sign-in page of a visitor with no session: no page is kept for one that ended. */
export function NoKeptPages() {
  useEffect(() => void forgetKeptPages(), []);
  return null;
}

/**
 * Part of a page that goes by an avalanche forecast. On a kept page past the forecast's valid time it
 * shows `over` instead. `until` is that time, or null when there is no current forecast. A page from
 * the network always shows `children`: the server has checked them.
 */
export function WhileValid({
  until,
  over,
  inline = false,
  children,
}: {
  until: Promise<string | null>;
  over: ReactNode;
  /** Inside a line of text. */
  inline?: boolean;
  children: ReactNode;
}) {
  const now = useKeptNow();
  const [end, setEnd] = useState<string | null | undefined>(undefined);
  useEffect(() => {
    let live = true;
    const know = (value: string | null) => {
      if (live) setEnd(value);
    };
    until.then(know, () => know(null));
    return () => {
      live = false;
    };
  }, [until]);
  const checked = now !== null && end !== undefined;
  const Tag = inline ? "span" : "div";
  return (
    <Tag className="while-valid" data-checked={checked || undefined}>
      {checked && end !== null && isOver(end, now) ? over : children}
    </Tag>
  );
}

/**
 * Words that are right only on the day the page was loaded, such as "Today". On a kept page they give
 * way to `over`, or to nothing, once that day has ended in `zone`. Inside a WhileValid, which hides them
 * until the browser has checked.
 */
export function WhileSameDay({
  zone,
  over = null,
  children,
}: {
  zone: string;
  over?: ReactNode;
  children: ReactNode;
}) {
  const now = useKeptNow();
  const at = now === null ? null : keptAt();
  return now !== null && at !== null && daysSince(at, now, zone) !== 0 ? over : children;
}
