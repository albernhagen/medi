import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AreasPage from "../areas/page";
import ForecastPage from "../forecast/page";
import { sampleAvalancheBody, sampleForecast } from "../forecast/sample";
import { SignInView } from "../sign-in/sign-in-view";
import type { KeepPage } from "./keep-page";

// Which loads the installed app keeps (MEDI-651): what the server tells the browser's part to keep,
// recorded by a stand-in for that part, over a stand-in for the API.

type Kept = Parameters<typeof KeepPage>[0];
const seen = vi.hoisted(() => ({ kept: [] as unknown[], token: "" }));
vi.mock("./keep-page", () => ({
  KeepPage: (props: object) => {
    seen.kept.push(props);
    return null;
  },
  ForgetKeptPages: () => <i>forget</i>,
}));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => ({ name: "medi_session", value: seen.token }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {}, push: () => {} }),
  useSearchParams: () => null,
}));

const NOW = Date.parse("2026-02-20T18:00:00Z");
const TOKEN = `e30.${Buffer.from(JSON.stringify({ sub: "ann" })).toString("base64url")}.sig`;
const AREA = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.11539,
  longitude: -107.6584,
  placeName: "",
  createdAt: "2026-02-01T09:00:00Z",
  elevations: [{ label: "Lake", feet: 10536 }],
};
const GLANCE = {
  weather: { status: "ok" },
  avalanche: { status: "no_zone" },
};
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
let answers: Record<string, () => Promise<Response>>;
let asked: string[];

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  seen.kept = [];
  seen.token = TOKEN;
  asked = [];
  answers = {
    "/areas": () => reply({ areas: [AREA] }),
    "/areas/a1/glance": () => reply(GLANCE),
    "/areas/a1/summary": () => reply({ status: "ready", summary: "Snow." }),
    "/weather/forecast": () => reply(sampleForecast()),
    "/avalanche/forecast": () => reply(sampleAvalancheBody()),
  };
  vi.stubGlobal("fetch", (url: string) => {
    const { pathname } = new URL(url);
    asked.push(pathname);
    return answers[pathname]?.() ?? reply({ code: "source_failed" }, 502);
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function kept(page: ReactNode): Promise<Kept | undefined> {
  await new Response((await prerender(page)).prelude).text();
  expect(seen.kept.length).toBeLessThan(2);
  return seen.kept[0] as Kept | undefined;
}
const areas = async () => kept(await AreasPage());
const forecast = async (more: Record<string, string> = {}) =>
  kept(
    await ForecastPage({
      searchParams: Promise.resolve({ latitude: "39.11539", longitude: "-107.6584", ...more }),
    }),
  );

describe("the Areas page", () => {
  it("GivenItLoaded_ThenItIsKeptWithItsTimeAndTheAreasThatStillExist", async () => {
    expect(await areas()).toEqual({
      account: expect.stringMatching(/^[\w-]{43}$/) as string,
      facts: { loadedAt: NOW },
      areas: ["a1"],
    });
  });

  it("GivenTheListFailed_ThenNothingIsKeptOrDeleted", async () => {
    answers["/areas"] = () => reply({}, 502);
    expect(await areas()).toBeUndefined();
  });

  it("GivenNoRowLoaded_ThenTheEarlierCopyStays_ButADeletedAreaStillGoes", async () => {
    answers["/areas/a1/glance"] = () => reply({}, 502);
    expect(await areas()).toMatchObject({ facts: null, areas: ["a1"] });
  });

  it("GivenATokenThatNamesNoOne_ThenNothingIsKept", async () => {
    seen.token = "token-1";
    expect(await areas()).toBeUndefined();
  });
});

describe("a forecast", () => {
  it("GivenASavedArea_ThenItsViewPointAndElevationGoWithIt", async () => {
    const point = {
      area: "a1",
      latitude: 39.11539,
      longitude: -107.6584,
      feet: sampleForecast().point.elevation,
    };
    expect((await forecast())?.facts).toEqual({ loadedAt: NOW, views: ["overview"], ...point });
    seen.kept = [];
    expect((await forecast({ view: "weather" }))?.facts?.views).toEqual(["charts", "weather"]);
  });

  it("GivenItsAiSummary_ThenTheApiIsAskedForItOnce", async () => {
    await forecast();
    expect(asked.filter((path) => path === "/areas/a1/summary")).toHaveLength(1);
    expect(new Set(asked).size).toBe(asked.length);
  });

  it("GivenAPlaceThatIsntSaved_ThenNothingIsKept", async () => {
    answers["/areas"] = () => reply({ areas: [] });
    expect(await forecast()).toBeUndefined();
  });

  it.each(["/weather/forecast", "/avalanche/forecast"])(
    "Given%sFailed_ThenTheEarlierCopyStays",
    async (path) => {
      answers[path] = () => reply({ code: "source_failed" }, 502);
      expect(await forecast()).toBeUndefined();
    },
  );

  it("GivenNoAvalancheZoneThere_ThenItIsKeptAllTheSame", async () => {
    answers["/avalanche/forecast"] = () => reply({ code: "no_zone" }, 404);
    expect(await forecast()).toBeDefined();
  });
});

describe("the sign-in page", () => {
  it.each([
    [{ kind: "signed-out" }, true],
    [{ kind: "not-invited" }, true],
    [{ kind: "unavailable" }, false],
    [{ kind: "signed-in", email: "a@example.com" }, false],
  ] as const)("Given %o_ThenItDeletesTheKeptPages: %s", async (me, forgets) => {
    const page = (
      <SignInView me={me} status={null} mode="google" signIn="/in" signOut="/out" next={null} />
    );
    const html = await new Response((await prerender(page)).prelude).text();
    expect(html.includes("<i>forget</i>")).toBe(forgets);
  });
});
