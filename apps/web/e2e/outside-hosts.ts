// Keeps the browser on this machine: answers the map's two tile hosts with stand-ins and refuses
// every other address outside the web app. The web server's own calls go to the stand-in API only.
import type { BrowserContext } from "@playwright/test";
import { TERRAIN_HOST } from "../lib/content-security-policy";
import { BASE_STYLE_URL, type MapStyle } from "../app/areas/map-style";

/**
 * The base map's style with no towns, roads or tiles, only a paper colour. It names no `glyphs` file on
 * purpose: the map library then draws the pins' names with the browser's own font. With a font file
 * that has no letters in it, the names would be missing from the screenshots.
 */
export const BLANK_MAP: MapStyle = {
  version: 8,
  sources: {},
  layers: [{ id: "paper", type: "background", paint: { "background-color": "#f2efe9" } }],
};

/** One 256 by 256 terrain tile, all one colour: flat ground, so there is nothing to shade. */
export const FLAT_TILE = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAQAAAAEAAQMAAABmvDolAAAAA1BMVEWAAABGTyZaAAAAH0lEQVR42u3BAQ0AAADCoPdPbQ43oAAAAAAAAAAAvg0hAAABYOSdlwAAAABJRU5ErkJggg==",
  "base64",
);

/** The stand-in for an address on the map's hosts, or null for an address that has none. */
export function standInFor(address: string): { contentType: string; body: string | Buffer } | null {
  if (address === BASE_STYLE_URL) {
    return { contentType: "application/json", body: JSON.stringify(BLANK_MAP) };
  }
  if (address.startsWith(`${TERRAIN_HOST}/terrarium/`)) {
    return { contentType: "image/png", body: FLAT_TILE };
  }
  return null;
}

/** Answers or refuses every request that leaves the web app; the list fills with the refused ones. */
export async function keepInside(context: BrowserContext, baseUrl: string): Promise<string[]> {
  const refused: string[] = [];
  const { origin } = new URL(baseUrl);
  await context.route(
    (url) => url.origin !== origin,
    async (route) => {
      const address = route.request().url();
      const answer = standInFor(address);
      if (answer) {
        await route.fulfill({ ...answer, headers: { "access-control-allow-origin": "*" } });
        return;
      }
      refused.push(address);
      await route.abort();
    },
  );
  return refused;
}
