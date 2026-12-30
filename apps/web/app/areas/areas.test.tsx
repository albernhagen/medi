import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import {
  afterPageDelete,
  afterPageRename,
  areaForecastPath,
  deleteMessage,
  deleteSaved,
  renameMessage,
  renameSaved,
  type DeleteAreaResult,
  type RenameAreaResult,
  areaInput,
  checkName,
  CREATE_MESSAGES,
  NAME_MESSAGE,
  placeAreaName,
  SAVE_IDLE,
  saveArea,
  savedAt,
  savedNameFor,
  shownArea,
  type ApiArea,
  type AreasSource,
  type CreateAreaResult,
} from "./areas";
import { AreasView, SavedAreas } from "./areas-view";
import type { AreasResult } from "./areas";
import type { RowActions } from "./area-rows";
import { SaveArea } from "./save-area";
import { SaveAreaFormView } from "./save-area-form";

// The forecast page's Rename and Delete use the app router, which only a Next.js page mounts.
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: () => {}, refresh: () => {} }) }));

const plain = (html: string) => html.split(/<[^>]*>/).join("");

const mesa: ApiArea = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.11539,
  longitude: -107.6584,
  placeName: "Mesa Lake Shore Trail",
  createdAt: "2026-12-26T09:00:00Z",
};

function source(result: CreateAreaResult): AreasSource & { calls: unknown[] } {
  const calls: unknown[] = [];
  return {
    calls,
    listAreas: async () => ({ ok: true, areas: [] }),
    createArea: async (input) => {
      calls.push(input);
      return result;
    },
    renameArea: async (id, name) => {
      calls.push({ rename: id, name });
      return { ok: true, area: { ...mesa, name } };
    },
    deleteArea: async (id) => {
      calls.push({ delete: id });
      return { ok: true };
    },
  };
}

const actions: RowActions = { rename: async () => "done", remove: async () => "done" };

const FETCHED = "2026-12-30T16:05:00Z";

const posted = { name: "Mesa Lakes", latitude: "39.11539", longitude: "-107.6584" };

describe("saveArea", () => {
  it("GivenAPlaceAndPoint_WhenSaved_ThenSendsThePlaceNameAndThePointInOneCall", async () => {
    const api = source({ ok: true, area: mesa });
    const state = await saveArea(posted, api);
    expect(api.calls).toEqual([{ name: "Mesa Lakes", latitude: 39.11539, longitude: -107.6584 }]);
    expect(state).toEqual({ status: "saved", name: "Mesa Lakes" });
  });

  it("GivenABadPoint_WhenSaved_ThenSaysWhyAndCallsNoApi", async () => {
    const api = source({ ok: true, area: mesa });
    const state = await saveArea({ ...posted, latitude: "91" }, api);
    expect(api.calls).toEqual([]);
    expect(state).toEqual({ status: "failed", message: CREATE_MESSAGES.invalid_point });
  });

  it("GivenNoUsableName_WhenSaved_ThenTheAreaIsNamedByItsPoint", async () => {
    const api = source({ ok: true, area: mesa });
    await saveArea({ ...posted, name: " \n " }, api);
    expect(api.calls).toEqual([
      { name: "39.11539, -107.6584", latitude: 39.11539, longitude: -107.6584 },
    ]);
  });

  it("GivenNoClearAnswer_WhenSaved_ThenItIsUnconfirmedNotFailed", async () => {
    const state = await saveArea(posted, source({ ok: false, failure: "unavailable" }));
    expect(state).toEqual({ status: "unconfirmed" });
  });

  it.each(["not_covered", "invalid_point", "invalid_name", "area_limit"] as const)(
    "GivenTheApiRefuses %s_WhenSaved_ThenSaysWhy",
    async (failure) => {
      const state = await saveArea(posted, source({ ok: false, failure }));
      expect(state).toEqual({ status: "failed", message: CREATE_MESSAGES[failure] });
    },
  );

  it("GivenEachRefusal_ThenItsSentenceSaysWhyInPlainWordsWithNoCoordinateForm", () => {
    expect(CREATE_MESSAGES.not_covered).toContain("US and Canada");
    expect(CREATE_MESSAGES.area_limit).toContain("25 areas");
    expect(CREATE_MESSAGES.unavailable).toContain("couldn't confirm");
    for (const text of Object.values(CREATE_MESSAGES)) {
      expect(text).not.toMatch(/latitude|longitude|Enter a point/i);
    }
  });

  it("GivenAPlaceName_WhenNamed_ThenItIsTrimmedAndCutTo60Characters", () => {
    const at = { latitude: 39.11539, longitude: -107.6584 };
    expect(placeAreaName("  Grand Mesa ", at)).toBe("Grand Mesa");
    expect(placeAreaName("é".repeat(70), at)).toBe("é".repeat(60));
    expect(placeAreaName("", at)).toBe("39.11539, -107.6584");
    expect(placeAreaName("Mesa\u0007", at)).toBe("39.11539, -107.6584");
  });

  it("GivenNames_WhenChecked_ThenOnly1To60PrintableCharactersPass", () => {
    expect(checkName(" Mesa ")).toBe("Mesa");
    expect(checkName("a".repeat(60))).toBe("a".repeat(60));
    expect(checkName("a".repeat(61))).toBeNull();
    expect(checkName("")).toBeNull();
    expect(checkName("Mesa\nLakes")).toBeNull();
    expect(checkName("Mesa\tLakes")).toBeNull();
    expect(NAME_MESSAGE).toContain("1 to 60 characters");
  });

  it("GivenAPostedForm_WhenRead_ThenTakesTextOnlyAndCutsIt", () => {
    const form = new FormData();
    form.set("name", "x".repeat(500));
    form.set("latitude", "39.1");
    form.set("longitude", new Blob(["-107"]));
    expect(areaInput(form)).toEqual({ name: "x".repeat(200), latitude: "39.1", longitude: "" });
  });
});

describe("area links", () => {
  it("GivenAnArea_WhenLinked_ThenOpensTheForecastForItsPoint", () => {
    expect(areaForecastPath(mesa)).toBe("/forecast?latitude=39.11539&longitude=-107.6584&area=a1");
    // The id is encoded, though the API's ids never need it.
    expect(areaForecastPath({ ...mesa, id: "a b&c" })).toContain("&area=a+b%26c");
  });

  it("GivenSavedAreas_WhenAPointIsChecked_ThenOnlyTheSamePointMatches", () => {
    expect(savedAt([mesa], { latitude: 39.11539, longitude: -107.6584 })).toBe(mesa);
    expect(savedAt([mesa], { latitude: 39.1154, longitude: -107.6584 })).toBeUndefined();
  });
});

describe("shownArea and savedNameFor", () => {
  const at = { latitude: 39.11539, longitude: -107.6584 };
  const elsewhere = { latitude: 37.9, longitude: -107.71 };
  const pass: ApiArea = { ...mesa, id: "a2", name: "Red Mountain Pass", ...elsewhere };

  it("GivenTheLinksIdAndItsPoint_WhenChosen_ThenItIsTheArea", () => {
    expect(shownArea([mesa, pass], "a2", elsewhere)).toBe(pass);
    expect(savedNameFor({ ok: true, areas: [mesa, pass] }, "a2", elsewhere)).toBe(
      "Red Mountain Pass",
    );
  });

  it.each([
    ["an unknown or another user's id", "someone-elses"],
    ["an id whose area is at another point", "a2"],
  ])("GivenTheLinkCarries %s_WhenChosen_ThenTheAreaAtThePointIsShown", (_name, id) => {
    expect(shownArea([mesa, pass], id, at)).toBe(mesa);
    expect(savedNameFor({ ok: true, areas: [mesa, pass] }, id, at)).toBe(mesa.name);
  });

  it("GivenAnIdAndAPointThatIsntSaved_WhenChosen_ThenNoAreaIsShown", () => {
    const unsaved = { latitude: 40, longitude: -105 };
    expect(shownArea([mesa, pass], "a2", unsaved)).toBeUndefined();
    expect(savedNameFor({ ok: true, areas: [mesa, pass] }, "someone-elses", unsaved)).toBeNull();
  });

  it("GivenTwoAreasAtOnePoint_WhenTheLinkNamesOne_ThenThatOneIsShown", () => {
    const twin: ApiArea = { ...mesa, id: "a3", name: "Mesa, north side" };
    expect(shownArea([mesa, twin], "a3", at)).toBe(twin);
  });

  it("GivenNoIdInTheLink_WhenChosen_ThenTheAreaAtThePointIsShown", () => {
    expect(shownArea([mesa, pass], null, elsewhere)).toBe(pass);
    expect(shownArea([mesa, pass], null, { latitude: 40, longitude: -105 })).toBeUndefined();
  });

  it("GivenTheAreasCouldntBeRead_WhenChosen_ThenThePlaceNameIsUsed", () => {
    expect(savedNameFor({ ok: false }, "a1", at)).toBeNull();
  });
});

describe("SavedAreas", () => {
  it("GivenAreas_WhenRendered_ThenEachRowShowsNamePlaceAndPointAndLinksToItsForecast", () => {
    const bare = { ...mesa, id: "a2", name: "Skyway", placeName: "", latitude: 39.05 };
    const html = renderToStaticMarkup(
      <SavedAreas
        fetchedAt={FETCHED}
        result={{ ok: true, areas: [mesa, bare] }}
        actions={actions}
      />,
    );
    expect(html).toContain(
      '<a class="area-row" href="/forecast?latitude=39.11539&amp;longitude=-107.6584&amp;area=a1"><span class="area-name">Mesa Lakes</span><span class="muted">Mesa Lake Shore Trail</span><span class="muted">39.11539, -107.6584</span></a>',
    );
    // No place: the row shows only the name and the point.
    expect(html).toContain(
      '<span class="area-name">Skyway</span><span class="muted">39.05, -107.6584</span>',
    );
    expect(plain(html)).toContain("2 of 25 areas.");
    expect(html).not.toContain("No areas yet");
  });

  it("GivenNoAreas_WhenRendered_ThenTheEmptyStateSaysToSearchForAPlace", () => {
    const text = plain(
      renderToStaticMarkup(
        <SavedAreas fetchedAt={FETCHED} result={{ ok: true, areas: [] }} actions={actions} />,
      ),
    );
    expect(text).toContain("No areas yet");
    expect(text).toContain(
      "Search for a place at the top of the page, then press Save this area on its forecast.",
    );
    expect(text).not.toMatch(/latitude|longitude/i);
  });

  it("GivenAnyResult_WhenRendered_ThenTheStatusLineIsThereToAnnounceADelete", () => {
    // Deleting the last area swaps the list for the empty state; its status line must survive.
    for (const result of [{ ok: true, areas: [mesa] }, { ok: true, areas: [] }, { ok: false }]) {
      const html = renderToStaticMarkup(
        <SavedAreas fetchedAt={FETCHED} result={result as AreasResult} actions={actions} />,
      );
      expect(html).toContain('<p class="area-notice" role="status">');
    }
  });

  it("GivenTheAreasDidntLoad_WhenRendered_ThenSaysSoAndNotThatThereAreNone", () => {
    const html = renderToStaticMarkup(
      <SavedAreas fetchedAt={FETCHED} result={{ ok: false }} actions={actions} />,
    );
    expect(plain(html)).toContain("Your areas didn&#x27;t load");
    expect(html).toContain('role="alert"');
    expect(html).not.toContain("No areas yet");
  });

  it("GivenTheDashboard_WhenRendered_ThenHasItsHeadingAndNoAddForm", () => {
    const html = renderToStaticMarkup(
      <AreasView fetchedAt={FETCHED} result={{ ok: true, areas: [mesa] }} actions={actions} />,
    );
    expect(html).toContain('<h1 id="areas-heading" tabindex="-1">Areas</h1>');
    expect(html).not.toContain("add-area");
    expect(html).not.toContain('name="latitude"');
  });

  it("GivenAreas_WhenRendered_ThenButtonsSitBesideTheLinkAndNameTheirArea", () => {
    const html = renderToStaticMarkup(
      <SavedAreas fetchedAt={FETCHED} result={{ ok: true, areas: [mesa] }} actions={actions} />,
    );
    // No control inside the link, and each button's name includes the area's.
    expect(html).not.toMatch(/<a [^>]*>(?:(?!<\/a>).)*<button/);
    expect(html).toContain('Rename<span class="visually-hidden"> Mesa Lakes</span>');
    expect(html).toContain('Delete<span class="visually-hidden"> Mesa Lakes</span>');
    expect(plain(html)).toContain("Rename Mesa Lakes");
    expect(html).toContain('role="status"');
  });
});

describe("renameSaved and deleteSaved", () => {
  const rename = (result: RenameAreaResult) => ({
    ...source({ ok: false, failure: "unavailable" }),
    renameArea: async () => result,
  });
  const remove = (result: DeleteAreaResult) => ({
    ...source({ ok: false, failure: "unavailable" }),
    deleteArea: async () => result,
  });

  it("GivenANewName_WhenRenamed_ThenSendsTheTrimmedName", async () => {
    const api = source({ ok: false, failure: "unavailable" });
    expect(await renameSaved("a1", "  Skyway ", api)).toBe("done");
    expect(api.calls).toEqual([{ rename: "a1", name: "Skyway" }]);
  });

  it("GivenABadName_WhenRenamed_ThenIsRefusedAndCallsNoApi", async () => {
    const api = source({ ok: false, failure: "unavailable" });
    expect(await renameSaved("a1", "   ", api)).toBe("refused");
    expect(await renameSaved("a1", "x".repeat(61), api)).toBe("refused");
    expect(await renameSaved("a1", 5, api)).toBe("refused");
    expect(api.calls).toEqual([]);
  });

  it("GivenAnIdThatCantBeAnArea_WhenChanged_ThenItIsGoneAndCallsNoApi", async () => {
    const api = source({ ok: false, failure: "unavailable" });
    expect(await renameSaved("../x", "Skyway", api)).toBe("gone");
    expect(await deleteSaved("", api)).toBe("gone");
    expect(await deleteSaved(7, api)).toBe("gone");
    expect(api.calls).toEqual([]);
  });

  it.each([
    [{ ok: false, failure: "not_found" }, "gone"],
    [{ ok: false, failure: "invalid_name" }, "refused"],
    [{ ok: false, failure: "unavailable" }, "unconfirmed"],
  ] as const)("GivenTheApiAnswers %j_WhenRenamed_ThenTheOutcomeIs %s", async (result, outcome) => {
    expect(await renameSaved("a1", "Skyway", rename(result))).toBe(outcome);
  });

  it.each([
    [{ ok: true }, "done"],
    [{ ok: false, failure: "not_found" }, "gone"],
    [{ ok: false, failure: "unavailable" }, "unconfirmed"],
  ] as const)("GivenTheApiAnswers %j_WhenDeleted_ThenTheOutcomeIs %s", async (result, outcome) => {
    expect(await deleteSaved("a1", remove(result))).toBe(outcome);
  });

  it("GivenNoClearAnswer_WhenSaid_ThenTheSentenceDoesntClaimNothingChanged", () => {
    for (const text of [
      renameMessage("unconfirmed", "Mesa Lakes", "Skyway"),
      deleteMessage("unconfirmed", "Mesa Lakes"),
    ]) {
      expect(text).toContain("couldn't confirm");
      expect(text).not.toMatch(/wasn't (renamed|deleted)|not (renamed|deleted)/);
    }
    expect(renameMessage("done", "Mesa Lakes", "Skyway")).toBe("Renamed Mesa Lakes to Skyway.");
    expect(renameMessage("refused", "Mesa Lakes", "")).toBe(NAME_MESSAGE);
    expect(renameMessage("gone", "Mesa Lakes", "Skyway")).toContain("already gone");
    expect(deleteMessage("done", "Mesa Lakes")).toBe("Deleted Mesa Lakes.");
    expect(deleteMessage("gone", "Mesa Lakes")).toContain("already gone");
  });
});

describe("SaveAreaFormView", () => {
  const fields = { name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" };
  const view = (state = SAVE_IDLE, pending = false) =>
    renderToStaticMarkup(
      <SaveAreaFormView state={state} action="/x" pending={pending} fields={fields} />,
    );

  it("GivenAPointThatIsntSaved_WhenRendered_ThenOneButtonPostsThePlaceNameAndPoint", () => {
    const html = view();
    expect(html).toBe(
      '<form class="save-area" action="/x"><input type="hidden" name="name" value="Grand Mesa"/><input type="hidden" name="latitude" value="39.2"/><input type="hidden" name="longitude" value="-107.6"/><button type="submit">Save this area</button><p class="quiet" role="status"></p></form>',
    );
  });

  it("GivenASaveInProgress_WhenRendered_ThenTheButtonSaysSoAndCantBePressedAgain", () => {
    const html = view(SAVE_IDLE, true);
    expect(html).toContain('<button type="submit" disabled="">Saving…</button>');
    expect(html).toContain('aria-busy="true"');
    expect(plain(html)).toContain("A new point can take a few seconds.");
  });

  it("GivenAnUnconfirmedSave_WhenRendered_ThenTheButtonGoesAndTheAreasPageIsLinked", () => {
    const html = view({ status: "unconfirmed" });
    expect(html).not.toContain("<button");
    expect(html).toContain('role="alert"');
    expect(plain(html)).toContain("confirm that this area was saved");
    expect(html).toContain('<a href="/areas">Open your Areas page</a>');
  });

  it("GivenAFailedSave_WhenRendered_ThenSaysWhyAndKeepsTheButtonToTryAgain", () => {
    const html = view({ status: "failed", message: CREATE_MESSAGES.area_limit });
    expect(html).toContain(`<p class="error" role="alert">${CREATE_MESSAGES.area_limit}</p>`);
    expect(html).toContain('<button type="submit">Save this area</button>');
    // Trying again hides the old reason while the new try runs.
    expect(view({ status: "failed", message: CREATE_MESSAGES.area_limit }, true)).not.toContain(
      'role="alert"',
    );
  });

  it("GivenASavedArea_WhenRendered_ThenSaysSoAndLinksToTheAreasPageToRenameIt", () => {
    const html = view({ status: "saved", name: "Grand Mesa" });
    expect(html).not.toContain("<button");
    expect(html).toContain(
      '<p class="quiet" role="status">Saved as Grand Mesa. Rename it on your <a href="/areas">Areas page</a>.</p>',
    );
  });
});

describe("SaveArea", () => {
  const point = { latitude: 39.2, longitude: -107.6 };
  it("GivenAPointThatIsntSaved_WhenRendered_ThenOffersToSaveItUnderThePlaceName", () => {
    const html = renderToStaticMarkup(
      <SaveArea result={{ ok: true, areas: [mesa] }} point={point} place="Grand Mesa" />,
    );
    expect(html).toContain('<input type="hidden" name="name" value="Grand Mesa"/>');
    expect(html).toContain('<input type="hidden" name="latitude" value="39.2"/>');
    expect(html).toContain('<button type="submit">Save this area</button>');
  });

  it("GivenASavedPoint_WhenRendered_ThenShowsRenameAndDeleteNamingTheAreaAndNoSaveButton", () => {
    const saved = { latitude: mesa.latitude, longitude: mesa.longitude };
    const html = renderToStaticMarkup(
      <SaveArea result={{ ok: true, areas: [mesa] }} point={saved} place="Grand Mesa" />,
    );
    expect(html).not.toContain("Save this area");
    expect(html).toContain('<div class="area-controls">');
    expect(plain(html)).toContain("Rename Mesa Lakes");
    expect(plain(html)).toContain("Delete Mesa Lakes");
    // Nothing is deleted or renamed by opening the page: no confirm step and no field yet.
    expect(html).not.toContain("<input");
    expect(html).not.toContain("can&#x27;t be undone");
    expect(html).toContain('<p class="area-notice" role="status"></p>');
  });

  it("GivenTwoAreasAtOnePoint_WhenTheLinkNamesOne_ThenTheControlsAreForThatOne", () => {
    const twin = { ...mesa, id: "a2", name: "Mesa North" };
    const saved = { latitude: mesa.latitude, longitude: mesa.longitude };
    const html = renderToStaticMarkup(
      <SaveArea result={{ ok: true, areas: [mesa, twin] }} point={saved} place="X" areaId="a2" />,
    );
    expect(plain(html)).toContain("Rename Mesa North");
    expect(plain(html)).not.toContain("Mesa Lakes");
  });

  it("GivenUnreadableAreas_WhenRendered_ThenShowsNothing", () => {
    expect(
      renderToStaticMarkup(<SaveArea result={{ ok: false }} point={point} place="Grand Mesa" />),
    ).toBe("");
  });
});

describe("Rename and Delete on the forecast page (MEDI-317)", () => {
  it("GivenARename_WhenDone_ThenStaysOnThePageAndAnnouncesIt", () => {
    expect(afterPageRename("done", "Mesa Lakes", "Skyway")).toEqual({
      step: "stay",
      notice: "Renamed Mesa Lakes to Skyway.",
    });
  });

  it.each(["refused", "unconfirmed"] as const)(
    "GivenARename_When %s_ThenTheFieldKeepsTheNameWithTheReason",
    (outcome) => {
      const step = afterPageRename(outcome, "Mesa Lakes", "Skyway");
      expect(step.step).toBe("error");
      if (step.step !== "error") return;
      if (outcome === "refused") expect(step.message).toBe(NAME_MESSAGE);
      else expect(step.message).toContain("couldn't confirm that Mesa Lakes was renamed");
      // The forecast page has no list to point at.
      expect(step.message).not.toContain("list");
    },
  );

  it("GivenADelete_WhenDone_ThenGoesToTheAreasPageWhichAnnouncesWhichArea", () => {
    expect(afterPageDelete("done", "Mesa Lakes")).toEqual({
      step: "areas",
      notice: "Deleted Mesa Lakes.",
    });
  });

  it("GivenTheAreaIsAlreadyGone_WhenRenamedOrDeleted_ThenGoesToTheAreasPageAndSaysSo", () => {
    for (const step of [
      afterPageRename("gone", "Mesa Lakes", "Skyway"),
      afterPageDelete("gone", "Mesa Lakes"),
    ]) {
      expect(step.step).toBe("areas");
      expect(step.step === "areas" && step.notice).toContain("Mesa Lakes was already gone");
    }
  });

  it("GivenNoClearAnswerToADelete_WhenAnswered_ThenStaysOnThePageAndSaysSo", () => {
    const step = afterPageDelete("unconfirmed", "Mesa Lakes");
    expect(step.step).toBe("stay");
    expect(step.step === "stay" && step.notice).toContain(
      "couldn't confirm that Mesa Lakes was deleted",
    );
    expect(step.step === "stay" && step.notice).not.toContain("list");
  });
});

describe("dashboard at 360 px", () => {
  const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
  it("GivenA60CharacterName_WhenStyled_ThenRowsAndSaveAreaWrapInsteadOfScrolling", () => {
    expect(css).toMatch(/\.area-row \{[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;/);
    expect(css).toMatch(/\.area-list li \{[^}]*min-width: 0;/);
    expect(css).toMatch(/\.area-actions \{[^}]*flex-wrap: wrap;/);
    expect(css).toMatch(
      /\.area-edit,\n\.area-confirm \{[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;/,
    );
    expect(css).toMatch(/\.save-area \{[^}]*min-width: 0;/);
    expect(css).toMatch(/\.save-area p \{[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;/);
    expect(css).not.toContain(".add-area");
  });

  it("GivenTheTable_WhenStyled_ThenCellsBreakBetweenWordsTheNoticeWrapsAndEveryCellKeepsThreeLines", () => {
    expect(css).toMatch(
      /\.cell-lines \{[^}]*grid-template-rows: repeat\(3, minmax\(1\.5em, auto\)\);[^}]*min-width: 0;[^}]*overflow-wrap: break-word;/,
    );
    expect(css).toMatch(/\.glance-limit \{[^}]*overflow-wrap: anywhere;/);
  });
});
