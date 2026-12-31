"use client";

// The elevation switch's links (MEDI-350). They keep the rest of the address, so the view and the
// chosen day stay (MEDI-706). The browser's address is read because a day chosen on the page changes
// it without asking the server.
import { useSearchParams } from "next/navigation";
import { ELEVATION_PARAM, type ElevationSegment } from "../areas/elevations";
import { forecastHref } from "./area-view";

/** A segment's link with everything else in the address kept. */
export function segmentHref(query: string, href: string): string {
  const own = Object.fromEntries(new URLSearchParams(href.split("?")[1]));
  return forecastHref(query, { [ELEVATION_PARAM]: null, ...own });
}

export function ElevationLinks({ segments }: { segments: readonly ElevationSegment[] }) {
  const query = useSearchParams()?.toString() ?? "";
  return (
    <nav className="elevation-switch" aria-label="Elevation">
      <ul>
        {segments.map((s) => (
          <li key={s.href}>
            <a href={segmentHref(query, s.href)} aria-current={s.current ? "page" : undefined}>
              <span className="elevation-label">{s.label}</span>
              <span className="elevation-feet">{s.feet}</span>
            </a>
          </li>
        ))}
      </ul>
    </nav>
  );
}
