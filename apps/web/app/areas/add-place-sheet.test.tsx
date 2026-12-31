import { readFileSync } from "node:fs";
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AddPlaceSheet, type AddPlaceActions } from "./add-place-sheet";
import { PlaceList } from "../forecast/nearby-view";
import type { NearbyPlace } from "../forecast/nearby";
import {
  NAME_NOT_SAVED,
  NEARBY_UNCONFIRMED,
  type AddNearbyAnswer,
  type SharedPlace,
  type SharedPlacesResult,
} from "./add-place";
import { CREATE_MESSAGES, NAME_MESSAGE } from "./areas";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";
import { SaveAreaForm } from "./save-area-form";

// The one Save screen (MEDI-349, MEDI-664), pressed on the stand-in for the DOM in fake-dom.ts. The
// server's side of it is in add-place.test.ts and page.test.tsx.

const server = vi.hoisted(() => ({ shared: vi.fn<() => Promise<SharedPlacesResult>>() }));
vi.mock("./actions", () => ({
  sharedPlacesAction: server.shared,
  lookupPlaceAction: async () => ({ ok: false, failure: "unavailable" }),
  addPlaceAction: vi.fn(),
  placesAroundAction: vi.fn(),
  addNearbyAction: vi.fn(),
}));

const fields = { name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" };
/** A shared place 0.31 mile from the point: far enough to ask about. */
const pass: SharedPlace = {
  id: "p1",
  name: "Red Mountain Pass",
  kind: "pass",
  latitude: 39.201,
  longitude: -107.601,
  elevationFeet: 11_018,
  distanceMiles: 0.31,
};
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
/** A dialog's cancel event doesn't bubble, so React listens on the dialog itself. */
const escape = async () => {
  const [dialog] = all((n) => n.nodeName === "dialog");
  const cancel = { type: "cancel", target: dialog, preventDefault: vi.fn() };
  await act(async () =>
    dialog!.listeners.filter((l) => l.type === "cancel").forEach((l) => l.listener(cancel)),
  );
  expect(cancel.preventDefault).toHaveBeenCalled();
};
/** The radio button or checkbox whose label holds `words`. */
const box = (words: string) =>
  all((n) => n.nodeName === "label" && n.textContent.includes(words))[0]!.all(
    (n) => n.nodeName === "input",
  )[0] as FakeNode & { checked: boolean };
const labels = () => all((n) => n.nodeName === "label").map((n) => n.textContent);
const nameField = () => all((n) => n.nodeName === "input")[0] as FakeNode & { value: string };
/** What the last press on Save area sent. */
const sent = () => actions.add.mock.calls.at(-1)![0];
const noneNearby = () => actions.shared.mockResolvedValue({ ok: true, places: [] });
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
    lookup: vi.fn(
      async () => ({ ok: true, place: { name: "Grand Mesa", elevationFeet: 10_500 } }) as const,
    ),
    add: vi.fn(async () => ({ status: "failed", message: "Refused." }) as const),
    around: vi.fn(async () => ({ ok: true, places: [] }) as const),
    addNearby: vi.fn(async () => ({ status: "added" }) as const),
  };
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("the screen", () => {
  it("GivenItOpens_ThenOneHeadingANameFieldAndTwoButtonsWithNoWordOfSteps", async () => {
    await open();
    expect(all((n) => n.nodeName === "h2").map((n) => n.textContent)).toEqual(["Save this area"]);
    expect(buttons()).toEqual(["Cancel", "Save area"]);
    expect(text()).toContain("Only you see this name.");
    expect(text()).not.toMatch(
      /\b(back|skip|next|steps?)\b|already on medi|use this place|new place/i,
    );
  });

  it("GivenEveryRefusal_ThenNoneSendsTheUserToAStep", () => {
    for (const message of Object.values(CREATE_MESSAGES)) {
      expect(message).not.toMatch(/\b(go back|skip|next|steps?)\b/i);
    }
  });

  it.each(["Cancel", "Escape"])("Given %s_ThenTheSheetClosesAndNothingIsSaved", async (way) => {
    await open();
    const [dialog] = all((n) => n.nodeName === "dialog");
    expect(dialog!.open).toBe(true);
    if (way === "Cancel") await press("Cancel");
    else await escape();
    expect(onClose).toHaveBeenCalledOnce();
    expect(actions.add).not.toHaveBeenCalled();
  });

  it("GivenABlankName_WhenSaved_ThenSaysWhyAndSavesNothing", async () => {
    await open();
    await page.type(nameField(), " ");
    await press("Save area");
    expect(text()).toContain(NAME_MESSAGE);
    expect(actions.add).not.toHaveBeenCalled();
    expect(
      (page.container.ownerDocument as unknown as { activeElement: FakeNode }).activeElement,
    ).toBe(nameField());
    await page.type(nameField(), "Mesa");
    expect(text()).not.toContain(NAME_MESSAGE);
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Mesa" });
  });
});

describe("a point pressed on a map", () => {
  it("GivenASharedPlace0Point3MileAway_ThenAsksWhichWithEachElevationAndThePlaceChosen", async () => {
    await open();
    expect(actions.shared).toHaveBeenCalledExactlyOnceWith(39.2, -107.6);
    expect(actions.lookup).toHaveBeenCalledExactlyOnceWith(39.2, -107.6);
    expect(text()).toContain("Forecast for");
    expect(labels().slice(1, 3)).toEqual([
      "Red Mountain Pass, 11,018 ft0.3 mi from your pin. Best when you mean the pass itself.",
      "Your pin, 10,500 ftBest when the spot sits higher or lower than the pass.",
    ]);
    expect(box("Red Mountain Pass").checked).toBe(true);
    expect(box("Your pin").checked).toBe(false);
    expect(nameField().value).toBe("Red Mountain Pass");
    await press("Save area");
    expect(actions.add).toHaveBeenCalledExactlyOnceWith({
      name: "Red Mountain Pass",
      latitude: pass.latitude,
      longitude: pass.longitude,
      placeId: "p1",
      elevations: {
        ownFeet: 11_018,
        rows: [
          { label: "Pass", feet: "11018" },
          { label: "1,500 ft above", feet: "12518" },
        ],
      },
    });
  });

  it("GivenThePinIsChosen_WhenSaved_ThenThePinsPointNameAndElevationsAreSaved", async () => {
    await open();
    await page.press(box("Your pin"));
    expect(box("Your pin").checked).toBe(true);
    expect(nameField().value).toBe("Grand Mesa");
    expect(text()).toContain("10,500 ft, the place's own elevation");
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Grand Mesa", latitude: 39.2, longitude: -107.6 });
    expect(sent().placeId).toBeNull();
    expect(sent().elevations?.rows.map((row) => row.feet)).toEqual(["10500", "12000"]);
  });

  it("GivenATypedName_WhenTheChoiceChanges_ThenTheNameStaysAndIsSentWithThePlace", async () => {
    await open();
    await page.type(nameField(), "Dawn patrol");
    await page.press(box("Your pin"));
    await page.press(box("Red Mountain Pass"));
    expect(nameField().value).toBe("Dawn patrol");
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Dawn patrol", placeId: "p1" });
  });

  it("GivenThePinsElevationDoesntLoad_ThenTheChoicesShowAndThePinIsSavedAtItsOwn", async () => {
    actions.lookup.mockResolvedValue({ ok: false, failure: "unavailable" });
    await open();
    await page.press(box("Your pin"));
    expect(labels().at(-1)).toMatch(/^Your pinBest when/);
    expect(text()).not.toContain("Elevations to forecast");
    await press("Save area");
    expect(sent()).toMatchObject({ placeId: null, elevations: null });
  });

  it("GivenASharedPlaceWithin0Point1Mile_ThenItIsUsedWithoutAskingOrALookup", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [{ ...pass, distanceMiles: 0.09 }] });
    await open();
    expect(text()).not.toContain("Forecast for");
    expect(actions.lookup).not.toHaveBeenCalled();
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Red Mountain Pass", placeId: "p1" });
  });

  it("GivenNoSharedPlace_ThenANewPlaceIsSavedWithoutAsking", async () => {
    noneNearby();
    await open();
    expect(text()).not.toContain("Forecast for");
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Grand Mesa", latitude: 39.2, placeId: null });
  });
});

describe("the lookup's long names (MEDI-723)", () => {
  const address = "Red Mountain Pass, San Juan County, Colorado, United States";

  it("GivenASharedPlaceNamedByItsAddress_ThenTheFieldChoiceAndSaveUseTheShortName", async () => {
    actions.shared.mockResolvedValue({ ok: true, places: [{ ...pass, name: address }] });
    await open();
    expect(nameField().value).toBe("Red Mountain Pass");
    expect(labels()[1]).toMatch(/^Red Mountain Pass, 11,018 ft0\.3 mi from your pin\./);
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Red Mountain Pass", placeId: "p1" });
  });

  it("GivenAMapCardsPointNamedByItsAddress_ThenTheFieldAndSaveUseTheShortName", async () => {
    noneNearby();
    await act(async () =>
      page.root.render(
        <AddPlaceSheet fields={{ ...fields, name: address }} onClose={onClose} actions={actions} />,
      ),
    );
    expect(nameField().value).toBe("Red Mountain Pass");
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Red Mountain Pass", placeId: null });
  });

  it("GivenAPlaceNamedByItsCoordinates_ThenTheNameStaysWhole", async () => {
    const point = "39.2010, -107.6010";
    actions.shared.mockResolvedValue({ ok: true, places: [{ ...pass, name: point }] });
    await open();
    expect(nameField().value).toBe(point);
    expect(labels()[1]).toMatch(/^39\.2010, -107\.6010, 11,018 ft/);
  });

  it("GivenANameFromTheLinkOrTypedWithAComma_ThenItIsNeverShortened", async () => {
    await open("Vail, East Chutes");
    expect(nameField().value).toBe("Vail, East Chutes");
    await page.type(nameField(), "Home, back side");
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Home, back side" });
  });
});

describe("a place picked by name (MEDI-488)", () => {
  const road = { ...pass, name: "US 160", latitude: 39.2, longitude: -107.6, distanceMiles: 0 };
  const same = { ...pass, id: "p2", name: "wolf creek pass", distanceMiles: 0.4 };

  it.each([
    ["a road's place at its point", [road], "p1"],
    ["the same name, though another is nearer", [road, same], "p2"],
    ["another name 0.31 mile away", [pass], null],
    ["nothing near", [], null],
  ])("Given %s_ThenNothingIsAskedAndThePickedNameIsKept", async (_name, places, placeId) => {
    actions.shared.mockResolvedValue({ ok: true, places });
    await open("Wolf Creek Pass");
    expect(text()).not.toContain("Forecast for");
    expect(nameField().value).toBe("Wolf Creek Pass");
    await press("Save area");
    expect(sent()).toMatchObject({ name: "Wolf Creek Pass", placeId });
  });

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
  ])("GivenThe %s Button_WhenPressed_ThenItsSheetDoesntAsk", async (button, shown) => {
    server.shared.mockResolvedValue({ ok: true, places: [pass] });
    await act(async () => page.root.render(shown));
    await press(button);
    const [dialog] = all((n) => n.nodeName === "dialog");
    expect(dialog!.textContent).toContain("Save this area");
    expect(dialog!.textContent).not.toContain("Forecast for");
    expect(
      dialog!
        .all((n) => n.nodeName === "input")
        .map((n) => (n as FakeNode & { value: string }).value),
    ).toContain("Wolf Creek Pass");
  });
});

describe("elevations", () => {
  it("GivenThePlacesElevation_ThenItIsFixedWithATickedHigherOne", async () => {
    noneNearby();
    await open();
    expect(text()).toContain("10,500 ft, the place's own elevation");
    expect(box("Also 12,000 ft, 1,500 ft higher").checked).toBe(true);
    expect(text()).toContain("Change these any time on the area's page.");
  });

  it("GivenTheHigherOneIsUnticked_WhenSaved_ThenOnlyThePlacesOwnIsFollowed", async () => {
    await open();
    await page.press(box("1,500 ft higher"));
    expect(box("1,500 ft higher").checked).toBe(false);
    await press("Save area");
    expect(sent()).toMatchObject({ placeId: "p1", elevations: null });
  });

  it("GivenTheHigherOneWouldBeOutOfRange_ThenOnlyThePlacesOwnShowsAndIsSaved", async () => {
    noneNearby();
    actions.lookup.mockResolvedValue({
      ok: true,
      place: { name: "Denali", elevationFeet: 20_310 },
    });
    await open();
    expect(text()).toContain("20,310 ft, the place's own elevation");
    expect(text()).not.toContain("1,500 ft higher");
    await press("Save area");
    expect(sent().elevations).toBeNull();
  });
});

describe("when data is late or doesn't load", () => {
  const fallback = {
    name: "Grand Mesa",
    latitude: 39.2,
    longitude: -107.6,
    placeId: null,
    elevations: null,
  };

  it("GivenTheSharedPlaceCheckIsRunning_WhenSaved_ThenTheFallbackIsSavedAndALateAnswerChangesNothing", async () => {
    let shared: (result: SharedPlacesResult) => void = () => {};
    let added: (result: { status: "failed"; message: string }) => void = () => {};
    actions.shared.mockReturnValue(new Promise((resolve) => (shared = resolve)));
    actions.add.mockReturnValue(new Promise((resolve) => (added = resolve)));
    await open();
    expect(nameField().value).toBe("Grand Mesa");
    expect(text()).toContain("You can save without waiting.");
    await press("Save area");
    expect(actions.add).toHaveBeenCalledExactlyOnceWith(fallback);
    await act(async () => shared({ ok: true, places: [pass] }));
    expect(text()).toContain("Saving…");
    expect(text()).not.toContain("Forecast for");
    expect(actions.lookup).not.toHaveBeenCalled();
    // A refusal gives the screen back, now with the choice.
    await act(async () => added({ status: "failed", message: "Refused." }));
    expect(text()).toContain("Refused.");
    expect(text()).toContain("Forecast for");
  });

  it("GivenTheElevationIsStillLoading_WhenSaved_ThenThePlaceIsSavedAtItsOwnElevation", async () => {
    noneNearby();
    actions.lookup.mockReturnValue(new Promise(() => {}));
    await open();
    expect(text()).not.toContain("Elevations to forecast");
    await press("Save area");
    expect(sent()).toEqual(fallback);
  });

  it("GivenBothLookupsFail_ThenNoErrorShowsAndThePlaceCanStillBeSaved", async () => {
    actions.shared.mockRejectedValue(new Error("offline"));
    actions.lookup.mockResolvedValue({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
    await open();
    expect(all((n) => n.attributes.get("role") === "alert")).toEqual([]);
    expect(text()).not.toContain("You can save without waiting.");
    expect(text()).not.toContain("Elevations to forecast");
    await press("Save area");
    expect(sent()).toEqual(fallback);
  });
});

describe("after Save area", () => {
  const saveNow = async () => {
    await open();
    await press("Save area");
  };

  it("GivenARefusal_ThenSaysWhyAndKeepsTheScreen", async () => {
    await open();
    await page.type(nameField(), "Dawn patrol");
    await press("Save area");
    // Beside the buttons, so it is in view however far the fields scroll.
    const [refusal] = all((n) => n.attributes.get("role") === "alert");
    expect(refusal!.textContent).toBe("Refused.");
    expect(refusal!.closest(".place-sheet-actions")).not.toBeNull();
    expect(nameField().value).toBe("Dawn patrol");
    expect(buttons()).toEqual(["Cancel", "Save area"]);
  });

  it("GivenNoClearAnswer_ThenOffersTheAreasPageAndNoSecondSave", async () => {
    actions.add.mockRejectedValue(new Error("offline"));
    await saveNow();
    expect(text()).toContain(CREATE_MESSAGES.unavailable);
    expect(buttons()).toEqual([]);
    expect(all((n) => n.nodeName === "a")[0]!.attributes.get("href")).toBe("/areas");
  });
});

describe("once the area is saved (MEDI-665)", () => {
  const saved = {
    status: "saved",
    name: "Dawn patrol",
    href: "/forecast?area=a1",
    latitude: 39.201,
    longitude: -107.601,
    unsavedName: null,
  } as const;
  const near = (name: string, change: Partial<NearbyPlace> = {}): NearbyPlace => ({
    name,
    kind: "peak",
    latitude: 39.21,
    longitude: -107.6,
    elevationFeet: 12_493,
    distanceMiles: 0.94,
    bearingDegrees: 0,
    ...change,
  });
  const trico = near("Trico Peak");
  const ski = near("Powder Hill", { kind: "ski area", elevationFeet: null, distanceMiles: 4 });
  const row = (name: string) =>
    all((n) => n.nodeName === "li" && n.textContent.startsWith(name))[0]!;
  const rowButton = (name: string) => row(name).all((n) => n.nodeName === "button")[0]!;
  const waits = (name: string) => rowButton(name).attributes.get("aria-disabled") === "true";
  const add = (name: string) => page.press(rowButton(name));
  const saveNow = async (places: NearbyPlace[] = [trico, ski]) => {
    actions.add.mockResolvedValue(saved);
    actions.around.mockResolvedValue({ ok: true, places });
    await open();
    await press("Save area");
  };
  /** An Add whose answer the test sends. */
  const held = () => {
    let answer: (result: AddNearbyAnswer) => void = () => {};
    actions.addNearby.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    return (result: AddNearbyAnswer) => act(async () => answer(result));
  };

  it("GivenNoNearbyPlace_ThenTheSheetStaysOpenWithTheConfirmationAndDoneOnly", async () => {
    await saveNow([]);
    const [dialog] = all((n) => n.nodeName === "dialog");
    expect(dialog!.open).toBe(true);
    const [heading] = all((n) => n.nodeName === "h2");
    expect(heading!.textContent).toBe("Dawn patrol is saved");
    // Focus goes there, so a screen reader says so.
    expect(
      (page.container.ownerDocument as unknown as { activeElement: FakeNode }).activeElement,
    ).toBe(heading);
    expect(text()).toContain("It's on your Areas page and in tomorrow's morning email.");
    expect(buttons()).toEqual(["Done"]);
    expect(text()).not.toContain("Add nearby places too?");
    expect(text()).not.toContain("OpenStreetMap");
    expect(assign).not.toHaveBeenCalled();
  });

  it("GivenTheNearbyPlacesAreSlow_ThenTheyAreAskedForAfterTheSaveAndHoldNothingUp", async () => {
    let answer: (result: { ok: true; places: NearbyPlace[] }) => void = () => {};
    actions.add.mockResolvedValue(saved);
    actions.around.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    await open();
    expect(actions.around).not.toHaveBeenCalled();
    await press("Save area");
    expect(actions.around).toHaveBeenCalledExactlyOnceWith(39.201, -107.601);
    expect(text()).toContain("Dawn patrol is saved");
    expect(buttons()).toEqual(["Done"]);
    await act(async () => answer({ ok: true, places: [trico] }));
    expect(buttons()).toEqual(["Add Trico Peak", "Done"]);
  });

  it.each([
    ["is refused", () => actions.around.mockResolvedValue({ ok: false })],
    ["breaks", () => actions.around.mockRejectedValue(new Error("offline"))],
  ])("GivenTheNearbyRequest %s_ThenOnlyTheConfirmationAndDoneWithNoError", async (_name, fail) => {
    actions.add.mockResolvedValue(saved);
    fail();
    await open();
    await press("Save area");
    expect(text()).toContain("Dawn patrol is saved");
    expect(buttons()).toEqual(["Done"]);
    expect(all((n) => n.attributes.get("role") === "alert")).toEqual([]);
  });

  it("GivenNearbyPlaces_ThenARowEachSkiAreasFirstWithAnAddAndTheCredit", async () => {
    await saveNow();
    expect(text()).toContain("Add nearby places too?");
    expect(all((n) => n.nodeName === "li").map((n) => n.textContent)).toEqual([
      "Powder HillSki area, 4 mi awayAdd Powder Hill",
      "Trico PeakPeak, 12,493 ft, 0.9 mi awayAdd Trico Peak",
    ]);
    expect(text()).toContain("Places from OpenStreetMap, found with Photon.");
    expect(text()).not.toMatch(/within 1 mile|already on medi/i);
  });

  it("GivenAdd_WhenPressed_ThenItSavesThatPlaceReadsAddingThenAddedAndTheOthersWait", async () => {
    await saveNow();
    const answer = held();
    await add("Trico Peak");
    expect(rowButton("Trico Peak").textContent).toBe("Adding… Trico Peak");
    expect(waits("Powder Hill")).toBe(true);
    await add("Powder Hill");
    await add("Trico Peak");
    expect(actions.addNearby).toHaveBeenCalledExactlyOnceWith({
      name: "Trico Peak",
      kind: "peak",
      latitude: 39.21,
      longitude: -107.6,
    });
    await answer({ status: "added" });
    expect(rowButton("Trico Peak").textContent).toBe("Added Trico Peak");
    expect(rowButton("Trico Peak").all((n) => n.nodeName === "svg")).toHaveLength(1);
    expect(waits("Powder Hill")).toBe(false);
    expect(buttons().at(-1)).toBe("Done, 2 areas saved");
    // An added place isn't saved again.
    await add("Trico Peak");
    expect(actions.addNearby).toHaveBeenCalledOnce();
    await add("Powder Hill");
    expect(buttons().at(-1)).toBe("Done, 3 areas saved");
  });

  it("GivenItWasSavedAsAPlaceOfAnotherName_ThenItsRowSaysWhich", async () => {
    await saveNow();
    const savedAs = "Saved as US 550, 11,018 ft, 0.8 mi from Trico Peak.";
    actions.addNearby.mockResolvedValueOnce({ status: "added", savedAs });
    await add("Trico Peak");
    expect(rowButton("Trico Peak").textContent).toBe("Added Trico Peak");
    expect(row("Trico Peak").textContent).toContain(savedAs);
    expect(row("Powder Hill").textContent).not.toContain("Saved as");
    const spoken = all((n) => n.attributes.get("role") === "status").map((n) => n.textContent);
    expect(spoken).toContain(`Added Trico Peak. ${savedAs}`);
  });

  it("GivenAPlaceTheUserAlreadyHas_ThenSaysSoAndDoesntCountIt", async () => {
    await saveNow();
    actions.addNearby.mockResolvedValueOnce({ status: "already" });
    await add("Trico Peak");
    expect(rowButton("Trico Peak").textContent).toBe("Already saved Trico Peak");
    expect(waits("Trico Peak")).toBe(true);
    expect(buttons().at(-1)).toBe("Done");
  });

  it("GivenARefusal_ThenItsSentenceIsUnderThatRowAndAddStays", async () => {
    await saveNow();
    actions.addNearby.mockResolvedValueOnce({
      status: "failed",
      message: CREATE_MESSAGES.area_limit,
    });
    await add("Trico Peak");
    expect(row("Trico Peak").textContent).toContain(CREATE_MESSAGES.area_limit);
    expect(row("Powder Hill").textContent).not.toContain(CREATE_MESSAGES.area_limit);
    expect(rowButton("Trico Peak").textContent).toBe("Add Trico Peak");
    expect(waits("Trico Peak")).toBe(false);
    expect(text()).toContain("Dawn patrol is saved");
    expect(buttons().at(-1)).toBe("Done");
    await add("Trico Peak");
    expect(rowButton("Trico Peak").textContent).toBe("Added Trico Peak");
    expect(text()).not.toContain(CREATE_MESSAGES.area_limit);
  });

  it("GivenNoClearAnswerToAnAdd_ThenSaysSoAndItCantBeSavedTwice", async () => {
    await saveNow();
    actions.addNearby.mockRejectedValueOnce(new Error("offline"));
    await add("Trico Peak");
    expect(row("Trico Peak").textContent).toContain(NEARBY_UNCONFIRMED);
    expect(waits("Trico Peak")).toBe(true);
    await add("Trico Peak");
    expect(actions.addNearby).toHaveBeenCalledOnce();
    expect(waits("Powder Hill")).toBe(false);
  });

  it.each(["Done", "Escape"])("Given %s_ThenTheFirstAreasForecastOpens", async (way) => {
    await saveNow();
    await add("Trico Peak");
    if (way === "Done") await press("Done");
    else await escape();
    expect(assign).toHaveBeenCalledExactlyOnceWith("/forecast?area=a1");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("GivenTheTypedNameWasntConfirmed_ThenTheScreenSaysSoUnderTheConfirmation", async () => {
    actions.add.mockResolvedValue({ ...saved, name: "US 160", unsavedName: "Dawn patrol" });
    await open();
    await press("Save area");
    expect(text()).toContain("US 160 is saved");
    expect(text()).toContain(`Dawn patrol: ${NAME_NOT_SAVED}`);
    expect(buttons()).toEqual(["Done"]);
  });
});

describe("the forecast page's Save this area", () => {
  it("GivenItIsPressed_ThenTheSheetOpensInPlaceOfTheOneStepSave", async () => {
    const action = vi.fn(async () => ({ status: "idle" }) as const);
    await act(async () => page.root.render(<SaveAreaForm action={action} fields={fields} />));
    await press("Save this area");
    expect(action).not.toHaveBeenCalled();
    expect(server.shared).toHaveBeenCalledExactlyOnceWith(39.2, -107.6);
    await press("Cancel");
    expect(all((n) => n.nodeName === "dialog")).toEqual([]);
  });
});

describe("the runbook for correcting a shared place's name", () => {
  const runbook = readFileSync(
    new URL("../../../../docs/runbooks/rename-shared-place.md", import.meta.url),
    "utf8",
  );
  it("GivenItsCheck_WhenThePointIsOpenedWithoutAName_ThenTheNewNameAndEveryLabelItNamesShow", async () => {
    const check = runbook.split("## Check\n")[1]!.split("\n## ")[0]!;
    // The labels it names are in bold or quotes; a quoted point is what the operator types.
    const named = [...check.matchAll(/\*\*(.+?)\*\*|"([^"\d]+)"/g)].map((m) => m[1] ?? m[2]!);
    expect(named).toEqual(["Save this area", "Forecast for", "Cancel"]);
    actions.shared.mockResolvedValue({
      ok: true,
      places: [{ ...pass, name: "Wolf Creek Pass", distanceMiles: 0.35 }],
    });
    await open();
    for (const label of named) expect(text()).toContain(label);
    expect(labels()[1]).toMatch(/^Wolf Creek Pass, 11,018 ft/);
    await press("Cancel");
    expect(actions.add).not.toHaveBeenCalled();
    expect(runbook).not.toMatch(/already on medi/i);
  });
});

describe("the sheet at 360 px", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  it("GivenAControl_WhenStyled_ThenItIsAtLeast44PxTall", () => {
    expect(css).toMatch(/\.place-sheet-choices label \{[^}]*min-height: 44px;/);
    expect(css).toMatch(/\ninput,\nbutton \{[^}]*min-height: 44px;/);
  });

  it("GivenLongNames_WhenStyled_ThenTheyWrapAndTheButtonsWrapInsteadOfScrolling", () => {
    expect(css).toMatch(/\.place-sheet \{[^}]*max-width: 100%;[^}]*overflow-wrap: anywhere;/);
    expect(css).toMatch(/\.place-sheet-actions \{[^}]*flex-wrap: wrap;/);
    expect(css).toMatch(/\.place-sheet-line \{[^}]*min-width: 0;/);
    expect(css).toMatch(/\.place-sheet-extras li \{[^}]*flex-wrap: wrap;/);
    expect(css).toMatch(/\.place-sheet-extras li > div \{[^}]*min-width: 0;/);
  });
});
