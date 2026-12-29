import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { LATITUDE_MESSAGE } from "../../lib/coordinates";
import { AddAreaFormView } from "./add-area-form";
import {
  addArea,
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
  initialAddState,
  NAME_MESSAGE,
  saveAreaPath,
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
import { SaveAreaLink } from "./save-area";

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

const typed = { name: "  Mesa Lakes ", latitude: "39.11539", longitude: "-107.6584" };

describe("addArea", () => {
  it("GivenANameAndPoint_WhenAdded_ThenSendsTheTrimmedNameAndClearsTheForm", async () => {
    const api = source({ ok: true, area: mesa });
    const state = await addArea(typed, api);
    expect(api.calls).toEqual([{ name: "Mesa Lakes", latitude: 39.11539, longitude: -107.6584 }]);
    expect(state).toEqual({
      input: { name: "", latitude: "", longitude: "" },
      errors: {},
      message: null,
      saved: "Mesa Lakes",
    });
  });

  it("GivenABadNameOrPoint_WhenAdded_ThenKeepsWhatWasTypedAndCallsNoApi", async () => {
    const api = source({ ok: true, area: mesa });
    const input = { name: "  ", latitude: "91", longitude: "-107.6584" };
    const state = await addArea(input, api);
    expect(api.calls).toEqual([]);
    expect(state.input).toBe(input);
    expect(state.errors).toEqual({ name: NAME_MESSAGE, latitude: LATITUDE_MESSAGE });
  });

  it.each([
    ["not_covered", { point: CREATE_MESSAGES.not_covered }, null],
    ["invalid_point", { point: CREATE_MESSAGES.invalid_point }, null],
    ["invalid_name", { name: NAME_MESSAGE }, null],
    ["area_limit", {}, CREATE_MESSAGES.area_limit],
    ["unavailable", {}, CREATE_MESSAGES.unavailable],
  ] as const)(
    "GivenTheApiRefuses %s_WhenAdded_ThenKeepsWhatWasTypedAndSaysWhy",
    async (failure, errors, message) => {
      const state = await addArea(typed, source({ ok: false, failure }));
      expect(state).toEqual({ input: typed, errors, message, saved: null });
    },
  );

  it("GivenEachRefusal_ThenItsSentenceSaysWhyInPlainWords", () => {
    expect(CREATE_MESSAGES.not_covered).toContain("US and Canada");
    expect(CREATE_MESSAGES.area_limit).toContain("25 areas");
    expect(NAME_MESSAGE).toContain("1 to 60 characters");
    expect(CREATE_MESSAGES.unavailable).toContain("couldn't confirm");
  });

  it("GivenNames_WhenChecked_ThenOnly1To60PrintableCharactersPass", () => {
    expect(checkName(" Mesa ")).toBe("Mesa");
    expect(checkName("a".repeat(60))).toBe("a".repeat(60));
    expect(checkName("a".repeat(61))).toBeNull();
    expect(checkName("")).toBeNull();
    expect(checkName("Mesa\nLakes")).toBeNull();
    expect(checkName("Mesa\tLakes")).toBeNull();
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
    expect(saveAreaPath(mesa)).toBe("/areas?latitude=39.11539&longitude=-107.6584#area-name");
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
      <SavedAreas result={{ ok: true, areas: [mesa, bare] }} actions={actions} />,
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

  it("GivenNoAreas_WhenRendered_ThenTheEmptyStatePromptsToAddOne", () => {
    const text = plain(
      renderToStaticMarkup(<SavedAreas result={{ ok: true, areas: [] }} actions={actions} />),
    );
    expect(text).toContain("No areas yet");
    expect(text).toContain("Add your first one below");
  });

  it("GivenAnyResult_WhenRendered_ThenTheStatusLineIsThereToAnnounceADelete", () => {
    // Deleting the last area swaps the list for the empty state; its status line must survive.
    for (const result of [{ ok: true, areas: [mesa] }, { ok: true, areas: [] }, { ok: false }]) {
      const html = renderToStaticMarkup(
        <SavedAreas result={result as AreasResult} actions={actions} />,
      );
      expect(html).toContain('<p class="area-notice" role="status">');
    }
  });

  it("GivenTheAreasDidntLoad_WhenRendered_ThenSaysSoAndNotThatThereAreNone", () => {
    const html = renderToStaticMarkup(<SavedAreas result={{ ok: false }} actions={actions} />);
    expect(plain(html)).toContain("Your areas didn&#x27;t load");
    expect(html).toContain('role="alert"');
    expect(html).not.toContain("No areas yet");
  });

  it("GivenTheDashboard_WhenRendered_ThenTheAddFormHasItsOwnAnchoredSection", () => {
    const html = renderToStaticMarkup(
      <AreasView result={{ ok: true, areas: [] }} form={<form />} actions={actions} />,
    );
    expect(html).toContain('<h1 id="areas-heading" tabindex="-1">Areas</h1>');
    expect(html).toContain('id="add-area"');
    expect(html).toContain('<h2 id="add-area-heading">Add an area</h2>');
    expect(html).toContain('<h1 id="areas-heading" tabindex="-1">Areas</h1>');
  });

  it("GivenAreas_WhenRendered_ThenButtonsSitBesideTheLinkAndNameTheirArea", () => {
    const html = renderToStaticMarkup(
      <SavedAreas result={{ ok: true, areas: [mesa] }} actions={actions} />,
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

describe("AddAreaFormView", () => {
  const view = (state = initialAddState(), pending = false) =>
    renderToStaticMarkup(<AddAreaFormView state={state} action="/x" pending={pending} />);

  it("GivenAFreshForm_WhenRendered_ThenHasALabelledNameAndPointAndAnAddButton", () => {
    const html = view();
    expect(html).toContain('<label for="area-name">Name</label>');
    expect(html).toContain('<label for="area-latitude">Latitude</label>');
    expect(html).toContain('<label for="area-longitude">Longitude</label>');
    expect(html).toContain('maxLength="60"');
    expect(html).toContain('<button type="submit">Add area</button>');
    expect(html).not.toContain('class="error"');
  });

  it("GivenAPointFilledIn_WhenRendered_ThenTheFieldsHoldIt", () => {
    const html = view(initialAddState({ name: "", latitude: "39.1", longitude: "-107.6" }));
    expect(html).toContain('value="39.1"');
    expect(html).toContain('value="-107.6"');
  });

  it("GivenARefusedArea_WhenRendered_ThenKeepsWhatWasTypedAndShowsTheReasonByTheField", () => {
    const html = view({
      input: typed,
      errors: { point: CREATE_MESSAGES.not_covered },
      message: null,
      saved: null,
    });
    expect(html).toContain('value="  Mesa Lakes "');
    expect(html).toContain('value="39.11539"');
    expect(html).toMatch(/id="area-latitude"[^>]*aria-invalid="true"[^>]*area-point-error/);
    expect(html).toContain(`<p id="area-point-error" class="error add-area-wide">`);
    expect(plain(html)).toContain("Medi covers the US and Canada only.");
  });

  it("GivenAFormWideRefusal_WhenRendered_ThenItIsAnAlert", () => {
    const html = view({ ...initialAddState(typed), message: CREATE_MESSAGES.area_limit });
    expect(html).toContain('role="alert"');
    expect(plain(html)).toContain("You have 25 areas");
  });

  it("GivenASaveInProgress_WhenRendered_ThenTheButtonSaysSoAndCantBePressedAgain", () => {
    const html = view(initialAddState(typed), true);
    expect(html).toContain('<button type="submit" disabled="">Saving…</button>');
    expect(html).toContain('aria-busy="true"');
    expect(plain(html)).toContain("A new point can take a few seconds.");
  });

  it("GivenASavedArea_WhenRendered_ThenSaysSo", () => {
    const html = view({ ...initialAddState(), saved: "Mesa Lakes" });
    expect(html).toMatch(/role="status">Saved Mesa Lakes.<\/p>/);
  });
});

describe("SaveAreaLink", () => {
  const point = { latitude: 39.2, longitude: -107.6 };
  it("GivenAPointThatIsntSaved_WhenRendered_ThenOffersToSaveItWithThePointFilledIn", () => {
    const html = renderToStaticMarkup(
      <SaveAreaLink result={{ ok: true, areas: [mesa] }} point={point} />,
    );
    expect(html).toBe(
      '<p class="save-area"><a href="/areas?latitude=39.2&amp;longitude=-107.6#area-name">Save this area</a></p>',
    );
  });

  it("GivenASavedPointOrUnreadableAreas_WhenRendered_ThenShowsNothing", () => {
    const saved = { latitude: mesa.latitude, longitude: mesa.longitude };
    expect(
      renderToStaticMarkup(<SaveAreaLink result={{ ok: true, areas: [mesa] }} point={saved} />),
    ).toBe("");
    expect(renderToStaticMarkup(<SaveAreaLink result={{ ok: false }} point={point} />)).toBe("");
  });
});

describe("dashboard at 360 px", () => {
  const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
  it("GivenA60CharacterName_WhenStyled_ThenRowsAndFormWrapInsteadOfScrolling", () => {
    expect(css).toMatch(/\.area-row \{[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;/);
    expect(css).toMatch(/\.area-list li \{[^}]*min-width: 0;/);
    expect(css).toMatch(/\.area-actions \{[^}]*flex-wrap: wrap;/);
    expect(css).toMatch(
      /\.area-edit,\n\.area-confirm \{[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;/,
    );
    expect(css).toMatch(/\.add-area \.field,\n\.add-area p \{[^}]*overflow-wrap: anywhere;/);
  });

  it("GivenTodaysConditions_WhenStyled_ThenTheLineAndTheNoticeWrapAndTheLineKeepsItsSpace", () => {
    expect(css).toMatch(
      /\.area-glance \{[^}]*grid-template-rows: repeat\(2, minmax\(1\.5em, auto\)\);[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;/,
    );
    expect(css).toMatch(/\.glance-limit \{[^}]*overflow-wrap: anywhere;/);
  });
});
