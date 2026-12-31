import { readdirSync } from "node:fs";
import { join } from "node:path";
import { NextRequest } from "next/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { contentSecurityPolicy } from "./lib/content-security-policy";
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

/** The addresses Next.js gives app/'s special files (not in the folder's own name). */
const SPECIAL_FILES: Record<string, string> = {
  "manifest.ts": "/manifest.webmanifest",
  "apple-icon.tsx": "/apple-icon",
  "icon.svg": "/icon.svg",
};

/** Every address under app/ that a page, a route handler or a special file answers. */
function routes(dir = join(import.meta.dirname, "app"), path = ""): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    if (entry.isDirectory()) {
      return entry.name.startsWith("@")
        ? []
        : routes(join(dir, entry.name), `${path}/${entry.name}`);
    }
    const special = SPECIAL_FILES[entry.name];
    if (special) return [`${path}${special}`];
    return /^(page|route)\.tsx?$/.test(entry.name) ? [path || "/"] : [];
  });
}

const OPEN = [
  "/app-icons/icon-192.png",
  "/app-icons/icon-512.png",
  "/app-icons/maskable-512.png",
  "/apple-icon",
  "/icon.svg",
  "/manifest.webmanifest",
  "/search/places",
  "/sign-in",
  "/sign-in/callback",
  "/sign-in/google",
];

describe("proxy", () => {
  it("GivenNoSession_WhenAnyRouteIsOpened_ThenOnlyTheOpenListAnswers", async () => {
    const all = routes();
    expect(all).toEqual(expect.arrayContaining(["/", "/areas", "/forecast", "/search", ...OPEN]));
    const open: string[] = [];
    for (const path of all) if (!(await visit(path)).headers.has("location")) open.push(path);
    expect(open.sort()).toEqual(OPEN);
  });

  it.each([
    "/",
    "/welcome",
    "/nope",
    "/robots.txt",
    "/sign-in/other",
    "/sign-inx",
    // Next to the manifest and icons, but not on the open list (ADR-0212).
    "/app-icons",
    "/app-icons/icon-1024.png",
    "/app-icons/icon-192.png/other",
    "/apple-icon/other",
    "/manifest.json",
  ])("GivenNoSession_When%sIsOpened_ThenGoesToSignIn", async (path) => {
    const response = await visit(path);
    expect(response.status).toBe(307);
    expect(response.headers.get("location")).toBe(`${ORIGIN}/sign-in`);
    expect(response.headers.get("cache-control")).toBe("no-store");
  });

  it("GivenNoSession_WhenAForecastOrAreasIsOpened_ThenSignInKnowsWhereToGoBack", async () => {
    for (const path of ["/forecast?latitude=39.1&longitude=-107.6", "/areas"]) {
      const location = new URL((await visit(path)).headers.get("location")!);
      expect(location.pathname).toBe("/sign-in");
      expect(location.searchParams.get("next")).toBe(path);
    }
  });

  it("GivenASession_WhenAPageIsOpened_ThenLetsItThrough", async () => {
    for (const path of ["/", "/areas", "/forecast?latitude=1&longitude=2"]) {
      expect((await visit(path, { session: "token-1" })).headers.has("location")).toBe(false);
    }
  });

  it("GivenNoSession_WhenAServerActionIsSent_ThenTheActionAnswers", async () => {
    expect((await visit("/areas", { action: true })).headers.has("location")).toBe(false);
  });

  it("GivenTheMatcher_WhenPathsAreCompared_ThenOnlyBuiltFilesSkipTheCheck", () => {
    const matcher = new RegExp(`^${config.matcher[0]}$`);
    expect(matcher.test("/_next/static/chunks/a.js")).toBe(false);
    for (const path of ["/", "/areas", "/_next/image", "/icon.svg"]) {
      expect(matcher.test(path)).toBe(true);
    }
  });
});

/** The policy as directive name to its sources. */
function directives(policy: string): Map<string, string[]> {
  return new Map(
    policy.split(";").map((part) => {
      const [name, ...sources] = part.trim().split(/\s+/);
      return [name!, sources];
    }),
  );
}

// The only outside hosts the browser may reach, and where (MEDI-321, ADR-0169).
const OUTSIDE_HOSTS: Record<string, string[]> = {
  "https://tiles.openfreemap.org": ["img-src", "connect-src", "font-src"],
  // Terrain Tiles on AWS, for the Areas map's shaded terrain (MEDI-516, ADR-0180).
  "https://elevation-tiles-prod.s3.amazonaws.com": ["img-src", "connect-src"],
  "https://accounts.google.com": ["form-action"],
};

/** A source that names no host: a keyword like 'self' or a nonce, or the data: and blob: schemes. */
const NO_HOST = /^('[a-z-]+'|'nonce-[A-Za-z0-9+/]+={0,2}'|data:|blob:)$/;

describe("content security policy", () => {
  afterEach(() => vi.unstubAllEnvs());

  const PAGES = [
    { name: "sign-in", path: "/sign-in" },
    { name: "Areas", path: "/areas", session: "token-1" },
    { name: "forecast", path: "/forecast?latitude=39.1&longitude=-107.6", session: "token-1" },
    { name: "a signed-out redirect", path: "/areas" },
    { name: "a server action", path: "/areas", action: true },
  ];

  it.each(PAGES)(
    "GivenProduction_WhenTheResponseForThe$nameIsBuilt_ThenItEnforcesOnlyMediAndItsHosts",
    async (page) => {
      vi.stubEnv("NODE_ENV", "production");
      const response = await visit(page.path, page);
      expect(response.headers.has("content-security-policy-report-only")).toBe(false);
      const policy = directives(response.headers.get("content-security-policy")!);
      expect(policy.get("default-src")).toEqual(["'self'"]);
      expect(policy.get("script-src")).toEqual([
        "'self'",
        expect.stringMatching(/^'nonce-.{24}'$/),
      ]);
      expect(policy.get("worker-src")).toEqual(["'self'", "blob:"]);
      expect(policy.get("child-src")).toEqual(["'self'", "blob:"]);
      expect(policy.get("form-action")).toEqual(["'self'", "https://accounts.google.com"]);
      expect(policy.get("object-src")).toEqual(["'none'"]);
      for (const [name, sources] of policy) {
        for (const source of sources) {
          if (NO_HOST.test(source)) continue;
          expect(OUTSIDE_HOSTS[source], `${name} allows ${source}`).toContain(name);
        }
      }
      for (const [host, names] of Object.entries(OUTSIDE_HOSTS)) {
        for (const name of names) expect(policy.get(name)).toContain(host);
      }
    },
  );

  it("GivenAPage_WhenServed_ThenNextJsAndTheLayoutGetTheSameNonceAsTheBrowser", async () => {
    const response = await visit("/areas", { session: "token-1" });
    const policy = response.headers.get("content-security-policy")!;
    const nonce = /'nonce-([^']+)'/.exec(policy)![1];
    // NextResponse.next passes changed request headers on under this prefix.
    expect(response.headers.get("x-middleware-request-x-nonce")).toBe(nonce);
    expect(response.headers.get("x-middleware-request-content-security-policy")).toBe(policy);
  });

  it("GivenTwoRequests_WhenServed_ThenEachGetsItsOwnNonce", async () => {
    const nonce = async () =>
      (await visit("/sign-in")).headers.get("content-security-policy")!.match(/'nonce-[^']+'/)![0];
    const nonces = [await nonce(), await nonce()];
    expect(nonces[0]).not.toBe(nonces[1]);
  });

  it("GivenNextDev_WhenThePolicyIsBuilt_ThenOnlyDevelopmentAllowsEval", async () => {
    vi.stubEnv("NODE_ENV", "development");
    expect((await visit("/sign-in")).headers.get("content-security-policy")).toContain(
      "'unsafe-eval'",
    );
    vi.stubEnv("NODE_ENV", "production");
    expect((await visit("/sign-in")).headers.get("content-security-policy")).not.toContain(
      "unsafe-eval",
    );
    expect(contentSecurityPolicy("abc", { dev: false })).not.toContain("unsafe-eval");
  });
});
