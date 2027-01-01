import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { EmptyState, ErrorState, LoadingShapes, LoadingState, NotCoveredState } from "./states";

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

  it.each([
    ["words", ["title", "danger"], ["snow", "wind"]],
    ["charts", ["snow", "wind"], ["title", "danger"]],
  ] as const)("GivenOnlyThe_%s_ThenOnlyTheirShapesShow", (parts, shown, left) => {
    const html = renderToStaticMarkup(<LoadingShapes parts={parts} />);
    for (const part of shown) expect(html).toContain(`skeleton-${part}"`);
    for (const part of left) expect(html).not.toContain(`skeleton-${part}"`);
    expect(text(html)).toBe("");
  });

  it("GivenAnyPage_WhenItsEmptyStateRenders_ThenNoneSaysAreasCantBeSaved", () => {
    const sources = ["states.tsx", "../app/areas/areas-view.tsx", "../app/page.tsx"]
      .map((file) => readFileSync(join(__dirname, file), "utf8"))
      .join("\n");
    expect(sources).not.toMatch(/can&apos;t save areas|can't save areas/);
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
