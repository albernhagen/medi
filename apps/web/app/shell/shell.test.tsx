import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { AppShell } from "./app-shell";
import { NavView } from "./nav";
import { currentNavItem, NAV_ITEMS } from "./nav-items";
import { ThemeSwitchView } from "./theme-switch";

const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");

/** The rules inside the first `@media (max-width: <px>px)` block that styles the shell. */
function shellMedia(px: number): string {
  const marker =
    px === 1000
      ? "\n  .shell-bar-inner {\n    grid-template-columns"
      : "\n  /* Room for the bottom";
  const start = css.indexOf(`@media (max-width: ${px}px) {${marker}`);
  return css.slice(start, css.indexOf("\n}\n", start));
}

describe("AppShell", () => {
  it("GivenTheThemeSwitch_WhenTheShellRenders_ThenItSitsInTheFooterNotTheTopBar", () => {
    const html = renderToStaticMarkup(
      <AppShell nav={null} themeSwitch={<ThemeSwitchView theme="light" onChoose={() => {}} />}>
        <main>Page</main>
      </AppShell>,
    );
    const bar = html.slice(0, html.indexOf("</header>"));
    expect(bar).not.toContain("theme-switch");
    expect(html).toContain(
      '<main>Page</main></div><footer class="shell-foot"><div class="shell-foot-inner"><div class="theme-switch"',
    );
  });

  it("GivenASignedInPage_WhenTheShellRenders_ThenTheFooterLinksToConnectClaude (MEDI-831)", () => {
    const html = renderToStaticMarkup(
      <AppShell nav={null}>
        <main>Page</main>
      </AppShell>,
    );
    expect(html.slice(html.indexOf("<footer"))).toContain(
      'href="/connect-claude">Connect Claude</a>',
    );
    expect(html.slice(0, html.indexOf("<footer"))).not.toContain("/connect-claude");
  });

  it("GivenTheFootersSwitches_WhenStyled_ThenEachButtonIs44PxTallAndTheFooterWraps (MEDI-901)", () => {
    expect(css).toMatch(/\.shell-foot \.theme-switch button \{\s*min-height: 44px;/);
    expect(css).toMatch(/\.shell-foot \.foot-error \{\s*flex-basis: 100%;/);
    const install = readFileSync(join(__dirname, "install.css"), "utf8");
    expect(install).toMatch(/\.shell-foot-inner \{\s*flex-wrap: wrap;/);
  });

  it("GivenNoThemeSwitch_WhenTheShellRenders_ThenThereIsNoFooter", () => {
    const html = renderToStaticMarkup(
      <AppShell nav={null} themeSwitch={null}>
        <main>Page</main>
      </AppShell>,
    );
    expect(html).not.toContain("shell-foot");
  });

  it("GivenAnyWidth_WhenStyled_ThenTheMediNameStaysAndTheBarScrollsAway", () => {
    expect(css).not.toContain(".shell-brand {\n    display: none");
    // The header is not pinned: it scrolls away with the page, so its height can't make it jump.
    const start = css.indexOf("\n.shell-bar {");
    expect(css.slice(start, css.indexOf("}", start))).not.toContain("sticky");
  });

  it("GivenATabletOrPhone_WhenStyled_ThenTheSearchBoxTakesTheBarsFullWidthUnderTheName", () => {
    // Tablets reuse the 1000 px block that styles the bar; phones the 700 px one.
    for (const media of [shellMedia(1000), shellMedia(700)]) {
      expect(media).toMatch(/"brand \. locate[^"]*"\s*"search search search( search)?"/);
    }
    expect(css).toMatch(
      /\.place-search \{\s*grid-area: search;\s*position: relative;\s*min-width: 0;/,
    );
    expect(css).toMatch(
      /\.place-search-name,\s*\.place-search-detail \{\s*display: block;\s*overflow-wrap: anywhere;/,
    );
    expect(css).toMatch(/\.use-location button \{[^}]*white-space: nowrap;/);
  });

  it("GivenThePagePath_WhenNavigationRenders_ThenItShowsOnlyLiveItemsAndMarksTheCurrentOne", () => {
    expect(NAV_ITEMS.map((i) => i.label)).toEqual(["Forecast", "Areas", "Alerts"]);
    const html = renderToStaticMarkup(<NavView current={currentNavItem("/forecast")} />);
    expect(html).toContain('<nav class="shell-nav" aria-label="Main">');
    expect(html).toContain('<a href="/forecast" aria-current="page">');
    expect([...html.matchAll(/aria-current/g)]).toHaveLength(1);
    expect(html).not.toContain("Discussion");
  });

  it("GivenAPath_WhenMatched_ThenOnlyTheNavigationsOwnPagesHaveACurrentItem", () => {
    expect(currentNavItem("/forecast/")).toBe("forecast");
    expect(currentNavItem("/areas")).toBe("areas");
    expect(currentNavItem("/areas-table")).toBe("areas");
    expect(currentNavItem("/areas/")).toBe("areas");
    expect(currentNavItem("/notifications")).toBe("alerts");
    for (const path of ["/", null, "/other"]) expect(currentNavItem(path)).toBeNull();
  });

  it("GivenTheAreasItem_WhenNavigationRenders_ThenItOpensTheDashboard", () => {
    expect(NAV_ITEMS.find((i) => i.key === "areas")?.href).toBe("/areas");
    const html = renderToStaticMarkup(<NavView current={currentNavItem("/areas")} />);
    expect(html).toContain('<a href="/areas" aria-current="page">');
  });

  it("GivenTheAlertsItem_WhenNavigationRenders_ThenItOpensNotificationsWithAnIconAndItsLabel", () => {
    const html = renderToStaticMarkup(<NavView current={currentNavItem("/notifications")} />);
    expect(html).toMatch(
      /<a href="\/notifications" aria-current="page"><svg class="nav-icon".*?<\/svg><span>Alerts<\/span>/,
    );
  });

  it("GivenAPhoneWidth_WhenStyled_ThenNavigationIsABottomBarThatCannotScrollSideways", () => {
    const phone = shellMedia(700);
    expect(phone).toMatch(/\.shell-nav \{[^}]*position: fixed;[^}]*bottom: 0;[^}]*left: 0;/);
    // The header grid puts the links at its end (justify-self: end). A fixed bar keeps that rule, and
    // with it shrinks to its links' width in the right corner, so the phone rule must undo it.
    expect(css).toMatch(/\.shell-nav \{[^}]*justify-self: end;/);
    expect(phone).toMatch(/\.shell-nav \{[^}]*justify-self: stretch;[^}]*position: fixed;/);
    expect(phone).toMatch(/\.shell-nav li \{[^}]*flex: 1 1 0;[^}]*min-width: 0;/);
    // Three items, four for the owner (MEDI-639, MEDI-585), share 360 px in equal parts, each well
    // over 44 px high.
    expect(phone).toMatch(/\.shell-nav a \{[^}]*min-height: 64px;/);
    expect(phone).toMatch(/body \{[^}]*padding-bottom:/);
    expect(phone).toMatch(/\.nav-icon \{\s*display: block;/);
  });

  it("GivenAPhoneWithANotchOrHomeBar_WhenStyled_ThenTheTopBarAndNavigationStayClearOfThem", () => {
    // The insets are 0 without viewport-fit=cover, which the root layout sets.
    const layout = readFileSync(join(__dirname, "..", "layout.tsx"), "utf8");
    expect(layout).toMatch(/export const viewport: Viewport = \{\s*viewportFit: "cover"/);
    // The top bar is the first thing in the body, so the body's inset moves it.
    const inset = (side: string) => `env\\(safe-area-inset-${side}\\)`;
    expect(css).toMatch(
      new RegExp(`\nbody \\{[^}]*padding: ${inset("top")} ${inset("right")} 0 ${inset("left")};`),
    );
    const phone = shellMedia(700);
    expect(phone).toMatch(
      new RegExp(
        `\\.shell-nav \\{[^}]*padding: 0 ${inset("right")} ${inset("bottom")} ${inset("left")};`,
      ),
    );
    // The page keeps the bar's height and the home bar's, so its end is never covered.
    expect(phone).toMatch(
      new RegExp(`body \\{[^}]*padding-bottom: calc\\(65px \\+ ${inset("bottom")}`),
    );
    // The add-place sheet sits at the foot of the screen, over the navigation.
    expect(css).toMatch(new RegExp(`\\.place-sheet-actions \\{[^}]*${inset("bottom")}`));
  });
});

describe("ThemeSwitchView", () => {
  it("GivenNoThemeYet_WhenRendered_ThenNeitherButtonIsPressed", () => {
    const html = renderToStaticMarkup(<ThemeSwitchView theme={null} onChoose={() => {}} />);
    expect(html).toContain('role="group" aria-label="Theme"');
    expect([...html.matchAll(/aria-pressed="false"/g)]).toHaveLength(2);
  });

  it("GivenTheDarkTheme_WhenRendered_ThenDarkIsPressed", () => {
    const html = renderToStaticMarkup(<ThemeSwitchView theme="dark" onChoose={vi.fn()} />);
    expect(html).toContain('<button type="button" aria-pressed="false">Light</button>');
    expect(html).toContain('<button type="button" aria-pressed="true">Dark</button>');
  });

  it("GivenTheSwitch_WhenAButtonIsPressed_ThenItChoosesThatTheme", () => {
    const onChoose = vi.fn();
    const group = ThemeSwitchView({ theme: "light", onChoose }) as ReactElement<{
      children: ReactElement<{ onClick: () => void; children: string }>[];
    }>;
    const dark = group.props.children.find((b) => b.props.children === "Dark")!;
    dark.props.onClick();
    expect(onChoose).toHaveBeenCalledWith("dark");
  });
});
