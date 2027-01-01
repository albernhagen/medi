import { createRequire } from "node:module";
import { describe, expect, it } from "vitest";
import {
  buildMapStyle,
  snowLayer,
  snowSource,
  SNOW_SOURCE,
  isMapStyle,
  BASE_STYLE_URL,
  TERRAIN_TILE_URL,
  type MapColours,
} from "../app/areas/map-style";
import { BLANK_MAP, FLAT_TILE, standInFor } from "./outside-hosts";

// The style rules the installed map library checks a style against before it draws it.
const mapLibrary = createRequire(
  createRequire(import.meta.url).resolve("maplibre-gl/dist/maplibre-gl-worker.mjs"),
);
const { validateStyleMin } = mapLibrary("@maplibre/maplibre-gl-style-spec") as {
  validateStyleMin: (style: unknown) => { message: string }[];
};

const colours: MapColours = {
  danger: { 1: "#50b848", 2: "#fff200", 3: "#f7941e", 4: "#ed1c24", 5: "#231f20" },
  outline: "#555555",
  pin: "#111111",
  halo: "#ffffff",
  picked: "#0055cc",
};
const pin = { id: "a", name: "Red Mountain Pass", latitude: 37.8989, longitude: -107.7128 };

describe("the stand-ins for the map's hosts", () => {
  it("GivenTheBlankStyle_WhenThePageAddsItsPinsAndTerrain_ThenTheMapLibraryAcceptsIt", () => {
    expect(isMapStyle(BLANK_MAP)).toBe(true);
    const drawn = buildMapStyle(BLANK_MAP, { zones: [], pins: [pin], colours });
    expect(validateStyleMin(drawn)).toEqual([]);
    // With no font file named, the library draws the pins' names with the browser's own font.
    expect(drawn.glyphs).toBeUndefined();
  });

  it("GivenNoaasSnow_WhenTheMapDrawsIt_ThenTheMapLibraryAcceptsIt_AsSharpSquaresThatOnlyGrow (MEDI-811)", () => {
    const drawn = buildMapStyle(BLANK_MAP, { zones: [], pins: [pin], colours });
    const source = snowSource({ tiles: "https://medi.test/depth/{z}/{x}/{y}" });
    const withSnow = {
      ...drawn,
      sources: { ...drawn.sources, [SNOW_SOURCE]: source },
      layers: [...drawn.layers, snowLayer()],
    };
    expect(validateStyleMin(withSnow)).toEqual([]);
    expect(source).toMatchObject({ tileSize: 1024, minzoom: 4, maxzoom: 7 });
    expect(snowLayer().paint).toMatchObject({
      "raster-opacity": 0.72,
      "raster-resampling": "nearest",
    });
  });

  it("GivenATerrainTile_WhenAsked_ThenASquarePngOfTheTileSize", () => {
    const address = TERRAIN_TILE_URL.replace(/\{[zxy]\}/g, "1");
    expect(standInFor(address)).toEqual({ contentType: "image/png", body: FLAT_TILE });
    expect(FLAT_TILE.subarray(1, 4).toString()).toBe("PNG");
    expect([FLAT_TILE.readUInt32BE(16), FLAT_TILE.readUInt32BE(20)]).toEqual([256, 256]);
  });

  it("GivenAnyOtherAddress_WhenAsked_ThenNoStandInSoItIsRefused", () => {
    expect(standInFor(BASE_STYLE_URL)).not.toBeNull();
    for (const address of [
      "https://tiles.openfreemap.org/fonts/Noto/0-255.pbf",
      "https://api.open-meteo.com/v1/forecast",
      "https://accounts.google.com/",
    ]) {
      expect(standInFor(address)).toBeNull();
    }
  });
});
