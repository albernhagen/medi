import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import type { UnitSystem } from "../../lib/units";
import type { ApiArea } from "./areas";
import {
  saveElevations,
  type ElevationRequest,
  type ElevationsSource,
  type SetElevationsResult,
} from "./elevations";
import { ElevationsEditor } from "./elevations-editor";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";

// "Edit elevations" in each units (MEDI-899), pressed on the stand-in for the DOM in fake-dom.ts. Save
// runs the server action's own checks against a fake API, which records what would be stored.

const pass: ApiArea = {
  id: "red1",
  name: "Red Mountain Pass",
  latitude: 37.9,
  longitude: -107.7,
  placeName: "",
  createdAt: "2026-12-29T09:00:00Z",
  elevations: [
    { label: "Pass", feet: 11018 },
    { label: "Ski line", feet: 12501 },
  ],
};

let page = {} as FakePage;
const stored = vi.fn<(id: string, e: ElevationRequest[]) => Promise<SetElevationsResult>>();
const source: ElevationsSource = { setAreaElevations: stored, setDefaultElevation: vi.fn() };

const all = (test: (n: FakeNode) => boolean) => page.container.all(test);
const text = () => page.container.textContent;
const press = (words: string) =>
  page.press(all((n) => n.nodeName === "button" && n.textContent.startsWith(words))[0]!);
const labels = () => all((n) => n.nodeName === "label").map((n) => n.textContent);
/** The height fields that can be typed in: each row's second input. */
const heights = () =>
  all((n) => n.nodeName === "input").filter((n) =>
    n.attributes.get("id")?.startsWith("elevation-feet-"),
  ) as (FakeNode & { value: string })[];
const save = () => page.submit(all((n) => n.nodeName === "form")[0]!);

const show = (units: UnitSystem) =>
  act(async () =>
    page.root.render(
      <AccountUnits units={units}>
        <ElevationsEditor
          area={pass}
          ownFeet={11018}
          save={(id, rows, ownFeet, read) => saveElevations(id, rows, ownFeet, source, read)}
        />
      </AccountUnits>,
    ),
  );
async function open(units: UnitSystem) {
  await show(units);
  await press("Edit elevations");
}

beforeEach(async () => {
  page = await mountOnFakeDom();
  stored.mockReset();
  stored.mockResolvedValue({ ok: true, area: pass });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("the editor in metric (MEDI-899)", () => {
  it("GivenNothingEdited_WhenSaved_ThenTheStoredFeetGoBackUnchanged", async () => {
    await open("metric");
    expect(labels()).toEqual(["Label", "Metres", "Label", "Metres"]);
    expect(text()).toContain("3,358 m3,358 metres");
    expect(text()).toContain("each within 1,828 m1,828 metres of the place's own");
    // 12,501 ft is 3,810.3 m, and 3,810 m is 12,500 ft.
    expect(heights().map((n) => n.value)).toEqual(["3810"]);
    await save();
    expect(stored).toHaveBeenCalledExactlyOnceWith("red1", [
      { label: "Pass", feet: null },
      { label: "Ski line", feet: 12501 },
    ]);
    expect(text()).toContain("Saved the elevations.");
  });

  it("GivenANewElevationAndAnEditedOne_WhenSaved_ThenTheEditedOneIsInFeetAndTheNewOneAsSuggested", async () => {
    await open("metric");
    await page.type(heights()[0]!, "3900");
    await press("Add an elevation");
    expect(heights().map((n) => n.value)).toEqual(["3900", "3815"]);
    await save();
    expect(stored.mock.calls[0]![1].map((e) => e.feet)).toEqual([null, 12795, 12518]);
  });

  it("GivenTheUnitsCantBeReadOnALaterLoad_WhenTheOpenFormIsSaved_ThenItsMetresAreNotTakenForFeet", async () => {
    await open("metric");
    await page.type(heights()[0]!, "3900");
    await show("imperial");
    expect(labels()).toContain("Metres");
    await save();
    expect(stored.mock.calls[0]![1].map((e) => e.feet)).toEqual([null, 12795]);
    await press("Edit elevations");
    expect(labels()).toContain("Feet");
    expect(heights().map((n) => n.value)).toEqual(["12501"]);
  });

  it("GivenAnElevationOutOfRange_WhenSaved_ThenTheLimitsAreInMetresAndNothingIsStored", async () => {
    await open("metric");
    await page.type(heights()[0]!, "6300");
    await save();
    const [alert] = all((n) => n.attributes.get("role") === "alert");
    expect(alert!.textContent).toContain(
      "Enter each elevation in metres, from 0 to 6,248 and within 1,828 m of the place's own.",
    );
    expect(alert!.textContent).toContain("within 1,828 metres of");
    expect(heights()[0]!.value).toBe("6300");
    expect(stored).not.toHaveBeenCalled();
  });
});

describe("the editor in inches", () => {
  it("GivenFeet_WhenEditedAndSaved_ThenAsBefore", async () => {
    await open("imperial");
    expect(labels()).toEqual(["Label", "Feet", "Label", "Feet"]);
    expect(text()).toContain("Up to 3, each within 6,000 ft of the place's own.");
    expect(heights().map((n) => n.value)).toEqual(["12501"]);
    await page.type(heights()[0]!, "20600");
    await save();
    expect(text()).toContain(
      "Enter each elevation in feet, from 0 to 20,500 and within 6,000 ft of the place's own.",
    );
    await page.type(heights()[0]!, "12,600");
    await save();
    expect(stored.mock.calls[0]![1][1]).toEqual({ label: "Ski line", feet: 12600 });
  });
});
