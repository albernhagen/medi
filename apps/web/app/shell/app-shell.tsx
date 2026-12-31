import type { ReactNode } from "react";
import type { ApiForecast } from "../forecast/forecast";
import { fetchedTime, headingName } from "../forecast/view";
import type { ShellArea } from "./area-header";
import { LogoWordmark } from "../brand/logo";
import { DASHBOARD_PATH } from "../sign-in/session";
import { Nav } from "./nav";
import { PlaceSearch } from "./place-search";
import { ThemeSwitch } from "./theme-switch";
import { UseMyLocation } from "./use-my-location";

/** The area header for a live forecast: the point's name and when its data was fetched. */
export function shellArea(forecast: ApiForecast, givenName: string | null = null): ShellArea {
  const fetched = fetchedTime(forecast);
  return {
    name: headingName(forecast.point, givenName),
    asOf: fetched?.iso ?? null,
    asOfText: fetched?.text ?? null,
  };
}

/** The header's search box and "Use my location", for signed-in pages (MEDI-310). */
export function ShellSearch() {
  return (
    <>
      <PlaceSearch />
      <UseMyLocation />
    </>
  );
}

/**
 * The frame around every page: a top bar with Medi's logo (it opens Areas; signed out, the sign-in page), the search box and
 * "Use my location" on signed-in pages (MEDI-310), the navigation (signed-in pages too), and the area header (filled by
 * the root layout's `area` slot on /forecast, empty elsewhere) on a line of its own; and a footer
 * with the theme switch (MEDI-290) and the install entry (MEDI-648). On phones the search box takes the bar's full width under the
 * name, and the navigation moves to a bar at the bottom of the screen (design.md, Navigation).
 */
export function AppShell({
  areaHeader = null,
  search = null,
  nav = <Nav />,
  themeSwitch = <ThemeSwitch />,
  installEntry = null,
  children,
}: {
  areaHeader?: ReactNode;
  search?: ReactNode;
  nav?: ReactNode;
  themeSwitch?: ReactNode;
  /** Shown in the footer beside the theme switch (MEDI-648). */
  installEntry?: ReactNode;
  children: ReactNode;
}) {
  return (
    <>
      <a className="skip-link" href="#content">
        Skip to content
      </a>
      <header className="shell-bar">
        <div className="shell-bar-inner">
          <a className="shell-brand" href={search ? DASHBOARD_PATH : "/"}>
            <LogoWordmark />
          </a>
          {search}
          {nav}
          {areaHeader}
        </div>
      </header>
      <div id="content" className="shell-content">
        {children}
      </div>
      {themeSwitch ? (
        <footer className="shell-foot">
          <div className="shell-foot-inner">
            {themeSwitch}
            {installEntry}
          </div>
        </footer>
      ) : null}
    </>
  );
}
