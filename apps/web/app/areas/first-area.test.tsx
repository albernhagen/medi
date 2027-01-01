import { readFileSync } from "node:fs";
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SEARCH_DELAY_MS } from "../search/places";
import { SAVE_IDLE, type AreasResult } from "./areas";
import { AreasView } from "./areas-view";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";
import { SaveAreaFormView } from "./save-area-form";

// A new user's first area (MEDI-666): the search in the page's body, for a place that isn't on the
// official list or when the list can't be read, and the phone's Save bar on the forecast of a place
// that isn't saved. The list itself is in official-picker.test.tsx (MEDI-845).

const router = vi.hoisted(() => ({ push: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => router,
}));

const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
const none: AreasResult = { ok: true, areas: [] };
const mesa = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.1,
  longitude: -107.6,
  placeName: "",
};
const view = (result: AreasResult, hasMap = true) => (
  <AreasView
    result={result}
    fetchedAt="2026-12-31T16:05:00Z"
    map={<p>the map</p>}
    hasMap={hasMap}
  />
);
const plain = (html: string) => html.split(/<[^>]*>/).join("");

describe("the Areas page with no areas and no official list", () => {
  it("GivenNoAreas_WhenRendered_ThenALabelledSearchComesBeforeTheMap", () => {
    const html = renderToStaticMarkup(view(none));
    const section = /<section class="first-area"[^]*?<\/section>/.exec(html)?.[0] ?? "";
    expect(section).toContain('<h2 id="first-area-heading">Where do you ride?</h2>');
    expect(section).toContain(
      "<p>Search for a pass, peak, ski area or town. Medi saves it and sends its forecast each morning.</p>",
    );
    // The label shows, unlike the header box's, and names this search apart from the header's.
    expect(section).toMatch(/<label for="([^"]+)">Find a place<\/label><input id="\1"/);
    expect(section).toMatch(/<form role="search"[^>]* aria-label="Find a place" action="\/search"/);
    expect(section).toContain("<p>Or press any spot on the map below to save it.</p>");
    expect(html.indexOf("the map</p>")).toBeGreaterThan(html.indexOf(section) + section.length);
    // The map runs across the page: there is no table to sit beside.
    expect(html).not.toContain("areas-columns");
    expect(html).not.toContain("No areas yet");
  });

  it("GivenTheSearchInTheBody_WhenStyled_ThenItLeavesTheHeaderBarsNamedPlace", () => {
    // Keeping it put the section's text and the box in two columns.
    expect(css).toMatch(/\n\.place-search-body \{\s*grid-area: auto;/);
  });

  it("GivenTheFirstAreaScreen_WhenStyled_ThenTheHeadersSearchBoxIsHidden", () => {
    // One place to type (MEDI-723): the logo and Use my location stay.
    expect(css).toMatch(
      /\nbody:has\(\.first-area\) \.shell-bar \.place-search \{\s*display: none;/,
    );
  });

  it("GivenNoMapOnThePage_WhenRendered_ThenItDoesntOfferTheMap", () => {
    const text = plain(renderToStaticMarkup(view(none, false)));
    expect(text).toContain("Where do you ride?");
    expect(text).not.toContain("on the map below");
  });

  it.each([
    ["ItDidntLoad", { ok: false }, "Your areas didn&#x27;t load"],
    [
      "ItIsRateLimited",
      { ok: false, failure: "rate_limited", retryAfterSeconds: 20 },
      "Too many requests",
    ],
    ["ItHasAnArea", { ok: true, areas: [mesa] }, "Mesa Lakes"],
  ] as [string, AreasResult, string][])(
    "GivenAList_When%s_ThenTheFirstAreaScreenNeverShows",
    (_, result, shown) => {
      const html = renderToStaticMarkup(view(result));
      expect(html).toContain(shown);
      expect(html).not.toContain("Where do you ride?");
      expect(html).not.toContain("on the map below");
      expect(html).toContain('class="areas-columns"');
    },
  );
});

describe("the search in the page's body", () => {
  let page = {} as FakePage;
  const all = (test: (n: FakeNode) => boolean) => page.container.all(test);
  const fetch = vi.fn<(url: string) => Promise<Response>>();
  const answers = (body: unknown) =>
    fetch.mockImplementation(async () => new Response(JSON.stringify(body)));
  /** Types in the box and waits out the typing pause. */
  const search = async (text: string) => {
    const input = all((n) => n.nodeName === "input")[0]!;
    input.focus();
    await page.type(input, text);
    await act(async () => vi.advanceTimersByTimeAsync(SEARCH_DELAY_MS));
  };

  beforeEach(async () => {
    page = await mountOnFakeDom();
    vi.useFakeTimers();
    vi.stubGlobal("fetch", fetch);
    vi.clearAllMocks();
    await act(async () => page.root.render(view(none)));
  });
  afterEach(async () => {
    await act(async () => page.root.unmount());
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("GivenPlacesAreFound_WhenOneIsChosen_ThenItsForecastOpens", async () => {
    const place = {
      name: "Red Mountain Pass",
      kind: "pass",
      region: "Colorado, United States",
      latitude: 37.8986,
      longitude: -107.7123,
    };
    answers({ ok: true, places: [place] });
    await search("red mountain");
    // The header box's own route, once the typing stops: never one call per key.
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(["/search/places?q=red+mountain"]);
    const options = all((n) => n.attributes.get("role") === "option");
    expect(options.map((o) => o.textContent)).toEqual([
      "Red Mountain Passpass, Colorado, United States",
    ]);
    await page.press(options[0]!);
    expect(router.push).toHaveBeenCalledExactlyOnceWith(
      "/forecast?latitude=37.8986&longitude=-107.7123&name=Red+Mountain+Pass",
    );
  });

  it("GivenOfficialAndMapResults_WhenTheArrowsAreUsed_ThenTheHighlightCrossesTheGroupsAndEnterOpensIt", async () => {
    const at = { kind: "pass", region: "Colorado, United States", longitude: -107.7 };
    answers({
      ok: true,
      places: [
        { ...at, name: "Molas Pass", latitude: 37.7383, official: true },
        { ...at, name: "Molas Lake", latitude: 37.75, official: false },
      ],
    });
    await search("molas");
    const input = all((n) => n.nodeName === "input")[0]!;
    const highlighted = () =>
      all((n) => n.attributes.get("aria-selected") === "true").map((n) => n.textContent);
    const down = () => page.send("keydown", input, { key: "ArrowDown" });
    await down();
    expect(highlighted()).toEqual(["Molas Passpass, Colorado, United States"]);
    await down();
    expect(highlighted()).toEqual(["Molas Lakepass, Colorado, United States"]);
    // The list scrolls, so each highlighted place is brought into sight.
    expect(page.scrolls.map(({ on }) => on.replace(/^.*-option-/, ""))).toEqual(["0", "1"]);
    await page.submit(all((n) => n.nodeName === "form")[0]!);
    expect(router.push).toHaveBeenCalledExactlyOnceWith(
      "/forecast?latitude=37.75&longitude=-107.7&name=Molas+Lake",
    );
  });

  it("GivenTheRateLimit_WhenSearching_ThenSaysTheHeadersSentence", async () => {
    answers({ ok: false, failure: "rate_limited" });
    await search("red mountain");
    expect(page.container.textContent).toContain(
      "You've searched a lot in the last minute. Wait a minute, then try again.",
    );
  });
});

describe("the phone's Save bar", () => {
  const fields = { name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" };
  const form = (state: Parameters<typeof SaveAreaFormView>[0]["state"]) =>
    renderToStaticMarkup(
      <SaveAreaFormView state={state} action="/x" pending={false} fields={fields} />,
    );
  const start = css.indexOf("@media (max-width: 700px) and (scripting: enabled) {");
  const phone = css.slice(start, css.indexOf("\n}\n", start));

  it("GivenAPlaceThatIsntSaved_WhenRendered_ThenTheBarSubmitsTheSameForm", () => {
    expect(form(SAVE_IDLE)).toContain(
      '<div class="save-bar"><button type="submit">Save this area</button><p>Adds it to Areas and the morning email.</p></div>',
    );
  });

  it("GivenTheAreaIsSavedOrMayBe_WhenRendered_ThenTheBarIsGone", () => {
    expect(form({ status: "saved", name: "Grand Mesa" })).not.toContain("save-bar");
    expect(form({ status: "unconfirmed" })).not.toContain("save-bar");
  });

  it("GivenAPhone_WhenStyled_ThenTheBarSitsAboveTheNavigationAndReplacesTheHeadingsButton", () => {
    expect(css).toMatch(/\n\.save-bar \{\s*display: none;/);
    expect(phone).toMatch(/\.save-area:has\(\.save-bar\) > button \{\s*display: none;/);
    expect(phone).toMatch(
      /\.save-bar \{\s*position: fixed;[^}]*bottom: calc\(65px \+ env\(safe-area-inset-bottom\)\);/,
    );
    // The end of the page scrolls clear of both bars.
    expect(phone).toMatch(
      /body:has\(\.save-bar\) \{\s*padding-bottom: calc\(65px \+ 4\.5rem \+ env/,
    );
  });
});
