import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { THEME_SCRIPT } from "../lib/theme";
import RootLayout, { metadata } from "./layout";
import Home from "./page";

// next/font only works inside the Next.js compiler; outside it the loader is an empty module.
vi.mock("next/font/local", () => ({
  default: (options: { src: string }) => ({
    variable: options.src.includes("semi-condensed") ? "font-semi" : "font-sofia",
  }),
}));

// The layout reads the session cookie to decide whether the header has the search box (MEDI-310).
const session = vi.hoisted(() => ({ token: "" }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  usePathname: () => "/",
  useRouter: () => ({ push: () => {} }),
}));

/** Where a Next.js redirect() error sends the browser. */
const redirectTarget = (error: unknown) =>
  String((error as { digest?: unknown }).digest ?? "").split(";")[2];

describe("Home", () => {
  it("GivenASignedOutVisitor_WhenRendered_ThenLinksToSignInWithNoCoordinateForm", async () => {
    session.token = "";
    const html = renderToStaticMarkup(await Home());
    expect(html).toContain("<h1>Medi</h1>");
    expect(html).toMatch(/<svg class="logo-plate"[^>]*role="img" aria-label="Medi">/);
    expect(html).toContain('<a href="/sign-in">Sign in</a>');
    expect(html).not.toContain("<form");
    expect(html).not.toContain("<input");
    expect(html).not.toMatch(/latitude|longitude/i);
  });

  it("GivenASignedInUser_WhenVisitingHome_ThenGoesToTheAreasPage", async () => {
    session.token = "token-1";
    const error = await Home().catch((e: unknown) => e);
    expect(redirectTarget(error)).toBe("/areas");
  });
});

describe("RootLayout", () => {
  it("GivenAChild_WhenRendered_ThenPutsItInsideTheShellInAnEnglishHtmlBody", async () => {
    session.token = "";
    const html = renderToStaticMarkup(await RootLayout({ children: <p>child</p> }));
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
    // Signed out, there is nothing to search.
    expect(html).not.toContain("place-search");
    expect(html).not.toContain("Use my location");
  });

  it("GivenTheAreaSlot_WhenRendered_ThenPutsItInTheTopBarOnALineAfterTheNavigation", async () => {
    session.token = "";
    const html = renderToStaticMarkup(
      await RootLayout({
        children: <p>child</p>,
        area: <p className="shell-area">Grand Mesa</p>,
      }),
    );
    // Signed out, Medi goes home: /areas would only bounce a visitor to sign-in.
    expect(html).toMatch(
      /<a class="shell-brand" href="\/"><svg class="logo-wordmark"[^>]*aria-label="Medi">[^]*<\/svg><\/a><nav /,
    );
    expect(html).toMatch(/<\/nav><p class="shell-area">Grand Mesa[^]*<\/header>/);
  });

  it("GivenASession_WhenRendered_ThenTheHeaderHasMediTheSearchBoxUseMyLocationThenTheLinks", async () => {
    session.token = "token-1";
    const html = renderToStaticMarkup(await RootLayout({ children: <p>child</p> }));
    const bar = html.slice(html.indexOf('<header class="shell-bar">'), html.indexOf("</header>"));
    const order = [
      'class="shell-brand" href="/areas"',
      'role="search"',
      "Use my location",
      "shell-nav",
    ];
    const at = order.map((part) => bar.indexOf(part));
    expect(at.every((i) => i >= 0)).toBe(true);
    expect([...at].sort((a, b) => a - b)).toEqual(at);
    expect(bar).toContain('placeholder="Search a peak, pass, town or ski area"');
  });
});
