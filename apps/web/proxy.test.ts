import { readdirSync } from "node:fs";
import { join } from "node:path";
import { NextRequest } from "next/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { contentSecurityPolicy } from "./lib/content-security-policy";
import { API_PATHS } from "./app/sign-in/session";
import { config, proxy } from "./proxy";

const ORIGIN = "https://medi.example.com";

function visit(path: string, init: { session?: string; cookie?: string; action?: boolean } = {}) {
  const headers = new Headers();
  if (init.session) headers.set("cookie", `medi_session=${init.session}`);
  if (init.cookie) headers.set("cookie", init.cookie);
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
  "robots.ts": "/robots.txt",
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

/** The files under public/, each served at its own name. */
const publicFiles = () =>
  readdirSync(join(import.meta.dirname, "public")).map((file) => `/${file}`);

const OPEN = [
  "/.well-known/oauth-authorization-server",
  "/.well-known/oauth-protected-resource",
  "/.well-known/oauth-protected-resource/mcp",
  "/app-icons/icon-192.png",
  "/app-icons/icon-512.png",
  "/app-icons/maskable-512.png",
  "/apple-icon",
  "/icon.svg",
  "/manifest.webmanifest",
  "/mcp",
  "/oauth/token",
  "/robots.txt",
  "/search/places",
  "/sign-in",
  "/sign-in/callback",
  "/sign-in/google",
  "/sw.js",
  "/welcome",
];

describe("proxy", () => {
  it("GivenNoSession_WhenAnyRouteIsOpened_ThenOnlyTheOpenListAnswers", async () => {
    const all = [...routes(), ...publicFiles()];
    expect(all).toEqual(expect.arrayContaining(["/", "/areas", "/forecast", "/search", ...OPEN]));
    const open: string[] = [];
    for (const path of all) if (!(await visit(path)).headers.has("location")) open.push(path);
    expect(open.sort()).toEqual(OPEN);
  });

  it("GivenNoSession_WhenTheHomeAddressIsOpened_ThenGoesToThePublicPage", async () => {
    for (const path of ["/", "/?utm_source=a"]) {
      const response = await visit(path);
      expect(response.status).toBe(307);
      expect(response.headers.get("location")).toBe(`${ORIGIN}/welcome`);
      expect(response.headers.get("cache-control")).toBe("no-store");
    }
  });

  it.each([
    "/areas",
    "/forecast",
    "/invites",
    "/admin",
    "/search",
    "/benchmark",
    "/nope",
    // Only the exact public addresses are open, nothing under or next to them (ADR-0243).
    "/welcome/anything",
    "/welcome-more",
    "/Welcome",
    "/robots.txt/other",
    "/sitemap.xml",
    "/sign-in/other",
    "/sign-inx",
    // Next to the manifest and icons, but not on the open list (ADR-0212).
    "/app-icons",
    "/app-icons/icon-1024.png",
    "/app-icons/icon-192.png/other",
    "/apple-icon/other",
    "/manifest.json",
    // Only the service worker's own script, not what is next to it (ADR-0303).
    "/sw.js/other",
    "/sw.js.map",
    "/maplibre-gl-worker.mjs",
    // Only the addresses Claude calls (ADR-0343). The API's other two OAuth routes need a session.
    "/mcp/other",
    "/oauth/request",
    "/oauth/approve",
    "/.well-known/openid-configuration",
    "/connect",
    "/connect-claude",
  ])("GivenNoSession_When%sIsOpened_ThenGoesToSignIn", async (path) => {
    const response = await visit(path);
    expect(response.status).toBe(307);
    const location = new URL(response.headers.get("location")!);
    expect(`${location.origin}${location.pathname}`).toBe(`${ORIGIN}/sign-in`);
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

  it("GivenASessionOrNone_ThenTheAnswerSaysWhoseItIsForTheServiceWorker (MEDI-651)", async () => {
    const tokenOf = (sub: string) =>
      `e30.${Buffer.from(JSON.stringify({ sub })).toString("base64url")}.sig`;
    const account = async (path: string, session?: string) =>
      (await visit(path, session ? { session } : {})).headers.get("x-medi-account");
    const ann = await account("/areas", tokenOf("ann"));
    expect(ann).toMatch(/^[\w-]{43}$/);
    expect(await account("/sign-in", tokenOf("ann"))).toBe(ann);
    expect(await account("/areas", tokenOf("bob"))).not.toBe(ann);
    for (const path of ["/areas", "/sign-in", "/welcome"]) {
      expect(await account(path)).toBe("none");
    }
    // A token that can't be read names no one, so nothing is kept or deleted for it.
    expect(await account("/areas", "token-1")).toBeNull();
  });

  it("GivenOnlyARefreshCookie_WhenFirebaseIsAsked_ThenTheAnswerSaysWhetherTheSessionEnded (MEDI-651)", async () => {
    vi.stubEnv("MEDI_PUBLIC_URL", ORIGIN);
    vi.stubEnv("MEDI_GOOGLE_CLIENTID", "client");
    vi.stubEnv("MEDI_GOOGLE_CLIENTSECRET", "not-a-secret");
    vi.stubEnv("MEDI_FIREBASE_APIKEY", "not-a-key");
    vi.spyOn(console, "error").mockImplementation(() => {});
    const inAnHour = Math.floor(Date.now() / 1000) + 3600;
    const claims = Buffer.from(JSON.stringify({ sub: "ann", exp: inAnHour })).toString("base64url");
    const answers = async (path: string, status: number, body: object) => {
      vi.stubGlobal("fetch", async () => new Response(JSON.stringify(body), { status }));
      const { headers } = await visit(path, { cookie: "medi_refresh=b" });
      // The sign-in page is told the same.
      if (path !== "/areas") {
        expect(headers.get("x-middleware-request-x-medi-account")).toBe(
          headers.get("x-medi-account"),
        );
      }
      return [headers.get("x-medi-account"), headers.get("x-medi-renewed")];
    };
    try {
      for (const path of ["/areas", "/sign-in?next=%2Fareas"]) {
        // Failing: the next request asks again, so the session may go on.
        expect(await answers(path, 503, {})).toEqual(["unknown", null]);
        const refused = { error: { message: "TOKEN_EXPIRED" } };
        expect(await answers(path, 400, refused)).toEqual(["none", null]);
        const renewed = { id_token: `e30.${claims}.sig`, refresh_token: "c" };
        expect(await answers(path, 200, renewed)).toEqual([
          expect.stringMatching(/^[\w-]{43}$/),
          "1",
        ]);
      }
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  });

  it("GivenAnyCookies_WhenThePublicPageIsOpened_ThenNoneReachesThePage", async () => {
    const response = await visit("/welcome", { cookie: "medi_session=a; medi_refresh=b" });
    expect(response.status).toBe(200);
    expect(response.headers.has("set-cookie")).toBe(false);
    // Next.js drops every request header not named here before the page and layout read them.
    const passed = response.headers.get("x-middleware-override-headers")!.split(",");
    expect(passed).toContain("x-nonce");
    expect(passed).not.toContain("cookie");
    expect(passed).not.toContain("x-medi-account");
    // Any other page still gets them.
    const areas = await visit("/areas", { session: "token-1" });
    expect(areas.headers.get("x-middleware-override-headers")!.split(",")).toContain("cookie");
  });

  it("GivenNoSession_WhenThePublicPageIsOpened_ThenNothingIsAskedOfAnyService", async () => {
    // Real Google sign-in is set up and the browser holds a refresh token, so any closed page
    // would ask Firebase for a new session first (ADR-0223).
    vi.stubEnv("MEDI_PUBLIC_URL", ORIGIN);
    vi.stubEnv("MEDI_GOOGLE_CLIENTID", "client");
    vi.stubEnv("MEDI_GOOGLE_CLIENTSECRET", "not-a-secret");
    vi.stubEnv("MEDI_FIREBASE_APIKEY", "not-a-key");
    const fetch = vi.fn(async () => new Response("{}", { status: 503 }));
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      await visit("/welcome", { cookie: "medi_refresh=b" });
      expect(fetch).not.toHaveBeenCalled();
      // The same visitor at the home address is renewed, so the setup above would show a call.
      await visit("/", { cookie: "medi_refresh=b" });
      expect(fetch).toHaveBeenCalledOnce();
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  });

  it("GivenAnyCookies_WhenAnAddressClaudeCallsIsAsked_ThenTheSessionIsNeitherReadNorRenewed", async () => {
    vi.stubEnv("MEDI_PUBLIC_URL", ORIGIN);
    vi.stubEnv("MEDI_GOOGLE_CLIENTID", "client");
    vi.stubEnv("MEDI_GOOGLE_CLIENTSECRET", "not-a-secret");
    vi.stubEnv("MEDI_FIREBASE_APIKEY", "not-a-key");
    const fetch = vi.fn(async () => new Response("{}", { status: 503 }));
    vi.stubGlobal("fetch", fetch);
    try {
      for (const path of API_PATHS) {
        const { headers, status } = await visit(path, { cookie: "medi_session=a; medi_refresh=b" });
        expect(status).toBe(200);
        for (const name of ["location", "set-cookie", "x-medi-account"]) {
          expect(headers.has(name), `${path} ${name}`).toBe(false);
        }
        expect(headers.get("x-middleware-override-headers")!.split(",")).not.toContain("cookie");
        expect(headers.get("content-security-policy")).toContain("default-src 'self'");
      }
      expect(fetch).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
    }
  });

  it("GivenNoSession_WhenARequestToConnectIsOpened_ThenSignInGetsAllOfIt (MEDI-831)", async () => {
    const path = `/connect?client_id=https%3A%2F%2Fclaude.ai%2Fa&state=${"s%2F".repeat(450)}`;
    const location = new URL((await visit(path)).headers.get("location")!);
    expect(location.pathname).toBe("/sign-in");
    expect(location.searchParams.get("next")).toBe(path);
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
    { name: "the public page", path: "/welcome" },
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

  it("GivenThePageThatConnectsClaude_WhenBuilt_ThenOnlyItsFormMayEndAtTheClient (ADR-0343)", async () => {
    const policyOf = async (path: string) =>
      directives(
        (await visit(path, { session: "token-1" })).headers.get("content-security-policy")!,
      );
    const connect = await policyOf("/connect?state=1");
    expect(connect.get("form-action")).toEqual([
      "'self'",
      "https://accounts.google.com",
      "https://claude.ai",
      "https://claude.com",
      "http://localhost:*",
      "http://127.0.0.1:*",
    ]);
    // It can't be framed, so another site can't trick a person into pressing Allow.
    expect(connect.get("frame-ancestors")).toEqual(["'none'"]);
    for (const path of ["/connect-claude", "/areas", "/sign-in"]) {
      const policy = await policyOf(path);
      expect(policy.get("form-action")).toEqual(["'self'", "https://accounts.google.com"]);
      expect([...policy.keys()]).toEqual([...connect.keys()]);
    }
  });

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
