import type { ReactNode } from "react";
import { LogoWordmark } from "../brand/logo";
import { CONNECT_CLAUDE_PATH } from "../connect-claude/connect-claude";
import { DASHBOARD_PATH } from "../sign-in/session";
import { Nav } from "./nav";
import { PlaceSearch } from "./place-search";
import { ThemeSwitch } from "./theme-switch";
import { UseMyLocation } from "./use-my-location";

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
 * The frame around every page: a top bar with Medi's logo (it opens Areas; signed out, the public page), the search box and
 * "Use my location" on signed-in pages (MEDI-310) and the navigation (signed-in pages too); and a footer
 * with the theme switch (MEDI-290), the units switch (MEDI-901), the install entry (MEDI-648) and "Connect Claude" (MEDI-831). On phones the search box takes the bar's full width under the
 * name, and the navigation moves to a bar at the bottom of the screen (design.md, Navigation).
 */
export function AppShell({
  search = null,
  nav = <Nav />,
  themeSwitch = <ThemeSwitch />,
  unitsSwitch = null,
  installEntry = null,
  children,
}: {
  search?: ReactNode;
  nav?: ReactNode;
  themeSwitch?: ReactNode;
  /** Shown in the footer beside the theme switch, on signed-in pages (MEDI-901). */
  unitsSwitch?: ReactNode;
  /** Shown in the footer after the switches (MEDI-648). */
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
        </div>
      </header>
      <div id="content" className="shell-content">
        {children}
      </div>
      {themeSwitch ? (
        <footer className="shell-foot">
          <div className="shell-foot-inner">
            {themeSwitch}
            {unitsSwitch}
            {installEntry}
            <a className="foot-link" href={CONNECT_CLAUDE_PATH}>
              Connect Claude
            </a>
          </div>
        </footer>
      ) : null}
    </>
  );
}
