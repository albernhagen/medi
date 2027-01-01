import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import { SAVE_IDLE, type SaveAreaState } from "./areas";
import type { MapZone, PlaceLookupResult, ZonesResult } from "./areas-map";
import { AreaChoiceProvider } from "./area-choice";
import { mapPins } from "./areas-map-slot";
import { AreasMap } from "./areas-map-view";
import type { ApiGlance, GlanceResult } from "./glance";
import { PlaceCard, type CardLookup } from "./zone-map";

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

  it("GivenSavedAreas_WhenTheMapRenders_ThenEachIsAButtonLabelledWithItsNameThatMarksItsRow", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={zones} lookup={lookup} save={save} />,
    );
    expect(html).toContain(
      'role="button" tabindex="0" aria-pressed="false" aria-label="Mesa Lakes: mark its row"',
    );
    expect(html).toMatch(/<text[^>]*><tspan[^>]*>Mesa Lakes<\/tspan><\/text>/);
    expect(html).not.toContain("map-area-chosen");
  });

  it("GivenAnAreasGlanceHasLoaded_WhenTheMapRenders_ThenItsPinCarriesThe7DaySnowRange", () => {
    const glance = {
      weather: { status: "ok", next7d: { average: 9.8, likely: null, modelsSplit: false } },
    } as unknown as ApiGlance;
    const html = renderToStaticMarkup(
      <AreasMap
        pins={pins}
        zones={zones}
        glances={{ a1: { ok: true, glance } }}
        lookup={lookup}
        save={save}
      />,
    );
    expect(html).toMatch(/<tspan[^>]*>Mesa Lakes<\/tspan><tspan[^>]*>10″<\/tspan>/);
    expect(html).toContain('aria-label="Mesa Lakes, 10 inches of snow in 7 days: mark its row"');
  });

  it.each([
    ["is still loading", new Promise<GlanceResult>(() => {})],
    ["didn't load", { ok: false } as const],
    [
      "has no weather today",
      { ok: true, glance: { weather: { status: "daily_limit" } } as unknown as ApiGlance } as const,
    ],
  ])("GivenAGlanceThat %s_WhenTheMapRenders_ThenThePinCarriesTheNameAlone", (_name, glance) => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={zones} glances={{ a1: glance }} lookup={lookup} save={save} />,
    );
    expect(html).toMatch(/<text[^>]*><tspan[^>]*>Mesa Lakes<\/tspan><\/text>/);
  });

  it("GivenAChosenArea_WhenTheMapRenders_ThenItsPinIsMarkedAndAnnounced", () => {
    const html = renderToStaticMarkup(
      <AreaChoiceProvider first={{ id: "a1", by: "table" }}>
        <AreasMap pins={pins} zones={zones} lookup={lookup} save={save} />
      </AreaChoiceProvider>,
    );
    expect(html).toContain('class="map-area map-area-chosen"');
    expect(html).toContain('aria-pressed="true"');
    expect(plain(html)).toContain("Mesa Lakes is marked on the map and in the table.");
  });

  // MEDI-649: a phone doesn't show the table beside the map, so the marked pin leads back to it.
  it("GivenAMarkedArea_WhenTheMapRenders_ThenItsCardHasItsSnowForecastAndAWayBack", () => {
    const glance = {
      weather: { status: "ok", next7d: { average: 9.8, likely: null, modelsSplit: false } },
    } as unknown as ApiGlance;
    const html = renderToStaticMarkup(
      <AreaChoiceProvider first={{ id: "a1", by: "map" }}>
        <AreasMap
          pins={pins}
          zones={zones}
          glances={{ a1: { ok: true, glance } }}
          lookup={lookup}
          save={save}
        />
      </AreaChoiceProvider>,
    );
    const card = /<section[^>]*area-pin-card[^]*?<\/section>/.exec(html)?.[0] ?? "";
    expect(plain(card)).toContain("Mesa Lakes");
    expect(plain(card)).toContain("10 inches");
    expect(card).toContain("area=a1");
    expect(plain(card)).toContain("Show in list");
  });

  it("GivenNoMarkedArea_WhenTheMapRenders_ThenNoCard", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={zones} lookup={lookup} save={save} />,
    );
    expect(html).not.toContain("area-pin-card");
  });

  it("GivenTheMapRenders_WhenAKeyboardUserTabs_ThenTheMapTakesFocusWithItsHelp", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={[]} zones={zones} lookup={lookup} save={save} />,
    );
    expect(html).toMatch(/<svg[^>]*aria-describedby="areas-map-help" tabindex="0"/);
  });

  it("GivenTheZonesFailed_WhenTheMapRenders_ThenPinsAndAPlainNoteButNoShading", () => {
    const html = renderToStaticMarkup(
      <AreasMap pins={pins} zones={{ ok: false }} lookup={lookup} save={save} />,
    );
    expect(html).toContain("Mesa Lakes: mark its row");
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

  it("GivenTomorrowsRatingInTheEvening_WhenTheCardAndZoneShow_ThenNeitherCallsItToday", () => {
    const evening: ZonesResult = {
      ...zones,
      zones: [{ ...zone("a", 2, -108), ratingDate: "2027-01-01" }],
    };
    expect(card(found, evening)).toContain("Danger Fri Jan 1: 2 Moderate");
    expect(card(found, evening)).not.toContain("Danger today");
    const map = plain(
      renderToStaticMarkup(<AreasMap pins={pins} zones={evening} lookup={lookup} save={save} />),
    );
    expect(map).toContain("Colorado Avalanche Information Center: 2 Moderate, Fri Jan 1");
    expect(map).toContain("Some zones show a later day's: select one to see which.");
    expect(map).not.toContain("Today's avalanche danger");
  });

  it("GivenAPlaceAlreadySaved_WhenTheCardShows_ThenItSaysSoInPlaceOfSave", () => {
    const html = renderToStaticMarkup(
      <PlaceCard point={point} lookup={found} zones={zones} save={save} savedAs="Our lakes" />,
    );
    expect(plain(html)).toContain("Saved as Our lakes.");
    expect(html).not.toContain("<form");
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

describe("the map in metric (MEDI-899)", () => {
  it("GivenMetric_WhenTheMapAndItsCardRender_ThenCentimetresAndMetresWithTheirWords", () => {
    const glance = {
      weather: { status: "ok", next7d: { average: 9.8, likely: null, modelsSplit: false } },
    } as unknown as ApiGlance;
    const found = { ok: true, place: { name: "Mesa", elevationFeet: 10318 } } as const;
    const html = renderToStaticMarkup(
      <AccountUnits units="metric">
        <AreasMap
          pins={pins}
          zones={zones}
          glances={{ a1: { ok: true, glance } }}
          lookup={lookup}
          save={save}
        />
        <PlaceCard
          point={{ latitude: 39, longitude: -108 }}
          lookup={{ status: "done", result: found }}
          zones={zones}
          save={save}
        />
      </AccountUnits>,
    );
    expect(html).toMatch(/<tspan[^>]*>Mesa Lakes<\/tspan><tspan[^>]*>25 cm<\/tspan>/);
    expect(html).toContain("Mesa Lakes, 25 centimetres of snow in 7 days: mark its row");
    expect(html).toContain(
      '<span aria-hidden="true">3,145 m</span><span class="visually-hidden">3,145 metres</span>',
    );
  });
});
