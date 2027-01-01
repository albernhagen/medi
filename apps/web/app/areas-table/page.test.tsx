import { renderToReadableStream } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AreasLoading from "../areas/loading";
import AreasTablePage from "./page";

// The page reads the session cookie through next/headers, which needs a Next.js request.
const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const area = (n: number) => ({
  id: `a${n}`,
  name: "Mesa Lakes",
  latitude: 39.1,
  longitude: -107.6,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});
/** The most areas a user can save: enough for React to split any row it is allowed to. */
const areas = Array.from({ length: 25 }, (_, i) => area(i + 1));
const html = async () => new Response(await renderToReadableStream(await AreasTablePage())).text();

let calls: string[] = [];
beforeEach(() => {
  calls = [];
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal("fetch", (url: string) => {
    const { pathname } = new URL(url);
    calls.push(pathname);
    return pathname === "/areas" ? reply({ areas }) : reply({}, 502);
  });
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("/areas-table, the Areas page without JavaScript (MEDI-322)", () => {
  it("GivenNoJavaScript_WhenOpened_ThenAPlainMessageInTheMapsPlaceAndEveryRowInTheFirstAnswer", async () => {
    const page = await html();
    expect(page).toContain("The map needs JavaScript.");
    expect(page).not.toContain("map-frame");
    expect(page).toContain('href="/forecast?latitude=39.1&amp;longitude=-107.6&amp;area=a1"');
    // Each row's glance failed: its words are there, not a placeholder a script would replace.
    expect(page.split('class="area-failed"')).toHaveLength(26);
    expect(page).toContain("Didn&#x27;t load");
    expect(page).not.toMatch(/skeleton|<template|<script/);
  });

  it("GivenAnAreaWithOtherElevations_WhenOpened_ThenEverySubRowIsOpenWithNoButton", async () => {
    const week = { average: 6, likelyLow: 4, likelyHigh: 8, modelsSplit: false };
    const elevation = (label: string, feet: number, average: number) => ({
      label,
      feet,
      next7d: week,
      next14d: { average, likelyLow: 9, likelyHigh: 20, models: 3, modelsSplit: false },
    });
    const glance = {
      elevationFeet: 11018,
      weather: { status: "ok", next7d: week },
      avalanche: { status: "no_zone" },
      elevations: [
        elevation("Pass", 11018, 12),
        elevation("Ski line", 12500, 17),
        elevation("Hut", 9500, 11),
      ],
    };
    const answering = (units: string) =>
      vi.stubGlobal("fetch", (url: string) => {
        const { pathname } = new URL(url);
        if (pathname === "/me") return reply({ email: "friend@example.com", units });
        return pathname === "/areas" ? reply({ areas: [area(1)] }) : reply(glance);
      });
    answering("imperial");
    const page = await html();
    expect(page.split('class="area-elevation"')).toHaveLength(3);
    expect(page).toContain("Ski line, 12,500 ft");
    expect(page).toContain("Hut, 9,500 ft");
    // Each row has its own 14-day snow; the area's own was left out of the weather, so it is a dash.
    expect(page.split("3 models")).toHaveLength(3);
    expect(page).toContain("17″");
    expect(page).toContain("11″");
    expect(page).not.toContain("aria-expanded");
    expect(page).not.toContain("more elevation");
    answering("metric");
    const metric = (await html()).split(/<[^>]*>/).join("");
    expect(metric).toContain("Ski line, 3,810 m");
    expect(metric).toContain("43 cm43 centimetres");
    expect(metric).not.toMatch(/\d(″| ft\b)/);
  });

  it("GivenThePage_WhenOpened_ThenItAsksForTheUnitsTheListAndOneGlanceEachAndNoZones", async () => {
    await html();
    expect(calls).toEqual(["/me", "/areas", ...areas.map((a) => `/areas/${a.id}/glance`)]);
  });

  it("GivenASignedOutVisitor_WhenOpened_ThenGoesToSignInAndCallsNoApi", async () => {
    session.token = null;
    const error = await html().catch((e: unknown) => e);
    expect(String((error as { digest?: unknown }).digest)).toContain("/sign-in?next=%2Fareas");
    expect(calls).toEqual([]);
  });

  it("GivenNoJavaScript_WhenAreasOpens_ThenItsLoadingPageSendsTheBrowserHere", async () => {
    const page = await new Response(await renderToReadableStream(<AreasLoading />)).text();
    const without = /<noscript>(.*?)<\/noscript>/.exec(page)?.[1] ?? "";
    expect(without).toContain('<meta http-equiv="refresh" content="0; url=/areas-table"/>');
    expect(without).toContain('<a href="/areas-table">');
  });
});
