import { act, useState } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import type { UnitSystem } from "../../lib/units";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { useOpenForm } from "../reload/open-forms";
import { saveUnits, UNITS_MESSAGES, type SetUnitsResult, type UnitsOutcome } from "./units-choice";
import { UnitsSwitch } from "./units-switch";

// The footer's Inches and Metric switch (MEDI-901), on the stand-in for the DOM in areas/fake-dom.ts.
// What Next.js does with the page is in e2e/units-switch.spec.ts.

let page: FakePage;
const save = vi.fn<(units: UnitSystem) => Promise<UnitsOutcome>>();

beforeEach(async () => {
  page = await mountOnFakeDom();
  save.mockReset().mockResolvedValue({ saved: true });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

const show = (units: Promise<UnitSystem>) =>
  act(async () => page.root.render(<UnitsSwitch units={units} save={save} />));
const button = (label: string) =>
  page.container.all((n) => n.nodeName === "button" && n.textContent === label)[0]!;
const press = (label: string) => page.press(button(label));
/** Each button's label and whether it is pressed. */
const pressed = () =>
  page.container
    .all((n) => n.nodeName === "button")
    .filter((n) => n.attributes.get("aria-pressed") === "true")
    .map((n) => n.textContent);
const said = () =>
  page.container.all((n) => n.attributes.get("role") === "alert")[0]?.textContent ?? null;
/** A save that waits; the call returned answers it. */
const holdSave = () => {
  let answer: (outcome: UnitsOutcome) => void = () => {};
  save.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
  return (outcome: UnitsOutcome) => act(async () => answer(outcome));
};

describe("the units switch", () => {
  it("GivenTheServersHtml_ThenItIsANamedGroupOfTwoButtonsWithNeitherPressedYet", () => {
    const html = renderToStaticMarkup(
      <UnitsSwitch units={Promise.resolve("metric")} save={save} />,
    );
    expect(html).toBe(
      '<div class="theme-switch" role="group" aria-label="Units">' +
        '<button type="button" aria-pressed="false">Inches</button>' +
        '<button type="button" aria-pressed="false">Metric</button></div>',
    );
  });

  it.each([
    ["imperial", "Inches"],
    ["metric", "Metric"],
  ] as const)("GivenTheAccountReads_%s_Then_%s_IsPressed", async (units, label) => {
    await show(Promise.resolve(units));
    expect(pressed()).toEqual([label]);
  });

  it("GivenTheOtherUnits_WhenPressed_ThenItShowsAtOnceIsSavedOnceAndStays", async () => {
    await show(Promise.resolve("imperial"));
    const answer = holdSave();
    await press("Metric");
    expect(pressed()).toEqual(["Metric"]);
    expect(button("Metric").attributes.get("aria-disabled")).toBe("true");
    // A press while it saves does nothing.
    await press("Inches");
    await answer({ saved: true });
    expect(save.mock.calls).toEqual([["metric"]]);
    expect(pressed()).toEqual(["Metric"]);
    expect(button("Metric").attributes.has("aria-disabled")).toBe(false);
    expect(said()).toBeNull();
  });

  it("GivenTheUnitsInUse_WhenPressed_ThenNothingIsSaved", async () => {
    await show(Promise.resolve("metric"));
    await press("Metric");
    expect(save).not.toHaveBeenCalled();
  });

  it("GivenTheSaveFails_ThenItGoesBackAndSaysSo_UntilTheNextPress", async () => {
    await show(Promise.resolve("imperial"));
    save.mockResolvedValueOnce({ saved: false, message: UNITS_MESSAGES.failed });
    await press("Metric");
    expect(pressed()).toEqual(["Inches"]);
    expect(said()).toBe(UNITS_MESSAGES.failed);
    await press("Metric");
    expect(pressed()).toEqual(["Metric"]);
    expect(said()).toBeNull();
  });

  it("GivenNoAnswerComesBack_ThenItGoesBackAndSaysItCouldntConfirm", async () => {
    await show(Promise.resolve("metric"));
    save.mockRejectedValueOnce(new TypeError("fetch failed"));
    await press("Inches");
    expect(pressed()).toEqual(["Metric"]);
    expect(said()).toBe(UNITS_MESSAGES.unconfirmed);
  });

  it("GivenThePageLoadedAgainInOtherUnits_ThenTheSwitchFollowsThePage", async () => {
    await show(Promise.resolve("imperial"));
    await show(Promise.resolve("metric"));
    expect(pressed()).toEqual(["Metric"]);
  });

  it("GivenAnOpenForm_WhenPressed_ThenNothingIsSavedAndItSaysToFinishTheFormFirst", async () => {
    let close = () => {};
    let reopen = () => {};
    function Form() {
      const [open, setOpen] = useState(true);
      useOpenForm(open);
      close = () => setOpen(false);
      reopen = () => setOpen(true);
      return null;
    }
    const units = Promise.resolve<UnitSystem>("imperial");
    await act(async () =>
      page.root.render(
        <>
          <Form />
          <UnitsSwitch units={units} save={save} />
        </>,
      ),
    );
    await press("Metric");
    expect(save).not.toHaveBeenCalled();
    expect(pressed()).toEqual(["Inches"]);
    expect(said()).toBe("Save or cancel the open form first.");
    await act(async () => close());
    expect(said()).toBeNull();
    // A form opened later, with no press, doesn't bring the line back.
    await act(async () => reopen());
    expect(said()).toBeNull();
  });

  it("GivenAPageDrawnLaterInOtherUnits_ThenTheSwitchFollowsItAndCanChangeThemBack", async () => {
    // The layout isn't drawn again on the way to another page, so its units stay the first ones.
    const units = Promise.resolve<UnitSystem>("imperial");
    const draw = (drawnIn: UnitSystem | null) =>
      act(async () =>
        page.root.render(
          <>
            {drawnIn ? <AccountUnits units={drawnIn}>page</AccountUnits> : null}
            <UnitsSwitch units={units} save={save} />
          </>,
        ),
      );
    await draw(null);
    await draw("metric");
    expect(pressed()).toEqual(["Metric"]);
    await press("Inches");
    expect(save.mock.calls).toEqual([["imperial"]]);
    expect(pressed()).toEqual(["Inches"]);
  });
});

describe("saveUnits", () => {
  const api = (result: SetUnitsResult) => ({ setUnits: vi.fn(async () => result) });

  it("GivenAChoice_WhenTheApiSavesIt_ThenSaved", async () => {
    const sink = api({ ok: true });
    expect(await saveUnits("metric", sink)).toEqual({ saved: true });
    expect(sink.setUnits).toHaveBeenCalledWith("metric");
  });

  it.each([undefined, null, "Metric", "", { units: "metric" }])(
    "GivenAnythingElseFromTheBrowser_%j_ThenTheApiIsNotCalled",
    async (asked) => {
      const sink = api({ ok: true });
      expect(await saveUnits(asked, sink)).toEqual({
        saved: false,
        message: UNITS_MESSAGES.failed,
      });
      expect(sink.setUnits).not.toHaveBeenCalled();
    },
  );

  it.each<[SetUnitsResult, string]>([
    [{ ok: false, failure: "unavailable" }, UNITS_MESSAGES.failed],
    [{ ok: false, failure: "unconfirmed" }, UNITS_MESSAGES.unconfirmed],
    [
      { ok: false, failure: "rate_limited", retryAfterSeconds: 40 },
      "Your units didn't save. Medi has had too many requests from your account in the last minute. Try again in 40 seconds.",
    ],
  ])("Given %j_ThenSaysWhy", async (result, message) => {
    expect(await saveUnits("imperial", api(result))).toEqual({ saved: false, message });
  });
});
