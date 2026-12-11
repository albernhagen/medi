import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import RootLayout, { metadata } from "./layout";
import Home from "./page";

describe("Home", () => {
  it("GivenThePlaceholder_WhenRendered_ThenShowsHeadingAndComingSoonLine", () => {
    const html = renderToStaticMarkup(<Home />);
    expect(html).toContain("<h1>Medi</h1>");
    expect(html).toContain("The mountain forecast portal is coming soon.");
  });
});

describe("RootLayout", () => {
  it("GivenAChild_WhenRendered_ThenPutsItInsideAnEnglishHtmlBody", () => {
    const html = renderToStaticMarkup(
      <RootLayout>
        <p>child</p>
      </RootLayout>,
    );
    // React adds an empty <head> when it renders a full document.
    expect(html).toMatch(/^<html lang="en">(<head><\/head>)?<body><p>child<\/p><\/body><\/html>$/);
    expect(metadata.title).toBe("Medi");
  });
});
