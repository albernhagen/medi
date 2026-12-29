import type { ReactNode } from "react";
import type { ApiForecast } from "../forecast/forecast";
import { fetchedTime, headingName } from "../forecast/view";
import type { ShellArea } from "./area-header";
import { Nav } from "./nav";
import { ThemeSwitch } from "./theme-switch";

/** The area header for a live forecast: the point's name and when its data was fetched. */
export function shellArea(forecast: ApiForecast, savedName: string | null = null): ShellArea {
  const fetched = fetchedTime(forecast);
  return {
    name: headingName(forecast.point, savedName),
    asOf: fetched?.iso ?? null,
    asOfText: fetched?.text ?? null,
  };
}

/**
 * The frame around every page: a top bar with the area header (filled by the root layout's `area`
 * slot on /forecast, empty elsewhere) and navigation, and a footer with the theme switch
 * (MEDI-290). On phones the navigation moves to a bar at the bottom of the screen (design.md,
 * Navigation).
 */
export function AppShell({
  areaHeader = null,
  nav = <Nav />,
  themeSwitch = <ThemeSwitch />,
  children,
}: {
  areaHeader?: ReactNode;
  nav?: ReactNode;
  themeSwitch?: ReactNode;
  children: ReactNode;
}) {
  return (
    <>
      <a className="skip-link" href="#content">
        Skip to content
      </a>
      <header className="shell-bar">
        <div className="shell-bar-inner">
          <a className="shell-brand" href="/">
            Medi
          </a>
          {areaHeader}
          {nav}
        </div>
      </header>
      <div id="content" className="shell-content">
        {children}
      </div>
      {themeSwitch ? (
        <footer className="shell-foot">
          <div className="shell-foot-inner">{themeSwitch}</div>
        </footer>
      ) : null}
    </>
  );
}
