import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { EmptyState, ErrorState, LoadingState, NotCoveredState } from "./states";

const text = (html: string) => html.split(/<[^>]*>/).join("");

describe("shared states", () => {
  it("GivenLoading_WhenRendered_ThenShowsSkeletonsForTheForecastsPartsHiddenFromReaders", () => {
    const html = renderToStaticMarkup(<LoadingState />);
    for (const part of ["title", "danger", "snow", "temperature", "water", "wind"]) {
      expect(html.match(new RegExp(`skeleton-${part}"`, "g"))).toHaveLength(1);
    }
    expect(html).toContain('role="status"');
    expect(html).toContain('aria-hidden="true"');
    expect(text(html)).toBe("Loading the forecast");
  });

  it("GivenEmpty_WhenRendered_ThenExplainsHowToAddAnAreaWithoutPromisingASave", () => {
    const html = renderToStaticMarkup(<EmptyState />);
    expect(text(html)).toContain("To add one, look it up by latitude and longitude");
    expect(text(html)).toContain("can&#x27;t save areas yet");
    expect(html).toContain('href="/"');
  });

  it("GivenError_WhenRendered_ThenNamesTheSourceAndLinksToIt", () => {
    const html = renderToStaticMarkup(
      <ErrorState source="The NWS discussion" url="https://x.test/" />,
    );
    expect(text(html)).toContain("The NWS discussion didn&#x27;t load");
    expect(html).toContain('href="https://x.test/"');
    expect(html).toContain('role="alert"');
  });

  it("GivenNotCovered_WhenRendered_ThenNamesTheSourceWithoutErrorStyling", () => {
    const html = renderToStaticMarkup(
      <NotCoveredState source="The NWS discussion" covers="the United States" />,
    );
    expect(text(html)).toBe(
      "The NWS discussion doesn&#x27;t cover this point. It covers the United States only.",
    );
    expect(html).not.toMatch(/role="alert"|<h2/);
  });

  it("GivenAReason_WhenTheErrorRenders_ThenItReplacesTheTryAgainSentence", () => {
    const html = renderToStaticMarkup(
      <ErrorState source="The forecast" url="https://x.test/" reason="Try again tomorrow" />,
    );
    expect(text(html)).toContain("Try again tomorrow, or read the original at its source.");
    expect(text(html)).not.toContain("few minutes");
  });

  it("GivenAHeadingAndText_WhenTheEmptyStateRenders_ThenShowsThemInsteadOfTheAreasMessage", () => {
    const html = renderToStaticMarkup(<EmptyState heading="No data">Nothing here.</EmptyState>);
    expect(text(html)).toBe("No dataNothing here.");
  });
});
