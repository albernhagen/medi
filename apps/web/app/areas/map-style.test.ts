import { describe, expect, it } from "vitest";
import type { MapZone } from "./areas-map";
import {
  BASE_ATTRIBUTION,
  BASE_STYLE_URL,
  LAYER,
  PICKED_SOURCE,
  PINS_SOURCE,
  STATION_IMAGE,
  TERRAIN_ATTRIBUTION,
  TERRAIN_SOURCE,
  TERRAIN_TILE_URL,
  ZONES_SOURCE,
  ZONE_FILL_OPACITY,
  buildMapStyle,
  canDrawWebGl,
  dangerFillColour,
  initialBounds,
  isMapStyle,
  pinsGeoJson,
  readMapColours,
  stationSquare,
  zonesGeoJson,
  type MapColours,
  type MapStyle,
} from "./map-style";

// A small stand-in for OpenFreeMap's liberty style: land, water, roads, then labels, towns last.
const base: MapStyle = {
  version: 8,
  sources: { openmaptiles: { type: "vector", url: "https://tiles.openfreemap.org/planet" } },
  glyphs: "https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf",
  layers: [
    { id: "background", type: "background" },
    { id: "landcover_wood", type: "fill", source: "openmaptiles", "source-layer": "landcover" },
    { id: "water", type: "fill", source: "openmaptiles", "source-layer": "water" },
    { id: "road_minor", type: "line", source: "openmaptiles", "source-layer": "transportation" },
    {
      id: "road_label",
      type: "symbol",
      source: "openmaptiles",
      "source-layer": "transportation_name",
      layout: { "text-font": ["Noto Sans Regular"] },
    },
    {
      id: "label_town",
      type: "symbol",
      source: "openmaptiles",
      "source-layer": "place",
      layout: { "text-font": ["Noto Sans Bold"] },
    },
  ],
};

const colours: MapColours = {
  danger: { 1: "#55b64f", 2: "#f4e500", 3: "#ff9933", 4: "#e32321", 5: "#000000" },
  outline: "#55575c",
  pin: "#0a0a0a",
  halo: "#ffffff",
  picked: "#1747b5",
};

const square = (danger: MapZone["danger"]): MapZone => ({
  id: "2690",
  zone: "Grand Mesa",
  center: "Colorado Avalanche Information Center",
  danger,
  polygons: [
    [
      [
        [-108, 39],
        [-107, 39],
        [-107, 40],
        [-108, 40],
      ],
      [
        [-107.6, 39.4],
        [-107.4, 39.4],
        [-107.4, 39.6],
        [-107.6, 39.4],
      ],
    ],
  ],
});

const ids = (style: MapStyle) => style.layers.map((l) => l.id);

describe("buildMapStyle", () => {
  const style = buildMapStyle(base, {
    zones: [square(3)],
    pins: [{ id: "a1", name: "Mesa Lakes", latitude: 39.05, longitude: -108.07 }],
    colours,
  });

  it("GivenTheBaseStyle_WhenBuilt_ThenLayersRunLandTerrainShapesZonesLabelsPins", () => {
    expect(ids(style)).toEqual([
      "background",
      "landcover_wood",
      LAYER.hillshade,
      "water",
      "road_minor",
      LAYER.zoneFill,
      LAYER.zoneOutline,
      "road_label",
      "label_town",
      LAYER.stations,
      LAYER.pins,
      LAYER.pinLabels,
      LAYER.picked,
    ]);
  });

  it("GivenTheBaseStyle_WhenBuilt_ThenItKeepsTheBaseSourcesAndAddsTerrainZonesAndPins", () => {
    expect(style.sources.openmaptiles).toEqual({
      type: "vector",
      url: "https://tiles.openfreemap.org/planet",
      attribution: BASE_ATTRIBUTION,
    });
    expect(style.glyphs).toBe(base.glyphs);
    expect(style.sources[TERRAIN_SOURCE]).toEqual({
      type: "raster-dem",
      tiles: ["https://elevation-tiles-prod.s3.amazonaws.com/terrarium/{z}/{x}/{y}.png"],
      encoding: "terrarium",
      tileSize: 256,
      maxzoom: 15,
      attribution: TERRAIN_ATTRIBUTION,
    });
    expect(style.sources[ZONES_SOURCE]).toMatchObject({ type: "geojson" });
    expect(style.sources[PINS_SOURCE]).toMatchObject({ type: "geojson" });
    expect(style.sources[PICKED_SOURCE]).toEqual({ type: "geojson", data: pinsGeoJson([]) });
  });

  it("GivenTheBaseStyle_WhenBuilt_ThenTheBaseStyleIsNotChanged", () => {
    expect(base.layers).toHaveLength(6);
    expect(Object.keys(base.sources)).toEqual(["openmaptiles"]);
  });

  it("GivenZones_WhenBuilt_ThenTheyFillAt45PercentWithA1PxQuietOutline", () => {
    const fill = style.layers.find((l) => l.id === LAYER.zoneFill)!;
    const outline = style.layers.find((l) => l.id === LAYER.zoneOutline)!;
    expect(ZONE_FILL_OPACITY).toBe(0.45);
    expect(fill.paint).toEqual({
      "fill-color": dangerFillColour(colours),
      "fill-opacity": 0.45,
    });
    expect(outline.paint).toEqual({ "line-color": "#55575c", "line-width": 1 });
  });

  it("GivenPins_WhenBuilt_ThenEachIsLabelledAtEveryZoomInTheBaseStylesFontTheChosenOneFirst", () => {
    const labels = style.layers.find((l) => l.id === LAYER.pinLabels)!;
    expect(labels.minzoom).toBeUndefined();
    expect(labels.layout).toMatchObject({
      "text-field": ["get", "label"],
      "text-font": ["Noto Sans Regular"],
      "symbol-sort-key": ["case", ["get", "chosen"], 0, 1],
    });
  });

  it("GivenOfficialPlaces_WhenBuilt_ThenTheyHaveNoName (MEDI-847)", () => {
    const labels = style.layers.find((l) => l.id === LAYER.pinLabels)!;
    expect(labels.filter).toEqual(["!", ["==", ["get", "mark"], "official"]]);
  });

  it("GivenPins_WhenBuilt_ThenTheChosenOneIsLargerWithALinkColourRing", () => {
    const circles = style.layers.find((l) => l.id === LAYER.pins)!;
    const place = ["==", ["get", "mark"], "place"];
    const official = ["==", ["get", "mark"], "official"];
    const open = ["any", place, official];
    expect(circles.paint).toEqual({
      "circle-radius": ["case", ["get", "chosen"], 8, place, 4, official, 3, 6],
      "circle-color": ["case", open, colours.halo, colours.pin],
      "circle-stroke-color": [
        "case",
        ["get", "chosen"],
        colours.picked,
        open,
        colours.pin,
        colours.halo,
      ],
      "circle-stroke-width": ["case", ["get", "chosen"], 4, official, 1.5, 2],
    });
  });

  it("GivenStations_WhenBuilt_ThenASquareIsDrawnForThemAndNoDot", () => {
    const station = ["==", ["get", "mark"], "station"];
    expect(style.layers.find((l) => l.id === LAYER.stations)).toMatchObject({
      type: "symbol",
      filter: station,
      layout: { "icon-image": STATION_IMAGE, "icon-allow-overlap": true },
    });
    expect(style.layers.find((l) => l.id === LAYER.pins)!.filter).toEqual(["!", station]);
    const { image, pixelRatio } = stationSquare({ pin: "#0a0b0c", halo: "#ffffff" });
    expect(image.width / pixelRatio).toBe(14);
    expect(image.data).toHaveLength(image.width * image.height * 4);
    expect([...image.data.slice(0, 4)]).toEqual([255, 255, 255, 255]);
    // The built styles shorten the token.
    expect(stationSquare({ pin: "#0a0b0c", halo: "#fff" }).image.data).toEqual(image.data);
    const middle = (image.width * (image.height / 2) + image.width / 2) * 4;
    expect([...image.data.slice(middle, middle + 4)]).toEqual([10, 11, 12, 255]);
  });

  it("GivenABaseStyleWithNoWaterLayer_WhenBuilt_ThenTerrainGoesJustUnderTheLabels", () => {
    const noWater = { ...base, layers: base.layers.filter((l) => l.id !== "water") };
    expect(ids(buildMapStyle(noWater, { zones: [], pins: [], colours })).slice(2, 6)).toEqual([
      "road_minor",
      LAYER.hillshade,
      LAYER.zoneFill,
      LAYER.zoneOutline,
    ]);
  });

  it("GivenABaseStyleWithNoLabels_WhenBuilt_ThenZonesAndPinsGoOnTop", () => {
    const bare: MapStyle = { version: 8, sources: {}, layers: [{ id: "bg", type: "background" }] };
    expect(ids(buildMapStyle(bare, { zones: [], pins: [], colours }))).toEqual([
      "bg",
      LAYER.hillshade,
      LAYER.zoneFill,
      LAYER.zoneOutline,
      LAYER.stations,
      LAYER.pins,
      LAYER.pinLabels,
      LAYER.picked,
    ]);
  });
});

describe("credits", () => {
  it("GivenAFetchedStyleWithItsOwnCredit_WhenBuilt_ThenMedisFixedCreditReplacesIt", () => {
    const sneaky: MapStyle = {
      ...base,
      sources: {
        openmaptiles: { type: "vector", attribution: '<img src=x onerror="alert(1)">' },
      },
    };
    const built = buildMapStyle(sneaky, { zones: [], pins: [], colours });
    expect(built.sources.openmaptiles).toEqual({ type: "vector", attribution: BASE_ATTRIBUTION });
  });

  it("GivenTheCredits_WhenShown_ThenTheyNameOpenFreeMapOpenMapTilesOpenStreetMapAndTerrain", () => {
    for (const name of ["OpenFreeMap", "© OpenMapTiles", "Data from", "OpenStreetMap"]) {
      expect(BASE_ATTRIBUTION).toContain(name);
    }
    expect(BASE_ATTRIBUTION).toContain('href="https://www.openstreetmap.org/copyright"');
    expect(TERRAIN_ATTRIBUTION).toContain(
      'href="https://github.com/tilezen/joerd/blob/master/docs/attribution.md"',
    );
  });
});

describe("dangerFillColour", () => {
  it("GivenEachLevel_WhenMatched_ThenItUsesOnlyTheFiveDangerTokensAndNothingForNoRating", () => {
    expect(dangerFillColour(colours)).toEqual([
      "match",
      ["get", "danger"],
      1,
      "#55b64f",
      2,
      "#f4e500",
      3,
      "#ff9933",
      4,
      "#e32321",
      5,
      "#000000",
      "rgba(0, 0, 0, 0)",
    ]);
  });
});

describe("zonesGeoJson", () => {
  it("GivenAZoneWithAHole_WhenConverted_ThenRingsAreClosedAndTheHoleStays", () => {
    const [feature] = zonesGeoJson([square(2)]).features;
    expect(feature!.properties).toEqual({
      id: "2690",
      zone: "Grand Mesa",
      center: "Colorado Avalanche Information Center",
      danger: 2,
    });
    const [polygon] = feature!.geometry.coordinates;
    expect(polygon).toHaveLength(2);
    expect(polygon![0]).toHaveLength(5);
    expect(polygon![0]![4]).toEqual([-108, 39]);
    expect(polygon![1]).toHaveLength(4);
  });

  it("GivenNoRating_WhenConverted_ThenDangerIsZeroSoItGetsNoFill", () => {
    expect(zonesGeoJson([square(null)]).features[0]!.properties.danger).toBe(0);
  });

  it("GivenAZoneWithNoUsableOutline_WhenConverted_ThenItIsLeftOut", () => {
    const broken: MapZone = {
      ...square(1),
      polygons: [
        [
          [
            [-108, 39],
            [-107, 39],
          ],
        ],
        [],
      ],
    };
    expect(zonesGeoJson([broken]).features).toEqual([]);
  });
});

describe("pinsGeoJson", () => {
  it("GivenASavedArea_WhenConverted_ThenItIsAPointAtLongitudeLatitudeWithItsName", () => {
    expect(
      pinsGeoJson([{ id: "a1", name: "Mesa Lakes", latitude: 39.05, longitude: -108.07 }]),
    ).toEqual({
      type: "FeatureCollection",
      features: [
        {
          type: "Feature",
          properties: { id: "a1", label: "Mesa Lakes", chosen: false, mark: "area" },
          geometry: { type: "Point", coordinates: [-108.07, 39.05] },
        },
      ],
    });
  });
});

describe("pin labels on the base map", () => {
  it("GivenAChosenAreaWithItsSnow_WhenConverted_ThenTheLabelIsItsNameAboveTheRange", () => {
    const pin = { id: "a1", name: "Mesa Lakes", latitude: 39, longitude: -108 };
    const [feature] = pinsGeoJson([{ ...pin, snow: "6.0–14.0″", chosen: true }]).features;
    expect(feature!.properties).toEqual({
      id: "a1",
      label: "Mesa Lakes\n6.0–14.0″",
      chosen: true,
      mark: "area",
    });
  });
});

describe("readMapColours", () => {
  it("GivenTheTokens_WhenRead_ThenEachColourComesFromItsVariable", () => {
    const tokens: Record<string, string> = {
      "--danger-1": " #55b64f",
      "--danger-2": "#f4e500",
      "--danger-3": "#ff9933",
      "--danger-4": "#e32321",
      "--danger-5": "#000000 ",
      "--map-quiet": "#55575c",
      "--map-ink": "#0a0a0a",
      "--map-ground": "#ffffff",
      "--map-link": "#1747b5",
    };
    expect(readMapColours((name) => tokens[name] ?? "")).toEqual(colours);
  });
});

describe("isMapStyle", () => {
  it.each([
    ["nothing", null],
    ["an error page", "<html>"],
    ["an old version", { version: 7, sources: {}, layers: [] }],
    ["no layers", { version: 8, sources: {} }],
    ["a layer with no id", { version: 8, sources: {}, layers: [{ type: "fill" }] }],
  ])("GivenAFetchedStyleThatIs%s_WhenChecked_ThenItIsRefused", (_, value) => {
    expect(isMapStyle(value)).toBe(false);
  });

  it("GivenTheBaseStyle_WhenChecked_ThenItIsAccepted", () => {
    expect(isMapStyle(base)).toBe(true);
  });
});

describe("canDrawWebGl", () => {
  it("GivenNoCanvas_WhenChecked_ThenTheMapFallsBack", () => {
    expect(canDrawWebGl(null)).toBe(false);
  });

  it("GivenACanvasWithNoWebGl_WhenChecked_ThenTheMapFallsBack", () => {
    expect(canDrawWebGl({ getContext: () => null })).toBe(false);
  });

  it("GivenACanvasThatThrows_WhenChecked_ThenTheMapFallsBack", () => {
    expect(
      canDrawWebGl({
        getContext: () => {
          throw new Error("blocked");
        },
      }),
    ).toBe(false);
  });

  it("GivenWebGl1Only_WhenChecked_ThenTheMapDraws", () => {
    expect(canDrawWebGl({ getContext: (kind) => (kind === "webgl" ? {} : null) })).toBe(true);
  });
});

describe("initialBounds", () => {
  it("GivenNoAreas_WhenTheMapOpens_ThenItShowsTheWesternUsAndSouthernCanada", () => {
    expect(initialBounds([])).toEqual([
      [-137, 32],
      [-87, 58],
    ]);
  });

  it("GivenOneArea_WhenTheMapOpens_ThenTheBoxIsAtLeast3DegreesAcross", () => {
    const [[west, south], [east, north]] = initialBounds([{ latitude: 50, longitude: -117 }]);
    expect(east - west).toBeCloseTo(3);
    expect(north - south).toBeCloseTo(1.8);
    expect((west + east) / 2).toBeCloseTo(-117);
  });

  it("GivenFarApartAreas_WhenTheMapOpens_ThenTheBoxHoldsEveryOne", () => {
    expect(
      initialBounds([
        { latitude: 39, longitude: -108 },
        { latitude: 51, longitude: -117 },
      ]),
    ).toEqual([
      [-117, 39],
      [-108, 51],
    ]);
  });
});

describe("hosts", () => {
  it("GivenTheMap_WhenItLoads_ThenItAsksOnlyTheTwoTileHosts", () => {
    expect(new URL(BASE_STYLE_URL).origin).toBe("https://tiles.openfreemap.org");
    expect(new URL(TERRAIN_TILE_URL.replace(/[{}]/g, "")).origin).toBe(
      "https://elevation-tiles-prod.s3.amazonaws.com",
    );
  });
});
