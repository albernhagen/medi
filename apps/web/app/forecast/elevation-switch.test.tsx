import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { ApiArea } from "../areas/areas";
import { suggestedFeet } from "../areas/elevations";
import { ElevationsEditor } from "../areas/elevations-editor";
import { derivedNote, ElevationSwitch } from "./elevation-switch";

vi.mock("../areas/actions", () => ({ setElevationsAction: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: () => {}, refresh: () => {} }) }));

const pass: ApiArea = {
  id: "red1",
  name: "Red Mountain Pass",
  latitude: 37.9,
  longitude: -107.7,
  placeName: "",
  createdAt: "2026-12-29T09:00:00Z",
  elevations: [
    { label: "Pass", feet: 11018 },
    { label: "Ski line", feet: 12500 },
  ],
};

const note =
  "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart.";

describe("ElevationSwitch", () => {
  it("GivenTwoElevations_WhenThePlacesOwnIsShown_ThenASegmentEachWithItSelectedFirst", () => {
    const html = renderToStaticMarkup(<ElevationSwitch area={pass} chosen={null} />);
    expect(html).toContain('<nav class="elevation-switch" aria-label="Elevation">');
    const pass11018 = html.indexOf("Pass</span>");
    const skiLine = html.indexOf("Ski line</span>");
    expect(pass11018).toBeGreaterThan(-1);
    expect(skiLine).toBeGreaterThan(pass11018);
    expect(html).toContain("11,018 ft");
    expect(html).toContain("12,500 ft");
    expect(html).toContain(
      '<a href="/forecast?latitude=37.9&amp;longitude=-107.7&amp;area=red1" aria-current="page">',
    );
    expect(html).toContain(
      'href="/forecast?latitude=37.9&amp;longitude=-107.7&amp;area=red1&amp;elevation=12500"',
    );
    expect(html).toContain("Edit elevations");
    // No note at the place's own elevation.
    expect(html).not.toContain("Worked out from");
  });

  it("GivenTheSkiLineIsShown_WhenDrawn_ThenItIsSelectedAndTheApisNoteShows", () => {
    const html = renderToStaticMarkup(
      <ElevationSwitch area={pass} chosen={12500} derived={{ fromFeet: 11018, notes: [note] }} />,
    );
    expect(html).toContain('area=red1&amp;elevation=12500" aria-current="page"');
    expect(html).toContain(note.replace("can't", "can&#x27;t"));
  });

  it("GivenADerivedAnswerWithNoNotes_WhenDrawn_ThenMedisOwnNoteSaysWhatMoves", () => {
    const html = renderToStaticMarkup(
      <ElevationSwitch area={pass} chosen={12500} derived={{ fromFeet: 11018, notes: [] }} />,
    );
    expect(derivedNote(11018)).toContain("Water and wind are the same at every elevation.");
    expect(html).toContain("Worked out from the forecast at 11,018 ft.");
  });

  it("GivenOneElevation_WhenDrawn_ThenNoSwitchButTheEditorToAddMore", () => {
    const one = { ...pass, elevations: [{ label: "Pass", feet: 11018 }] };
    const html = renderToStaticMarkup(<ElevationSwitch area={one} chosen={null} />);
    expect(html).not.toContain("elevation-switch");
    expect(html).toContain("Edit elevations");
  });

  it("GivenAnAreaWithNoKnownElevation_WhenDrawn_ThenNothing", () => {
    expect(
      renderToStaticMarkup(<ElevationSwitch area={{ ...pass, elevations: [] }} chosen={null} />),
    ).toBe("");
  });
});

describe("ElevationsEditor", () => {
  it("GivenItIsClosed_WhenDrawn_ThenOnlyTheButton", () => {
    const html = renderToStaticMarkup(
      <ElevationsEditor area={pass} ownFeet={11018} save={vi.fn()} />,
    );
    expect(html).toContain("Edit elevations");
    expect(html).not.toContain("<form");
  });

  it("GivenAPlace_WhenANewRowIsAdded_ThenItSuggests1500FeetUpWhenInRange", () => {
    expect(suggestedFeet(11018)).toBe("12518");
    expect(suggestedFeet(20000)).toBe("");
  });
});
