import type { ReactNode } from "react";
import { formatTime, SAMPLE, type ForecastSample } from "../forecast/sample";
import { Nav } from "./nav";
import { ThemeSwitch } from "./theme-switch";

export interface ShellArea {
  name: string;
  /** ISO time the forecast stands for, and the same time in words. */
  asOf: string;
  asOfText: string;
}

/** The selected area. Until areas can be chosen, it is the sample's point (design review only). */
export function shellArea(sample: ForecastSample = SAMPLE): ShellArea {
  return { name: sample.point.name, asOf: sample.asOf, asOfText: formatTime(sample.asOf) };
}

/**
 * The frame around every page: a top bar with the area header, navigation and theme switch.
 * On phones the navigation moves to a bar at the bottom of the screen (design.md, Navigation).
 */
export function AppShell({
  area,
  nav = <Nav />,
  themeSwitch = <ThemeSwitch />,
  children,
}: {
  area: ShellArea;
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
          <p className="shell-area">
            <span className="shell-area-name">{area.name}</span>{" "}
            <span className="shell-area-time">
              Forecast as of <time dateTime={area.asOf}>{area.asOfText}</time>
            </span>
          </p>
          {nav}
          {themeSwitch}
        </div>
      </header>
      <div id="content" className="shell-content">
        {children}
      </div>
    </>
  );
}
