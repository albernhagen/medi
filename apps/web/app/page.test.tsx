import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { LATITUDE_MESSAGE } from "../lib/coordinates";
import { THEME_SCRIPT } from "../lib/theme";
import RootLayout, { metadata } from "./layout";
import Home from "./page";
import { PointForm } from "./point-form";

// next/font only works inside the Next.js compiler; outside it the loader is an empty module.
vi.mock("next/font/local", () => ({
  default: (options: { src: string }) => ({
    variable: options.src.includes("semi-condensed") ? "font-semi" : "font-sofia",
  }),
}));

describe("Home", () => {
  it("GivenFirstVisit_WhenRendered_ThenTheFormLeadsToTheForecastPage", () => {
    const html = renderToStaticMarkup(<Home />);
    expect(html).toContain("<h1>Medi</h1>");
    expect(html).toMatch(/<form [^>]*action="\/forecast" method="get"/);
    expect(html).toContain('<label for="latitude">Latitude</label>');
    expect(html).toContain('<label for="longitude">Longitude</label>');
    expect(html).toContain('name="latitude"');
    expect(html).toContain('name="longitude"');
    expect(html).toContain('<button type="submit">Show forecast</button>');
  });
});

describe("PointForm", () => {
  it("GivenInvalidInput_WhenRendered_ThenShowsTheFieldMessageAndMarksTheField", () => {
    const html = renderToStaticMarkup(
      <PointForm
        input={{ latitude: "abc", longitude: "10" }}
        errors={{ latitude: LATITUDE_MESSAGE }}
      />,
    );
    expect(html).toContain(`<p id="latitude-error" class="error">${LATITUDE_MESSAGE}</p>`);
    expect(html).toContain('aria-invalid="true" aria-describedby="latitude-error"');
    expect(html).not.toContain("longitude-error");
    expect(html).toContain('value="abc"');
  });
});

describe("RootLayout", () => {
  it("GivenAChild_WhenRendered_ThenPutsItInsideTheShellInAnEnglishHtmlBody", () => {
    const html = renderToStaticMarkup(
      <RootLayout>
        <p>child</p>
      </RootLayout>,
    );
    expect(html).toMatch(/^<html lang="en" class="font-sofia font-semi"><head><script>/);
    expect(html).toContain(`<script>${THEME_SCRIPT}</script></head>`);
    expect(html).toMatch(/<body><a class="skip-link"[^]*<header class="shell-bar">/);
    expect(html).toContain('<nav class="shell-nav" aria-label="Main">');
    // The Light and Dark switch is in the footer, after the page, not in the top bar (MEDI-290).
    const bar = html.slice(html.indexOf('<header class="shell-bar">'), html.indexOf("</header>"));
    expect(bar).not.toContain("theme-switch");
    expect(html).toMatch(
      /<div id="content" class="shell-content"><p>child<\/p><\/div><footer class="shell-foot"><div class="shell-foot-inner"><div class="theme-switch" role="group" aria-label="Theme">[^]*<\/footer><\/body><\/html>$/,
    );
    expect(metadata.title).toBe("Medi");
    expect(html).not.toContain("shell-area");
  });

  it("GivenTheAreaSlot_WhenRendered_ThenPutsItInTheTopBar", () => {
    const html = renderToStaticMarkup(
      <RootLayout area={<p className="shell-area">Grand Mesa</p>}>
        <p>child</p>
      </RootLayout>,
    );
    expect(html).toMatch(
      /<a class="shell-brand" href="\/">Medi<\/a><p class="shell-area">Grand Mesa/,
    );
  });
});
