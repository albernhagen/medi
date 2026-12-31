import { act, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Coordinates } from "../../lib/coordinates";
import type { ApiArea, SaveAreaState } from "./areas";
import { MAP_ID, initialView, project, viewBox } from "./areas-map";
import { AreasMap } from "./areas-map-view";
import { AreasView } from "./areas-view";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";

// Runs the effects and presses that tie the map's pins to the table's rows (MEDI-322). The
// browser tests press nothing, so React mounts the real page view on the stand-in for the DOM in
// fake-dom.ts.
// The base map is replaced by a recorder; its own test is base-map-drawing.test.ts.

const base = vi.hoisted(() => ({
  centred: [] as unknown[],
  onPin: (() => {}) as (id: string) => void,
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: () => {} }) }));

vi.mock("./base-map", () => ({
  keepBaseMap: () => ({
    attach: (_container: unknown, on: { onPin: (id: string) => void }) => (base.onPin = on.onPin),
    setAreas: () => {},
    setPicked: () => {},
    centre: (point: unknown) => base.centred.push(point),
    zoom: () => false,
    detach: () => {},
  }),
}));

const area = (id: string, name: string, at: Coordinates): ApiArea => ({
  id,
  name,
  ...at,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});
const MESA = { latitude: 39.05, longitude: -108.06 };
const ROGERS = { latitude: 51.3, longitude: -117.5 };
const areas = [area("a1", "Mesa Lakes", MESA), area("a2", "Rogers Pass", ROGERS)];

const page = (saved: readonly ApiArea[]): ReactNode => (
  <AreasView
    result={{ ok: true, areas: [...saved] }}
    glances={{}}
    fetchedAt="2026-12-30T16:05:00Z"
    map={
      <AreasMap
        pins={saved.map(({ id, name, latitude, longitude }) => ({ id, name, latitude, longitude }))}
        zones={{ ok: false }}
        lookup={async () => ({ ok: false, failure: "unavailable" })}
        save={async (state: SaveAreaState) => state}
      />
    }
  />
);

let { container, root, scrolls, press } = {} as FakePage;

const find = (what: string, test: (node: FakeNode) => boolean): FakeNode => {
  const [found] = container.all(test);
  if (!found) throw new Error(`no ${what} on the page`);
  return found;
};
const row = (name: string) =>
  find(`row for ${name}`, (n) => n.nodeName === "tr" && n.textContent.startsWith(name));
const inRow = (name: string, tag: string) => row(name).all((n) => n.nodeName === tag)[0]!;
const pin = (name: string) =>
  find(`pin for ${name}`, (n) => n.attributes.get("aria-label") === `${name}: mark its row`);
const NAMES = areas.map((a) => a.name);
/** The areas marked now, in the table and on the plain map. */
const marked = () => ({
  rows: NAMES.filter((name) => row(name).attributes.get("aria-current") === "true"),
  pins: NAMES.filter((name) => pin(name).attributes.get("aria-pressed") === "true"),
});
const shownView = () => find("plain map", (n) => n.nodeName === "svg").attributes.get("viewBox");
const centredOn = (at: Coordinates) => viewBox({ ...initialView(areas), ...project(at) });

beforeEach(async () => {
  base.centred = [];
  ({ container, root, scrolls, press } = await mountOnFakeDom());
  await act(async () => root.render(page(areas)));
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

describe("the Areas map and table together (MEDI-322)", () => {
  it("GivenThePageOpens_WhenNothingIsChosen_ThenNothingIsMarkedAndNothingMoves", () => {
    expect(marked()).toEqual({ rows: [], pins: [] });
    expect(shownView()).toBe(viewBox(initialView(areas)));
    expect(base.centred).toEqual([]);
    expect(scrolls).toEqual([]);
  });

  it("GivenARowIsPressed_ThenItsPinIsMarkedAndBothMapsCentreOnItWithoutScrolling", async () => {
    await press(inRow("Rogers Pass", "td"));
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(shownView()).toBe(centredOn(ROGERS));
    expect(scrolls).toEqual([]);
  });

  it("GivenTheSameRowIsPressedAgain_ThenTheMapCentresAgain", async () => {
    await press(inRow("Rogers Pass", "td"));
    await press(inRow("Rogers Pass", "td"));
    expect(base.centred).toHaveLength(2);
  });

  it("GivenARowsLinkIsPressed_ThenTheRowIsNotChosen", async () => {
    await press(inRow("Rogers Pass", "a"));
    expect(marked()).toEqual({ rows: [], pins: [] });
    expect(base.centred).toEqual([]);
  });

  it.each([
    ["the plain map", () => press(pin("Rogers Pass"))],
    ["the base map", () => act(async () => base.onPin("a2"))],
  ])("GivenAPinIsPressedOn %s_ThenItsRowIsMarkedAndScrolledToAndTheMapStays", async (_map, go) => {
    await go();
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(scrolls).toEqual([
      { on: row("Rogers Pass").textContent, options: { block: "center", behavior: "smooth" } },
    ]);
    expect(base.centred).toEqual([]);
    expect(shownView()).toBe(viewBox(initialView(areas)));
  });

  it("GivenShowOnMapIsPressed_ThenTheMapCentresOnTheAreaAndScrollsIntoView", async () => {
    await press(inRow("Rogers Pass", "button"));
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(scrolls).toEqual([{ on: MAP_ID, options: { block: "nearest" } }]);
  });

  it("GivenAChosenRow_WhenTheListReloadsAfterASave_ThenTheMapStaysWhereItIs", async () => {
    await press(inRow("Rogers Pass", "td"));
    await act(async () => root.render(page([...areas, area("a3", "Alta", MESA)])));
    expect(row("Alta")).toBeDefined();
    expect(base.centred).toHaveLength(1);
    expect(marked().rows).toEqual(["Rogers Pass"]);
  });
});
