"use client";

import { usePathname } from "next/navigation";

export interface ShellArea {
  /** ISO time the forecast data was fetched, and the same time in words; null when unknown. */
  asOf: string | null;
  asOfText: string | null;
}

/** When the area's forecast data was fetched. The name is the page's own heading (MEDI-706). */
export function AreaHeaderView({ area }: { area: ShellArea }) {
  if (!area.asOf || !area.asOfText) return null;
  return (
    <p className="shell-area">
      <span className="shell-area-time">
        Forecast as of <time dateTime={area.asOf}>{area.asOfText}</time>
      </span>
    </p>
  );
}

/** Whether a page is about the selected area. The lookup page is not: it shows its own place. */
export function showsArea(pathname: string | null): boolean {
  return (pathname ?? "").replace(/\/+$/, "") === "/forecast";
}

export function AreaHeader({ area }: { area: ShellArea }) {
  return showsArea(usePathname()) ? <AreaHeaderView area={area} /> : null;
}
