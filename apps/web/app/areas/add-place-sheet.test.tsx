import { readFileSync } from "node:fs";
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AddPlaceSheet, type AddPlaceActions } from "./add-place-sheet";
import { PlaceList } from "../forecast/nearby-view";
import type { SharedPlace, SharedPlacesResult } from "./add-place";
import { CREATE_MESSAGES, NAME_MESSAGE } from "./areas";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";
import { SaveAreaForm } from "./save-area-form";

// The three steps, pressed through on the stand-in for the DOM in fake-dom.ts (MEDI-349). The
// server's side of them is in add-place.test.ts and page.test.tsx.

const server = vi.hoisted(() => ({ shared: vi.fn<() => Promise<SharedPlacesResult>>() }));
vi.mock("./actions", () => ({
  sharedPlacesAction: server.shared,
  placesAroundAction: vi.fn(),
  lookupPlaceAction: vi.fn(),
  addPlaceAction: vi.fn(),
}));

const fields = { name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" };
const pass: SharedPlace = {
  id: "p1",
  name: "Red Mountain Pass",
  kind: "pass",
  latitude: 39.201,
  longitude: -107.601,
  elevationFeet: 11_018,
  distanceMiles: 0.31,
};
const around = (name: string, kind: "peak" | "ski area", distanceMiles: number) => ({
  name,
  kind,
  latitude: 39 + distanceMiles / 10,
  longitude: -107,
  elevationFeet: null,
  distanceMiles,
  bearingDegrees: 0,
});

let page = {} as FakePage;
let actions = {} as { [K in keyof AddPlaceActions]: ReturnType<typeof vi.fn<AddPlaceActions[K]>> };
const onClose = vi.fn();
const assign = vi.fn();

const all = (test: (n: FakeNode) => boolean) => page.container.all(test);
const text = () => page.container.textContent;
const buttons = () => all((n) => n.nodeName === "button").map((b) => b.textContent);
const press = async (label: string) => {
  const button = all((n) => n.nodeName === "button" && n.textContent.startsWith(label))[0];
  if (!button) throw new Error(`no ${label} in ${buttons().join(", ")}`);
  // A press on a submit button sends the form, which the stand-in doesn't do by itself.
  const type = (button as unknown as { type?: string }).type ?? button.attributes.get("type");
  if (type === "submit") return page.submit(button.closest("form")!);
  return page.press(button);
};
/** The radio button or checkbox whose label holds `words`. */
const box = (words: string) =>
  all((n) => n.nodeName === "label" && n.textContent.includes(words))[0]!.all(
    (n) => n.nodeName === "input",
  )[0] as FakeNode & { checked: boolean };
const inputs = () =>
  all((n) => n.nodeName === "input").map((n) => (n as unknown as { value: string }).value);
const open = (pickedName?: string) =>
  act(async () =>
    page.root.render(
      <AddPlaceSheet
        fields={{ ...fields, name: pickedName ?? fields.name }}
        picked={pickedName !== undefined}
        onClose={onClose}
        actions={actions}
      />,
    ),
  );

beforeEach(async () => {
  page = await mountOnFakeDom();
  vi.stubGlobal("location", { assign });
  vi.clearAllMocks();
  server.shared.mockResolvedValue({ ok: true, places: [] });
  actions = {
    shared: vi.fn(async () => ({ ok: true, places: [pass] }) as const),
    around: vi.fn(
      async () =>
        ({
          ok: true,
          places: [around("Invented Peak", "peak", 1.4), around("Powder Hill", "ski area", 6.2)],
        }) as const,
    ),
    lookup: vi.fn(
      async () => ({ ok: true, place: { name: "Grand Mesa", elevationFeet: 10_500 } }) as const,
    ),
    add: vi.fn(async () => ({ status: "failed", message: "Refused." }) as const),
  };
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("step 1, the place", () => {
  it("GivenASharedPlaceWithinAMile_ThenItComesFirstPreselectedAndANewPlaceIsSecond", async () => {
    await open();
    expect(actions.shared).toHaveBeenCalledExactlyOnceWith(39.2, -107.6);
    expect(text()).toContain("Already on Medi");
    const labels = all((n) => n.nodeName === "label").map((n) => n.textContent);
    expect(labels).toEqual([
      "Use this placeRed Mountain Pass, pass, 11,018 ft, 0.3 mi away",
      "Save as a new place",
    ]);
    expect(box("Use this place").checked).toBe(true);
    // The name field belongs to the second choice.
    await page.press(box("Save as a new place"));
    expect(box("Save as a new place").checked).toBe(true);
    expect(inputs()).toContain("Grand Mesa");
  });

  it("GivenNoSharedPlaceNearby_ThenOnlyTheNameFieldShows", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [] });
    await open();
    expect(inputs()).toEqual(["Grand Mesa"]);
    expect(text()).not.toContain("Already on Medi");
    expect(buttons()).toEqual(["Back", "Skip", "Next"]);
  });

  it("GivenABlankName_WhenNextIsPressed_ThenSaysWhyAndStays", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [] });
    await open();
    await page.type(all((n) => n.nodeName === "input")[0]!, " ");
    await press("Next");
    expect(text()).toContain(NAME_MESSAGE);
    expect(text()).toContain("step 1 of 3");
    await press("Skip");
    expect(text()).toContain("step 2 of 3");
  });

  it("GivenTheCheckIsStillRunning_WhenSkipped_ThenALateAnswerDoesntChangeWhatIsSaved", async () => {
    let answer: (result: { ok: true; places: SharedPlace[] }) => void = () => {};
    actions.shared.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    await open();
    expect(text()).toContain("Checking for places already saved near here.");
    await press("Skip");
    await act(async () => answer({ ok: true, places: [pass] }));
    await press("Save");
    expect(actions.add).toHaveBeenCalledWith(
      expect.objectContaining({ name: "Grand Mesa", placeId: null }),
    );
  });

  it("GivenBackOrEscape_ThenTheSheetClosesAndNothingIsSaved", async () => {
    await open();
    expect(all((n) => n.nodeName === "dialog")[0]!.open).toBe(true);
    await press("Back");
    expect(onClose).toHaveBeenCalledOnce();
    expect(actions.add).not.toHaveBeenCalled();
  });
});

describe("step 1 for a place picked by name (MEDI-488)", () => {
  const road = { ...pass, name: "US 160", latitude: 39.2, longitude: -107.6, distanceMiles: 0 };

  it.each(["Next", "Skip"])(
    "GivenTheSharedPlaceThereHasARoadsName_When %s IsPressed_ThenTheAreaKeepsThePickedName",
    async (button) => {
      actions.shared.mockResolvedValue({ ok: true, places: [road] });
      await open("Wolf Creek Pass");
      expect(box("Save as a new place").checked).toBe(true);
      expect(inputs()).toContain("Wolf Creek Pass");
      await press(button);
      await press("Save");
      expect(actions.add).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ name: "Wolf Creek Pass", placeId: null }),
      );
    },
  );

  it.each([
    [
      "Save this area",
      <SaveAreaForm action={vi.fn()} fields={{ ...fields, name: "Wolf Creek Pass" }} picked />,
    ],
    [
      "Save",
      <PlaceList
        rows={[
          { name: "Wolf Creek Pass", about: "", latitude: 39.2, longitude: -107.6, saved: false },
        ]}
        save={vi.fn()}
      />,
    ],
  ])("GivenThe %s Button_WhenPressed_ThenItsSheetKeepsThePickedName", async (button, shown) => {
    server.shared.mockResolvedValue({ ok: true, places: [road] });
    await act(async () => page.root.render(shown));
    await press(button);
    expect(box("Save as a new place").checked).toBe(true);
    expect(inputs()).toContain("Wolf Creek Pass");
  });

  it("GivenASharedPlaceOfTheSameName_ThenItIsPreselectedThoughAnotherIsNearer", async () => {
    const same = { ...pass, id: "p2", name: "wolf creek pass", distanceMiles: 0.4 };
    actions.shared.mockResolvedValue({ ok: true, places: [road, same] });
    await open("Wolf Creek Pass");
    expect(box("wolf creek pass").checked).toBe(true);
    await press("Next");
    await press("Save");
    expect(actions.add).toHaveBeenCalledWith(expect.objectContaining({ placeId: "p2" }));
  });

  it("GivenTheRoadNamedPlaceIsChosen_ThenItIsUsed", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [road] });
    await open("Wolf Creek Pass");
    await page.press(box("US 160"));
    await press("Next");
    await press("Save");
    expect(actions.add).toHaveBeenCalledWith(
      expect.objectContaining({ name: "US 160", placeId: "p1" }),
    );
  });

  it("GivenTheNameField_ThenSaysTheNameIsTheUsersOwn", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [] });
    await open("Wolf Creek Pass");
    expect(text()).toContain("Only you see this name.");
    expect(text()).not.toContain("Everyone who uses Medi can see a new place's name.");
  });
});

describe("step 2, nearby places", () => {
  it("GivenItOpens_ThenSkiAreasComeFirstEachWithACheckboxAskedForRoundTheChosenPlace", async () => {
    await open();
    await press("Next");
    expect(actions.around).toHaveBeenCalledExactlyOnceWith(pass.latitude, pass.longitude);
    expect(all((n) => n.nodeName === "label").map((n) => n.textContent)).toEqual([
      "Powder Hill, ski area, 6.2 mi away",
      "Invented Peak, peak, 1.4 mi away",
    ]);
    expect(box("Powder Hill").checked).toBe(false);
    expect(buttons()).toEqual(["Back", "Skip", "Next", "Save"]);
  });

  it("GivenOneIsTicked_WhenSavedFromThisStep_ThenItGoesWithThePlaceAndNoElevations", async () => {
    await open();
    await press("Next");
    await page.press(box("Powder Hill"));
    await press("Save");
    expect(actions.add).toHaveBeenCalledExactlyOnceWith({
      name: "Red Mountain Pass",
      latitude: pass.latitude,
      longitude: pass.longitude,
      placeId: "p1",
      elevations: null,
      nearby: [{ name: "Powder Hill", kind: "ski area", latitude: 39.62, longitude: -107 }],
    });
  });

  it("GivenOneIsTicked_WhenTheStepIsSkipped_ThenItIsntSaved", async () => {
    await open();
    await press("Next");
    await page.press(box("Powder Hill"));
    await press("Skip");
    await press("Save");
    expect(actions.add).toHaveBeenCalledWith(expect.objectContaining({ nearby: [] }));
  });
});

describe("step 3, elevations", () => {
  const toStep3 = async () => {
    await open();
    await press("Next");
    await press("Next");
  };

  it("GivenItOpens_ThenThePlacesOwnFeetAreFixedWithASuggestionAndTheNote", async () => {
    await toStep3();
    expect(actions.lookup).not.toHaveBeenCalled();
    expect(all((n) => n.nodeName === "output").map((n) => n.textContent)).toEqual(["11,018 ft"]);
    expect(inputs()).toEqual(["Pass", "1,500 ft above", "12518"]);
    expect(text()).toContain(
      "Temperature and the rain or snow line change with height. Water and wind are the same at each.",
    );
  });

  it("GivenThreeElevations_ThenNoMoreCanBeAdded", async () => {
    await toStep3();
    await press("Add an elevation");
    expect(all((n) => n.nodeName === "fieldset")).toHaveLength(3);
    expect(buttons()).not.toContain("Add an elevation");
  });

  it("GivenAnEditedElevation_WhenSaved_ThenTheRowsGoWithIt", async () => {
    await toStep3();
    await page.type(all((n) => n.nodeName === "input")[2]!, "12000");
    await press("Save");
    expect(actions.add.mock.calls[0]![0].elevations).toEqual({
      ownFeet: 11_018,
      rows: [
        { label: "Pass", feet: "11018" },
        { label: "1,500 ft above", feet: "12000" },
      ],
    });
  });

  it("GivenThePlaceIsChangedAfterwards_WhenSavedFromStep2_ThenItsUnseenElevationsArentSaved", async () => {
    await toStep3();
    await press("Back");
    await press("Back");
    await page.press(box("Save as a new place"));
    await press("Next");
    await press("Save");
    expect(actions.add).toHaveBeenCalledWith(
      expect.objectContaining({ name: "Grand Mesa", placeId: null, elevations: null }),
    );
  });

  it("GivenSkipAndSave_ThenOnlyThePlacesOwnElevationIsFollowed", async () => {
    await toStep3();
    await press("Skip and save");
    expect(actions.add.mock.calls[0]![0].elevations).toBeNull();
  });

  it("GivenANewPlace_ThenItsElevationIsLookedUp", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [] });
    await toStep3();
    expect(actions.lookup).toHaveBeenCalledExactlyOnceWith(39.2, -107.6);
    expect(inputs()).toEqual(["Place", "1,500 ft above", "12000"]);
  });
});

describe("when data doesn't load", () => {
  it("GivenEveryStepFails_ThenEachSaysSoAndThePlaceCanStillBeSaved", async () => {
    actions.shared.mockRejectedValue(new Error("offline"));
    actions.around.mockResolvedValue({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
    actions.lookup.mockResolvedValue({ ok: false, failure: "unavailable" });
    await open();
    expect(text()).toContain("Medi couldn't check for places already saved near here.");
    expect(inputs()).toEqual(["Grand Mesa"]);
    await press("Skip");
    expect(text()).toContain("Try again in 40 seconds. The nearby places didn't load.");
    await press("Skip");
    expect(text()).toContain("This place's elevation didn't load.");
    await press("Save");
    expect(actions.add).toHaveBeenCalledWith({
      name: "Grand Mesa",
      latitude: 39.2,
      longitude: -107.6,
      placeId: null,
      elevations: null,
      nearby: [],
    });
  });
});

describe("after Save", () => {
  const saveNow = async () => {
    await open();
    await press("Next");
    await press("Save");
  };

  it("GivenARefusal_ThenSaysWhyAndCanBeTriedAgain", async () => {
    await saveNow();
    expect(text()).toContain("Refused.");
    expect(buttons()).toContain("Save");
  });

  it("GivenSomeNearbyPlacesWerentSaved_ThenNamesThemAndLeadsToTheForecastOnly", async () => {
    actions.add.mockResolvedValue({
      status: "partly",
      name: "Red Mountain Pass",
      href: "/forecast?area=a1",
      unsaved: [{ name: "Powder Hill", message: "25 areas." }],
    });
    await saveNow();
    expect(text()).toContain("Saved Red Mountain Pass.");
    expect(text()).toContain("Powder Hill: 25 areas.");
    expect(buttons()).toEqual([]);
    const [link] = all((n) => n.nodeName === "a");
    expect(link!.attributes.get("href")).toBe("/forecast?area=a1");
  });

  it("GivenNoClearAnswer_ThenOffersTheAreasPageAndNoSecondSave", async () => {
    actions.add.mockRejectedValue(new Error("offline"));
    await saveNow();
    expect(text()).toContain(CREATE_MESSAGES.unavailable);
    expect(buttons()).toEqual([]);
    expect(all((n) => n.nodeName === "a")[0]!.attributes.get("href")).toBe("/areas");
  });
});

describe("the forecast page's Save this area", () => {
  it("GivenItIsPressed_ThenTheSheetOpensInPlaceOfTheOneStepSave", async () => {
    const action = vi.fn(async () => ({ status: "idle" }) as const);
    await act(async () => page.root.render(<SaveAreaForm action={action} fields={fields} />));
    await press("Save this area");
    expect(action).not.toHaveBeenCalled();
    expect(server.shared).toHaveBeenCalledExactlyOnceWith(39.2, -107.6);
    expect(text()).toContain("Add a place, step 1 of 3");
    await press("Back");
    expect(all((n) => n.nodeName === "dialog")).toEqual([]);
  });
});

describe("the sheet at 360 px", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  it("GivenLongNames_WhenStyled_ThenTheyWrapAndTheButtonsWrapInsteadOfScrolling", () => {
    expect(css).toMatch(/\.place-sheet \{[^}]*max-width: 100%;[^}]*overflow-wrap: anywhere;/);
    expect(css).toMatch(/\.place-sheet-actions \{[^}]*flex-wrap: wrap;/);
    expect(css).toMatch(/\.place-sheet-line \{[^}]*min-width: 0;/);
  });
});
