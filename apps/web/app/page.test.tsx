import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { LATITUDE_MESSAGE, UNAVAILABLE_MESSAGE, type LookupState } from "../lib/location-lookup";
import { THEME_SCRIPT } from "../lib/theme";
import RootLayout, { metadata } from "./layout";
import { INITIAL_STATE, LocationFormView } from "./location-form";
import { IDLE_MESSAGE, INVALID_MESSAGE, LOADING_MESSAGE } from "./lookup-result";
import Home from "./page";

// next/font only works inside the Next.js compiler; outside it the loader is an empty module.
vi.mock("next/font/local", () => ({
  default: (options: { src: string }) => ({
    variable: options.src.includes("semi-condensed") ? "font-semi" : "font-sofia",
  }),
}));

function render(state: LookupState, pending = false) {
  return renderToStaticMarkup(
    <LocationFormView state={state} formAction={() => {}} pending={pending} />,
  );
}

describe("Home", () => {
  it("GivenFirstVisit_WhenRendered_ThenShowsHeadingFormAndEmptyState", () => {
    const html = renderToStaticMarkup(<Home />);
    expect(html).toContain("<h1>Medi</h1>");
    expect(html).toContain('<label for="latitude">Latitude</label>');
    expect(html).toContain('<label for="longitude">Longitude</label>');
    expect(html).toContain(IDLE_MESSAGE);
  });
});

describe("LocationFormView", () => {
  it("GivenALookupInFlight_WhenRendered_ThenShowsLoadingAndDisablesTheButton", () => {
    const html = render(INITIAL_STATE, true);
    expect(html).toContain(LOADING_MESSAGE);
    expect(html).toMatch(/<button type="submit" disabled="">Look up<\/button>/);
  });

  it("GivenAFoundPoint_WhenRendered_ThenShowsNameElevationAndTimeZone", () => {
    const html = render({
      status: "found",
      input: { latitude: "39.11539", longitude: "-107.6584" },
      point: {
        coordinates: { latitude: 39.11539, longitude: -107.6584 },
        elevation: { feet: 10412.5, meters: 3173.73 },
        location: {
          name: "Marble",
          county: "Gunnison County",
          state: "Colorado",
          country: "United States",
          countryCode: "us",
        },
        timeZone: "America/Denver",
      },
    });
    expect(html).toContain("<h2>Marble</h2>");
    expect(html).toContain("Gunnison County, Colorado, United States");
    expect(html).toContain("10,413 ft (3,174 m)");
    expect(html).toContain("<dd>America/Denver</dd>");
    expect(html).toContain('value="39.11539"');
  });

  it("GivenAPointWithNoName_WhenRendered_ThenSaysUnnamedPlace", () => {
    const html = render({
      status: "found",
      input: { latitude: "0", longitude: "0" },
      point: {
        coordinates: { latitude: 0, longitude: 0 },
        elevation: { feet: 0, meters: 0 },
        location: { name: "", county: "", state: "", country: "", countryCode: "" },
        timeZone: "",
      },
    });
    expect(html).toContain("<h2>Unnamed place</h2>");
    expect(html).toContain("<dd>Unknown</dd>");
  });

  it("GivenInvalidInput_WhenRendered_ThenShowsTheFieldMessageAndMarksTheField", () => {
    const html = render({
      status: "invalid",
      input: { latitude: "abc", longitude: "10" },
      errors: { latitude: LATITUDE_MESSAGE },
    });
    expect(html).toContain(`<p id="latitude-error" class="error">${LATITUDE_MESSAGE}</p>`);
    expect(html).toContain('aria-invalid="true" aria-describedby="latitude-error"');
    expect(html).not.toContain("longitude-error");
    expect(html).toContain(INVALID_MESSAGE);
    expect(html).toContain('value="abc"');
  });

  it("GivenAnApiError_WhenRendered_ThenShowsTheMessageAsAnAlert", () => {
    const html = render({
      status: "error",
      input: { latitude: "1", longitude: "2" },
      message: UNAVAILABLE_MESSAGE,
    });
    expect(html).toContain(
      renderToStaticMarkup(
        <p className="error" role="alert">
          {UNAVAILABLE_MESSAGE}
        </p>,
      ),
    );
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
    expect(html).toContain('<div class="theme-switch" role="group" aria-label="Theme">');
    expect(html).toMatch(
      /<div id="content" class="shell-content"><p>child<\/p><\/div><\/body><\/html>$/,
    );
    expect(metadata.title).toBe("Medi");
  });
});
