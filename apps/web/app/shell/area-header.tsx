"use client";

import { usePathname } from "next/navigation";

export interface ShellArea {
  name: string;
  /** ISO time the forecast data was fetched, and the same time in words; null when unknown. */
  asOf: string | null;
  asOfText: string | null;
}

/** The area's name and the time its forecast data was fetched. */
export function AreaHeaderView({ area }: { area: ShellArea }) {
  return (
    <p className="shell-area">
      <span className="shell-area-name">{area.name}</span>
      {area.asOf && area.asOfText ? (
        <>
          {" "}
          <span className="shell-area-time">
            <span className="shell-area-lead">Forecast as of </span>
            <time dateTime={area.asOf}>{area.asOfText}</time>
          </span>
        </>
      ) : null}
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
