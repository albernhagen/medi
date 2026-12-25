import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { EmptyState, ErrorState, LoadingState, NotCoveredState, parsePreviewState } from "./states";
import { Preview } from "../app/forecast/state-preview";

const text = (html: string) => html.split(/<[^>]*>/).join("");

describe("shared states", () => {
  it("GivenLoading_WhenRendered_ThenShowsSkeletonsForCardsAndChartsHiddenFromReaders", () => {
    const html = renderToStaticMarkup(<LoadingState />);
    expect(html.match(/skeleton-card"/g)).toHaveLength(2);
    expect(html.match(/skeleton-chart/g)).toHaveLength(3);
    expect(html).toContain('aria-hidden="true"');
    expect(text(html)).toBe("Loading the forecast");
  });

  it("GivenEmpty_WhenRendered_ThenExplainsHowToAddAnArea", () => {
    const html = renderToStaticMarkup(<EmptyState />);
    expect(text(html)).toContain("To add one, enter its latitude and longitude");
    expect(html).toContain('href="/"');
  });

  it("GivenError_WhenRendered_ThenNamesTheSourceAndLinksToIt", () => {
    const html = renderToStaticMarkup(<ErrorState source="NWS discussion" url="https://x.test/" />);
    expect(text(html)).toContain("NWS discussion could not be loaded");
    expect(html).toContain('href="https://x.test/"');
    expect(html).toContain('role="alert"');
  });

  it("GivenNotCovered_WhenRendered_ThenNamesTheSourceWithoutErrorStyling", () => {
    const html = renderToStaticMarkup(
      <NotCoveredState source="NWS discussion" place="a point in Canada" />,
    );
    expect(text(html)).toBe("NWS discussion does not cover this point (a point in Canada).");
    expect(html).not.toMatch(/role="alert"|state-error/);
  });

  it("GivenAQueryValue_WhenParsed_ThenOnlyTheFourNamesCount", () => {
    expect(parsePreviewState("not-covered")).toBe("not-covered");
    expect(parsePreviewState("loading")).toBe("loading");
    expect(parsePreviewState("bogus")).toBeNull();
    expect(parsePreviewState(null)).toBeNull();
  });

  it("GivenEachPreview_WhenRendered_ThenShowsItsState", () => {
    expect(renderToStaticMarkup(<Preview state="error" />)).toContain("forecast.weather.gov");
    expect(text(renderToStaticMarkup(<Preview state="not-covered" />))).toContain("Canada");
  });
});
