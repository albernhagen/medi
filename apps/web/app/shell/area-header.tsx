"use client";

import { usePathname } from "next/navigation";

export interface ShellArea {
  name: string;
  /** ISO time the forecast stands for, and the same time in words. */
  asOf: string;
  asOfText: string;
}

/** The area's name and the time its forecast stands for. */
export function AreaHeaderView({ area }: { area: ShellArea }) {
  return (
    <p className="shell-area">
      <span className="shell-area-name">{area.name}</span>{" "}
      <span className="shell-area-time">
        <span className="shell-area-lead">Forecast as of </span>
        <time dateTime={area.asOf}>{area.asOfText}</time>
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
