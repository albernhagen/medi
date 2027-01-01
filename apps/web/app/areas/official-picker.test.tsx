import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import type { UnitSystem } from "../../lib/units";
import type { AddPlaceAnswer, AddPlaceInput } from "./add-place";
import type { ZonesResult } from "./areas-map";
import { AreasView } from "./areas-view";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";
import { OfficialPicker } from "./official-picker";
import type { OfficialPlace } from "./official-places";
import { PHONE_QUERY } from "./phone-view";

// The first-area screen's list, filter and map (MEDI-845), pressed on the stand-in for the DOM in
// fake-dom.ts. The base map is replaced by a recorder; e2e/official-places.spec.ts has the real one.

const base = vi.hoisted(() => ({
  onPin: (() => {}) as (id: string) => void,
  onPick: (() => {}) as (point: { latitude: number; longitude: number }) => void,
  pins: [] as { id: string; mark?: string }[],
  drawn: 0,
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));
vi.mock("./base-map", () => ({
  keepBaseMap: () => ({
    attach: (_container: unknown, on: Pick<typeof base, "onPin" | "onPick">) => {
      base.onPin = on.onPin;
      base.onPick = on.onPick;
    },
    setAreas: (_zones: unknown, pins: typeof base.pins) => {
      base.pins = pins;
      base.drawn++;
    },
    setSnow: () => {},
    setPicked: () => {},
    setAvalanches: () => {},
    centre: () => {},
    zoom: () => false,
    detach: () => {},
  }),
}));
const server = vi.hoisted(() => ({
  add: vi.fn<(input: AddPlaceInput) => Promise<AddPlaceAnswer>>(),
  lookedUp: vi.fn(),
}));
vi.mock("./actions", () => ({
  sharedPlacesAction: server.lookedUp,
  lookupPlaceAction: server.lookedUp,
  addPlaceAction: server.add,
  officialNearAction: async () => [],
  addNearbyAction: vi.fn(),
  saveAreaAction: vi.fn(),
}));

const place = (id: string, name: string, more: Partial<OfficialPlace> = {}): OfficialPlace => ({
  id,
  name,
  alsoCalled: [],
  kind: "pass",
  latitude: 37.898,
  longitude: -107.713,
  elevationFeet: 11_018,
  region: "San Juans",
  state: "Colorado",
  ...more,
});
const places = [
  place("red-mountain-pass-co", "Red Mountain Pass"),
  place("molas-pass-co", "Molas Pass", {
    alsoCalled: ["Molas Divide"],
    latitude: 37.7383,
    longitude: -107.698,
    elevationFeet: 10_910,
  }),
  place("alta-ut", "Alta", {
    kind: "ski area",
    latitude: 40.58,
    longitude: -111.63,
    elevationFeet: 9_000,
    region: "Wasatch",
    state: "Utah",
  }),
];
const zones: ZonesResult = { ok: true, zones: [], sources: [] };

let page = {} as FakePage;
const fetch = vi.fn();
const all = (test: (n: FakeNode) => boolean) => page.container.all(test);
const text = () => page.container.textContent;
const tags = (name: string) => all((n) => n.nodeName === name);
const rows = () => tags("li").flatMap((li) => li.all((n) => n.nodeName === "button"));
const row = (name: string) => rows().find((n) => n.textContent.startsWith(name))!;
/** React sets a disclosure's `open` as a property or an attribute, by tag. */
const openStates = () =>
  tags("details")
    .filter((n) => n.attributes.has("open") || n.open)
    .map((n) => n.all((c) => c.nodeName === "h3")[0]!.textContent);
const typeFilter = (value: string) => page.type(tags("input")[0]!, value);
const dialogs = () => tags("dialog");
const nameField = () =>
  (dialogs()[0]!.all((n) => n.nodeName === "input")[0] as unknown as { value: string }).value;

async function open({ phone = false, loading = false, units = "imperial" as UnitSystem } = {}) {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: phone && query === PHONE_QUERY,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  const asked = loading ? new Promise<ZonesResult>(() => {}) : Promise.resolve(zones);
  await act(async () =>
    page.root.render(
      <AccountUnits units={units}>
        <AreasView
          result={{ ok: true, areas: [] }}
          fetchedAt="2026-12-31T16:05:00Z"
          map={<p>the other map</p>}
          picker={<OfficialPicker places={places} zones={asked} />}
        />
      </AccountUnits>,
    ),
  );
}

beforeEach(async () => {
  page = await mountOnFakeDom();
  vi.stubGlobal("fetch", fetch);
  vi.clearAllMocks();
  base.pins = [];
  base.drawn = 0;
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("the first-area screen (MEDI-845)", () => {
  it("GivenNoAreas_ThenTheListByStateAndRange_TheFilter_ThePins_AndOneWayToAnyOtherPlace", async () => {
    await open();
    expect(tags("h2").map((n) => n.textContent)).toEqual(["Where do you ride?"]);
    expect(tags("summary").map((n) => n.textContent)).toEqual(["Colorado 2", "Utah 1"]);
    expect(tags("h4").map((n) => n.textContent)).toEqual(["San Juans", "Wasatch"]);
    expect(rows().map((n) => n.textContent)).toEqual([
      "Molas Pass Pass, 10,910 ft",
      "Red Mountain Pass Pass, 11,018 ft",
      "Alta Ski area, 9,000 ft",
    ]);
    expect(tags("label").map((n) => n.textContent)).toEqual(["Filter by name"]);
    expect(base.pins.map(({ id, mark }) => [id, mark])).toEqual(
      places.map(({ id }) => [id, "place"]),
    );
    const other = tags("a").filter((n) => n.attributes.get("href") === "/areas?place=custom");
    expect(other.map((n) => n.textContent)).toEqual([
      "Somewhere else? Search the whole map or drop a pin",
    ]);
    // One in, one out: the search box and its map are behind that link.
    expect(text()).not.toContain("Find a place");
    expect(text()).not.toContain("the other map");
    // A delete of the last area is still announced here.
    expect(all((n) => n.attributes.get("class") === "area-notice")).toHaveLength(1);
  });

  it("GivenAPhone_ThenTheStatesStartClosed_AndAPressOpensOne", async () => {
    await open({ phone: true });
    expect(openStates()).toEqual([]);
    await page.press(tags("summary")[1]!);
    expect(openStates()).toEqual(["Utah"]);
    await page.press(tags("summary")[1]!);
    expect(openStates()).toEqual([]);
  });

  it("GivenAWiderScreen_ThenEveryStateStartsOpen_AndAPressClosesOne", async () => {
    await open();
    expect(openStates()).toEqual(["Colorado", "Utah"]);
    await page.press(tags("summary")[0]!);
    expect(openStates()).toEqual(["Utah"]);
  });

  it("GivenTheZonesAreLate_ThenTheListIsThereAlready", async () => {
    await open({ loading: true });
    expect(rows()).toHaveLength(3);
    expect(text()).toContain("Loading the map.");
  });
});

describe("the filter", () => {
  it("GivenAnotherNameIsTyped_ThenOnlyItsPlace_Opened_WithNoRequestAndNoNewDrawing", async () => {
    await open({ phone: true });
    const drawn = base.drawn;
    await typeFilter("divide");
    expect(rows().map((n) => n.textContent)).toEqual(["Molas Pass Pass, 10,910 ft"]);
    expect(openStates()).toEqual(["Colorado"]);
    expect(text()).toContain("1 place matches.");
    expect(fetch).not.toHaveBeenCalled();
    expect(server.lookedUp).not.toHaveBeenCalled();
    expect(base.pins).toHaveLength(3);
    expect(base.drawn).toBe(drawn);
    await typeFilter("");
    expect(rows()).toHaveLength(3);
    expect(openStates()).toEqual([]);
    expect(text()).not.toContain("match");
  });

  it("GivenNothingMatches_ThenOneLineSaysSoAndWhatToDo", async () => {
    await open();
    await typeFilter("zzz");
    expect(rows()).toEqual([]);
    expect(text()).toContain('No place on the list matches "zzz".');
  });
});

describe("a press on an official place", () => {
  const save = async () => {
    const [form] = dialogs()[0]!.all((n) => n.nodeName === "form");
    await page.submit(form!);
  };

  it("GivenARow_WhenPressedAndSaved_ThenItsPlaceIdPointAndElevationAreSent_WithNothingLookedUp", async () => {
    server.add.mockResolvedValue({ status: "failed", message: "Refused." });
    await open();
    await page.press(row("Molas Pass"));
    expect(nameField()).toBe("Molas Pass");
    expect(dialogs()[0]!.textContent).toContain("10,910 ft, the place's own elevation");
    expect(dialogs()[0]!.textContent).toContain("Official Medi place");
    expect(dialogs()[0]!.textContent).not.toContain("Forecast for");
    expect(dialogs()[0]!.textContent).not.toContain("Looking up");
    await save();
    expect(server.add).toHaveBeenCalledExactlyOnceWith({
      name: "Molas Pass",
      latitude: 37.7383,
      longitude: -107.698,
      placeId: "molas-pass-co",
      elevations: {
        rows: [
          { label: "Pass", feet: "10910" },
          { label: "1,500 ft above", feet: "12410" },
        ],
        ownFeet: 10_910,
      },
    });
    expect(server.lookedUp).not.toHaveBeenCalled();
    expect(dialogs()[0]!.textContent).toContain("Refused.");
  });

  it("GivenMetric_WhenARowIsPressedAndSaved_ThenMetresShowAndFeetAreSent (MEDI-899)", async () => {
    server.add.mockResolvedValue({ status: "failed", message: "Refused." });
    await open({ units: "metric" });
    expect(row("Molas Pass").textContent).toBe("Molas Pass Pass, 3,325 mPass, 3,325 metres");
    await page.press(row("Molas Pass"));
    const sheet = dialogs()[0]!.textContent;
    expect(sheet).toContain("3,325 m, the place's own elevation");
    expect(sheet).toContain("Also 3,783 m, 457 m higherAlso 3,783 metres, 457 metres higher");
    expect(sheet).not.toMatch(/\d ft/);
    await save();
    expect(server.add.mock.calls[0]![0].elevations).toEqual({
      rows: [
        { label: "Pass", feet: "10910" },
        { label: "457 m above", feet: "12410" },
      ],
      ownFeet: 10_910,
    });
  });

  it("GivenAPinOnTheBaseMap_WhenPressed_ThenItsSheetOpens_AndCancelClosesIt", async () => {
    await open();
    await act(async () => base.onPin("alta-ut"));
    expect(nameField()).toBe("Alta");
    const cancel = dialogs()[0]!.all((n) => n.textContent === "Cancel" && n.nodeName === "button");
    await page.press(cancel[0]!);
    expect(dialogs()).toEqual([]);
  });

  it("GivenThePlainMap_ThenItsPinsOpenTheSheetToo_AndTabPassesThemBy", async () => {
    await open();
    const pins = all((n) => n.attributes.get("class") === "map-area");
    expect(pins.map((n) => n.attributes.get("tabindex") ?? n.attributes.get("tabIndex"))).toEqual(
      places.map(() => "-1"),
    );
    const alta = pins.find((n) =>
      n.attributes.get("aria-label")!.startsWith("Alta, Ski area, 9,000"),
    );
    await page.press(alta!);
    expect(nameField()).toBe("Alta");
  });

  it("GivenAnEmptySpotOnTheMap_WhenPressed_ThenNoCardAndNoLookup", async () => {
    await open();
    await act(async () => base.onPick({ latitude: 39, longitude: -108 }));
    expect(text()).not.toContain("Looking up this place");
    expect(server.lookedUp).not.toHaveBeenCalled();
  });
});
