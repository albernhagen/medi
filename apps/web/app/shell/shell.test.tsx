import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { sampleForecast } from "../forecast/sample";
import { AppShell, shellArea } from "./app-shell";
import { AreaHeaderView, showsArea } from "./area-header";
import { NavView } from "./nav";
import { currentNavItem, NAV_ITEMS, navItems } from "./nav-items";
import { ThemeSwitchView } from "./theme-switch";

const plainText = (node: ReactElement) =>
  renderToStaticMarkup(node)
    .split(/<[^>]*>/)
    .join("");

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
  const area = shellArea(sampleForecast());

  it("GivenALiveForecast_WhenRendered_ThenTheAreaHeaderShowsThePointAndFetchTime", () => {
    expect(area).toEqual({
      name: "Grand Mesa",
      asOf: "2026-02-20T00:00:00Z",
      asOfText: "Thu, Feb 19, 5:00 PM MST",
    });
    const html = renderToStaticMarkup(
      <AppShell
        areaHeader={<AreaHeaderView area={area} />}
        nav={<NavView current={null} />}
        themeSwitch={null}
      >
        <main>Page</main>
      </AppShell>,
    );
    const text = html.split(/<[^>]*>/).join("");
    expect(text).toContain("Grand Mesa Forecast as of Thu, Feb 19, 5:00 PM MST");
    expect(html).toContain('<time dateTime="2026-02-20T00:00:00Z">');
    expect(html).toContain('<div id="content" class="shell-content"><main>Page</main></div>');
  });

  it("GivenAPointOutsideMountainTimeOrNoFetchTime_WhenBuilt_ThenUsesItsZoneOrShowsOnlyTheName", () => {
    const f = sampleForecast();
    const toronto = { ...f, point: { ...f.point, name: "", timeZone: "America/Toronto" } };
    expect(shellArea(toronto)).toEqual({
      name: "39.11539, -107.6584",
      asOf: "2026-02-20T00:00:00Z",
      asOfText: "Thu, Feb 19, 7:00 PM EST",
    });
    const unknown = shellArea({ ...f, fetchedAt: null });
    expect(plainText(<AreaHeaderView area={unknown} />)).toBe("Grand Mesa");
  });

  it("GivenNoAreaSlot_WhenTheShellRenders_ThenThereIsNoAreaHeader", () => {
    const html = renderToStaticMarkup(
      <AppShell nav={null} themeSwitch={null}>
        <main>Page</main>
      </AppShell>,
    );
    expect(html).not.toContain("shell-area");
  });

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

  it("GivenNoThemeSwitch_WhenTheShellRenders_ThenThereIsNoFooter", () => {
    const html = renderToStaticMarkup(
      <AppShell nav={null} themeSwitch={null}>
        <main>Page</main>
      </AppShell>,
    );
    expect(html).not.toContain("shell-foot");
  });

  it("GivenAPath_WhenMatched_ThenOnlyTheForecastPageShowsTheArea", () => {
    expect(showsArea("/forecast")).toBe(true);
    expect(showsArea("/forecast/")).toBe(true);
    for (const path of ["/", null, "/other"]) expect(showsArea(path)).toBe(false);
  });

  it("GivenAnyWidth_WhenStyled_ThenTheMediNameStaysAndTheAreaHeaderHasALineOfItsOwn", () => {
    expect(css).not.toContain(".shell-brand {\n    display: none");
    expect(css).not.toContain(":has(.shell-area) .shell-brand");
    expect(css).toMatch(/\.shell-area \{\s*grid-area: area;/);
    for (const media of [css, shellMedia(1000), shellMedia(700)]) {
      expect(media).toMatch(/"area area/);
    }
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
    expect(NAV_ITEMS.map((i) => i.label)).toEqual(["Forecast", "Areas"]);
    const html = renderToStaticMarkup(<NavView current={currentNavItem("/forecast")} />);
    expect(html).toContain('<nav class="shell-nav" aria-label="Main">');
    expect(html).toContain('<a href="/forecast" aria-current="page">');
    expect([...html.matchAll(/aria-current/g)]).toHaveLength(1);
    expect(html).not.toContain("Discussion");
  });

  it("GivenThePageHasTheDiscussion_WhenNavigationRenders_ThenADiscussionItemOpensIt", () => {
    expect(navItems(true).map((i) => i.label)).toEqual(["Forecast", "Discussion", "Areas"]);
    expect(navItems(false)).toBe(NAV_ITEMS);
    const html = renderToStaticMarkup(
      <NavView current={currentNavItem("/forecast")} hasDiscussion />,
    );
    expect(html).toContain('<a href="#discussion">');
    expect(plainText(<NavView current="forecast" hasDiscussion />)).toBe("ForecastDiscussionAreas");
  });

  it("GivenThePageHasTheAvalancheSection_WhenNavigationRenders_ThenAnAvalancheItemOpensIt", () => {
    expect(navItems(false, true).map((i) => i.label)).toEqual(["Forecast", "Avalanche", "Areas"]);
    expect(navItems(true, true).map((i) => i.label)).toEqual([
      "Forecast",
      "Avalanche",
      "Discussion",
      "Areas",
    ]);
    const html = renderToStaticMarkup(<NavView current="forecast" hasAvalanche />);
    expect(html).toContain('<a href="#avalanche">');
    expect(html).not.toContain("Discussion");
  });

  it("GivenAPath_WhenMatched_ThenOnlyTheForecastAndAreasPagesHaveACurrentItem", () => {
    expect(currentNavItem("/forecast/")).toBe("forecast");
    expect(currentNavItem("/areas")).toBe("areas");
    expect(currentNavItem("/areas/")).toBe("areas");
    for (const path of ["/", null, "/other"]) expect(currentNavItem(path)).toBeNull();
  });

  it("GivenTheAreasItem_WhenNavigationRenders_ThenItOpensTheDashboard", () => {
    expect(NAV_ITEMS.find((i) => i.key === "areas")?.href).toBe("/areas");
    const html = renderToStaticMarkup(<NavView current={currentNavItem("/areas")} />);
    expect(html).toContain('<a href="/areas" aria-current="page">');
  });

  it("GivenThePageSectionAnchors_WhenTheForecastRenders_ThenEachTargetExists", () => {
    const page = ["forecast-screen.tsx", "discussion.tsx", "avalanche.tsx"]
      .map((file) => readFileSync(join(__dirname, "..", "forecast", file), "utf8"))
      .join("\n");
    for (const item of navItems(true, true)) {
      const hash = item.href.split("#")[1];
      if (hash) expect(page).toContain(`id="${hash}"`);
    }
  });

  it("GivenAPhoneWidth_WhenStyled_ThenNavigationIsABottomBarThatCannotScrollSideways", () => {
    const phone = shellMedia(700);
    expect(phone).toMatch(/\.shell-nav \{[^}]*position: fixed;[^}]*bottom: 0;[^}]*left: 0;/);
    // The header grid puts the links at its end (justify-self: end). A fixed bar keeps that rule, and
    // with it shrinks to its links' width in the right corner, so the phone rule must undo it.
    expect(css).toMatch(/\.shell-nav \{[^}]*justify-self: end;/);
    expect(phone).toMatch(/\.shell-nav \{[^}]*justify-self: stretch;[^}]*position: fixed;/);
    expect(phone).toMatch(/\.shell-nav li \{[^}]*flex: 1 1 0;[^}]*min-width: 0;/);
    expect(phone).toMatch(/body \{[^}]*padding-bottom:/);
    expect(phone).toMatch(/\.nav-icon \{\s*display: block;/);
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
