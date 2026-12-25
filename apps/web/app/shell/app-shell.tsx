import type { ReactNode } from "react";
import { formatTime, SAMPLE, type ForecastSample } from "../forecast/sample";
import { AreaHeader, type ShellArea } from "./area-header";
import { Nav } from "./nav";
import { ThemeSwitch } from "./theme-switch";

/** The selected area. Until areas can be chosen, it is the sample's point (design review only). */
export function shellArea(sample: ForecastSample = SAMPLE): ShellArea {
  return { name: sample.point.name, asOf: sample.asOf, asOfText: formatTime(sample.asOf) };
}

/**
 * The frame around every page: a top bar with the area header (on pages about the area), navigation
 * and theme switch.
 * On phones the navigation moves to a bar at the bottom of the screen (design.md, Navigation).
 */
export function AppShell({
  area,
  areaHeader = <AreaHeader area={area} />,
  nav = <Nav />,
  themeSwitch = <ThemeSwitch />,
  children,
}: {
  area: ShellArea;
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
          {themeSwitch}
        </div>
      </header>
      <div id="content" className="shell-content">
        {children}
      </div>
    </>
  );
}
