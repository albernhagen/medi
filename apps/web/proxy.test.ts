import { readdirSync } from "node:fs";
import { join } from "node:path";
import { NextRequest } from "next/server";
import { describe, expect, it } from "vitest";
import { config, proxy } from "./proxy";

const ORIGIN = "https://medi.example.com";

function visit(path: string, init: { session?: string; action?: boolean } = {}) {
  const headers = new Headers();
  if (init.session) headers.set("cookie", `medi_session=${init.session}`);
  if (init.action) headers.set("next-action", "abc");
  return proxy(
    new NextRequest(`${ORIGIN}${path}`, { headers, method: init.action ? "POST" : "GET" }),
  );
}

/** Every address under app/ that a page or a route handler answers. */
function routes(dir = join(import.meta.dirname, "app"), path = ""): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    if (entry.isDirectory()) {
      return entry.name.startsWith("@")
        ? []
        : routes(join(dir, entry.name), `${path}/${entry.name}`);
    }
    return /^(page\.tsx|route\.ts)$/.test(entry.name) ? [path || "/"] : [];
  });
}

const OPEN = ["/search/places", "/sign-in", "/sign-in/callback", "/sign-in/google"];

describe("proxy", () => {
  it("GivenNoSession_WhenAnyRouteIsOpened_ThenOnlyTheOpenListAnswers", () => {
    const all = routes();
    expect(all).toEqual(expect.arrayContaining(["/", "/areas", "/forecast", "/search", ...OPEN]));
    const open = all.filter((path) => !visit(path).headers.has("location"));
    expect(open.sort()).toEqual(OPEN);
  });

  it.each(["/", "/nope", "/robots.txt", "/sign-in/other", "/sign-inx"])(
    "GivenNoSession_When%sIsOpened_ThenGoesToSignIn",
    (path) => {
      const response = visit(path);
      expect(response.status).toBe(307);
      expect(response.headers.get("location")).toBe(`${ORIGIN}/sign-in`);
      expect(response.headers.get("cache-control")).toBe("no-store");
    },
  );

  it("GivenNoSession_WhenAForecastOrAreasIsOpened_ThenSignInKnowsWhereToGoBack", () => {
    for (const path of ["/forecast?latitude=39.1&longitude=-107.6", "/areas"]) {
      const location = new URL(visit(path).headers.get("location")!);
      expect(location.pathname).toBe("/sign-in");
      expect(location.searchParams.get("next")).toBe(path);
    }
  });

  it("GivenASession_WhenAPageIsOpened_ThenLetsItThrough", () => {
    for (const path of ["/", "/areas", "/forecast?latitude=1&longitude=2"]) {
      expect(visit(path, { session: "token-1" }).headers.has("location")).toBe(false);
    }
  });

  it("GivenNoSession_WhenAServerActionIsSent_ThenTheActionAnswers", () => {
    expect(visit("/areas", { action: true }).headers.has("location")).toBe(false);
  });

  it("GivenTheMatcher_WhenPathsAreCompared_ThenOnlyBuiltFilesSkipTheCheck", () => {
    const matcher = new RegExp(`^${config.matcher[0]}$`);
    expect(matcher.test("/_next/static/chunks/a.js")).toBe(false);
    for (const path of ["/", "/areas", "/_next/image", "/icon.svg"]) {
      expect(matcher.test(path)).toBe(true);
    }
  });
});
