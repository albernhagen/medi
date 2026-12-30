import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SAVE_IDLE, type SaveAreaState } from "./areas";
import type { MapZone, PlaceLookupResult, ZonesResult } from "./areas-map";
import { mapPins } from "./areas-map-slot";
import { AreasMap, PlaceCard, type CardLookup } from "./areas-map-view";

const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

const zone = (id: string, danger: MapZone["danger"], west: number): MapZone => ({
  id,
  zone: `Zone ${id}`,
  center: "Colorado Avalanche Information Center",
  danger,
  polygons: [
    [
      [
        [west, 39],
        [west + 1, 39],
        [west + 1, 40],
        [west, 40],
        [west, 39],
      ],
    ],
  ],
});
const zones: ZonesResult = {
  ok: true,
  zones: [zone("a", 3, -108), zone("b", null, -107)],
  sources: [{ name: "avalanche.org", url: "https://avalanche.org/", status: "ok" }],
};
const pins = mapPins({
  ok: true,
  areas: [
    {
      id: "a1",
      name: "Mesa Lakes",
      latitude: 39.05,
      longitude: -108.06,
      placeName: "",
      createdAt: "2026-12-26T09:00:00Z",
    },
  ],
});
const save = async (s: SaveAreaState) => s;
const lookup = vi.fn(async (): Promise<PlaceLookupResult> => ({
  ok: false,
  failure: "unavailable",
}));

describe("AreasMap", () => {
  it("GivenTheZones_WhenTheMapRenders_ThenEachZoneIsFilledByDangerWithAFiveLevelKey", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={zones} lookup={lookup} save={save} />,
    );
    expect(html).toContain('class="map-zone danger-3"');
    expect(html).toContain('class="map-zone map-zone-unrated"');
    const text = plain(html);
    for (const level of ["1 Low", "2 Moderate", "3 Considerable", "4 High", "5 Extreme"]) {
      expect(text).toContain(level);
    }
    expect(text).toContain("No rating");
    expect(text).toContain("avalanche.org");
  });

  it("GivenSavedAreas_WhenTheMapRenders_ThenEachIsAPinLinkingToItsForecast", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={zones} lookup={lookup} save={save} />,
    );
    expect(html).toContain('aria-label="Mesa Lakes: open its forecast"');
    expect(html).toContain('href="/forecast?latitude=39.05&amp;longitude=-108.06&amp;area=a1"');
  });

  it("GivenTheZonesFailed_WhenTheMapRenders_ThenPinsAndAPlainNoteButNoShading", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={{ ok: false }} lookup={lookup} save={save} />,
    );
    expect(html).toContain("Mesa Lakes: open its forecast");
    expect(html).not.toContain("<path");
    expect(plain(html)).toContain("Avalanche danger isn't available right now");
    expect(plain(html)).not.toContain("3 Considerable");
  });

  it("GivenTheMapRenders_WhenNothingIsClicked_ThenNoLookup", () => {
    lookup.mockClear();
    renderToStaticMarkup(<AreasMap pins={pins} zones={zones} lookup={lookup} save={save} />);
    expect(lookup).not.toHaveBeenCalled();
  });
});

describe("PlaceCard", () => {
  const point = { latitude: 39.5, longitude: -107.5 };
  const card = (lookupState: CardLookup, z: ZonesResult = zones) =>
    plain(
      renderToStaticMarkup(<PlaceCard point={point} lookup={lookupState} zones={z} save={save} />),
    );
  const found: CardLookup = {
    status: "done",
    result: { ok: true, place: { name: "Mesa Lakes", elevationFeet: 10318 } },
  };

  it("GivenAClickedPlace_WhenTheLookupAnswers_ThenNameElevationZoneDangerOpenAndSave", () => {
    const html = renderToStaticMarkup(
      <PlaceCard point={point} lookup={found} zones={zones} save={save} />,
    );
    const text = plain(html);
    expect(text).toContain("Mesa Lakes");
    expect(text).toContain("10,318 ft");
    expect(text).toContain("Zone: Zone a, Colorado Avalanche Information Center");
    expect(text).toContain("Danger today: 3 Considerable");
    expect(html).toContain('href="/forecast?latitude=39.5&amp;longitude=-107.5"');
    expect(text).toContain("Open forecast");
    expect(text).toContain("Save");
    // Save posts the existing add-area form: the place's name and the point.
    expect(html).toContain('name="name" value="Mesa Lakes"');
    expect(html).toContain('name="latitude" value="39.5"');
  });

  it("GivenTheLookupIsPending_WhenTheCardShows_ThenSaysSoWithTheZoneAndNoSaveYet", () => {
    const text = card({ status: "loading" });
    expect(text).toContain("Looking up this place");
    expect(text).toContain("3 Considerable");
    expect(text).not.toMatch(/\bSave\b/);
  });

  it("GivenAPointOutsideCoverage_WhenTheCardShows_ThenSaysSoWithoutOpenOrSave", () => {
    const text = card(
      { status: "done", result: { ok: false, failure: "not_covered" } },
      {
        ok: true,
        zones: [],
        sources: [],
      },
    );
    expect(text).toContain("Medi covers the US and Canada only.");
    expect(text).not.toContain("Open forecast");
    expect(text).not.toMatch(/\bSave\b/);
  });

  it("GivenTheZonesFailed_WhenTheCardShows_ThenTheDangerIsUnavailable", () => {
    expect(card(found, { ok: false })).toContain("Avalanche danger isn't available.");
  });

  it("GivenTheLookupFailed_WhenSaved_ThenTheAreaIsNamedByItsPoint", () => {
    const html = renderToStaticMarkup(
      <PlaceCard
        point={point}
        lookup={{ status: "done", result: { ok: false, failure: "unavailable" } }}
        zones={zones}
        save={async () => SAVE_IDLE}
      />,
    );
    expect(html).toContain('name="name" value="39.5, -107.5"');
  });
});
