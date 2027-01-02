import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ForecastPage from "./page";
import { sampleForecast } from "./sample";

// A saved area's notes on the models (MEDI-429) on the History tab, as the server renders it.

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => ({ name: "medi_session", value: "token-1" }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
  useSearchParams: () => null,
}));

const point = { latitude: "39.11539", longitude: "-107.6584" };
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");
const AREA = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.11539,
  longitude: -107.6584,
  placeName: "",
  createdAt: "2026-02-01T09:00:00Z",
};
const note = (id: string, modelName: string, date: string, text: string) => {
  return { id, model: modelName, modelName, date, text, createdAt: "2026-02-19T09:00:00Z" };
};
const NOTES = [
  note("n2", "ECMWF", "2026-02-19", "Ran low in northwest flow <img src=x onerror=alert(1)>"),
  note("n1", "GFS", "2026-01-03", "Too warm"),
];
const answer = (notes: object[]) => ({
  notes,
  models: [
    { id: "NcepNbmConus", name: "NBM" },
    { id: "EcmwIfs", name: "ECMWF" },
  ],
  timeZone: "America/Denver",
});

let notes: () => Promise<Response>;
let forecast: () => Promise<Response>;
let calls: string[];
beforeEach(() => {
  // 11 PM on February 19 at the area, and already February 20 in UTC.
  vi.useFakeTimers({ now: new Date("2026-02-20T06:00:00Z"), toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  notes = () => reply(answer(NOTES));
  forecast = () => reply(sampleForecast());
  calls = [];
  vi.stubGlobal("fetch", (url: string) => {
    const { pathname } = new URL(url);
    calls.push(pathname);
    if (pathname === "/areas") return reply({ areas: [AREA] });
    if (pathname === "/areas/a1/model-notes") return notes();
    if (pathname === "/weather/forecast") return forecast();
    if (pathname === "/weather/accuracy") return reply({ code: "not_enough_data" }, 404);
    return reply({ code: "source_failed" }, 502);
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const streamed = async (page: ReactNode) => new Response((await prerender(page)).prelude).text();
const open = async (params: Record<string, string> = {}, render = streamed) =>
  render(
    await ForecastPage({
      searchParams: Promise.resolve({ ...point, view: "history", ...params }),
    }),
  );
/** The last copy of the section: the streamed answer follows its loading frame. */
const section = (html: string) => {
  const start = html.lastIndexOf('<section id="model-notes"');
  return start < 0 ? "" : html.slice(start, html.indexOf("</section>", start));
};

describe("the History tab of a saved area", () => {
  it("GivenNotes_ThenEachShowsItsDateModelAndTextInTheApisOrder_AsPlainText", async () => {
    const html = section(await open());
    const words = plain(html);
    expect(words).toContain("Thu, Feb 19, 2026 ECMWFRan low in northwest flow");
    expect(words).toContain("Sat, Jan 3, 2026 GFSToo warm");
    expect(words.indexOf("Feb 19")).toBeLessThan(words.indexOf("Jan 3"));
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).not.toContain("<img");
    expect(words).toContain("Add a note");
    expect(html).not.toContain("<form");
  });

  it("GivenTheAccuracyIsOn_ThenTheNotesAreDirectlyUnderIt", async () => {
    vi.stubEnv("MEDI_ACCURACY_ENABLED", "true");
    const html = await open({}, async (page) => renderToStaticMarkup(page));
    const ids = [...html.matchAll(/<section id="([^"]+)"/g)].map(([, id]) => id);
    expect(ids).toEqual(["history", "forecast-accuracy", "model-notes"]);
    // Its answer is "not enough data", and the notes show all the same.
    expect(plain(section(await open()))).toContain("Too warm");
  });

  it("GivenTheAccuracyIsSwitchedOff_ThenTheTabStillShowsTheNotes", async () => {
    const html = await open();
    expect(html).toMatch(/aria-current="page"[^>]*><span[^>]*>History</);
    expect(html).not.toContain("forecast-accuracy");
    expect(plain(section(html))).toContain("Too warm");
    expect(calls).not.toContain("/weather/accuracy");
  });

  it("GivenNoNotes_ThenOneSentenceAndTheFormWithTodayAtTheArea", async () => {
    notes = () => reply(answer([]));
    const html = section(await open());
    expect(plain(html)).toContain("You have no notes for this area yet.");
    expect(html).toMatch(/<input[^>]*type="date"[^>]*max="2026-02-19"[^>]*value="2026-02-19"/);
    expect([...html.matchAll(/<option[^>]*>([^<]+)/g)].map(([, name]) => name)).toEqual([
      "Choose a model",
      "NBM",
      "ECMWF",
    ]);
  });

  it("GivenTheNotesFail_ThenTheSectionSaysSoAndTheRestShows", async () => {
    for (const answered of [
      () => reply({ code: "notes_unavailable" }, 503),
      () => Promise.reject(new DOMException("timed out", "TimeoutError")),
    ]) {
      notes = answered;
      const html = await open();
      expect(section(html)).toContain('role="alert"');
      expect(plain(section(html))).toContain("Your notes didn't load.");
      expect(html).toContain("<h1>Mesa Lakes</h1>");
      expect(html).toContain('<footer id="sources"');
    }
  });

  it("GivenTheWeatherForecastFails_ThenTheNotesStillShow", async () => {
    forecast = () => reply({ code: "source_failed" }, 502);
    const html = await open();
    expect(html).toContain("couldn&#x27;t reach the forecast service");
    expect(plain(section(html))).toContain("Too warm");
  });
});

it("GivenAPlaceThatIsntSaved_ThenNoNotesAndNoCall", async () => {
  vi.stubEnv("MEDI_ACCURACY_ENABLED", "true");
  const html = await open({ latitude: "39.5" });
  expect(html).toContain('<section id="forecast-accuracy"');
  expect(section(html)).toBe("");
  expect(calls).not.toContain("/areas/a1/model-notes");
});
