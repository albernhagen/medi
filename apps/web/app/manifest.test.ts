import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { GROUND } from "../lib/theme";
import { GET as icon192 } from "./app-icons/icon-192.png/route";
import { GET as icon512 } from "./app-icons/icon-512.png/route";
import { GET as maskable512 } from "./app-icons/maskable-512.png/route";
import AppleIcon from "./apple-icon";
import manifest from "./manifest";

const css = readFileSync(join(import.meta.dirname, "globals.css"), "utf8");

/** The width and height in a PNG's header, after checking it is a PNG. */
async function pngSize(response: Response): Promise<string> {
  expect(response.status).toBe(200);
  expect(response.headers.get("content-type")).toBe("image/png");
  const bytes = Buffer.from(await response.arrayBuffer());
  expect(bytes.subarray(0, 8).toString("hex")).toBe("89504e470d0a1a0a");
  return `${bytes.readUInt32BE(16)}x${bytes.readUInt32BE(20)}`;
}

describe("app manifest", () => {
  it("GivenTheManifest_WhenRead_ThenItOpensAreasFullScreenUnderMedisName", () => {
    expect(manifest()).toMatchObject({
      id: "/",
      name: "Medi",
      short_name: "Medi",
      start_url: "/areas",
      scope: "/",
      display: "standalone",
    });
  });

  it("GivenTheColours_WhenComparedWithTheDesignTokens_ThenTheyAreTheGroundOfEachTheme", () => {
    const grounds = [...css.matchAll(/--ground: (#[0-9a-f]{6});/g)].map((m) => m[1]);
    expect(grounds).toEqual([GROUND.light, GROUND.dark, GROUND.dark]);
    expect(manifest().background_color).toBe(GROUND.light);
    expect(manifest().theme_color).toBe(GROUND.light);
  });

  it("GivenEachIconInTheManifest_WhenItsRouteIsAsked_ThenItAnswersAPngOfTheStatedSize", async () => {
    const routes: Record<string, () => Response> = {
      "/app-icons/icon-192.png": icon192,
      "/app-icons/icon-512.png": icon512,
      "/app-icons/maskable-512.png": maskable512,
    };
    const icons = manifest().icons!;
    expect(icons.map((icon) => [icon.src, icon.sizes, icon.purpose])).toEqual([
      ["/app-icons/icon-192.png", "192x192", "any"],
      ["/app-icons/icon-512.png", "512x512", "any"],
      ["/app-icons/maskable-512.png", "512x512", "maskable"],
    ]);
    for (const icon of icons) expect(await pngSize(routes[icon.src]!())).toBe(icon.sizes);
  });

  it("GivenAnIPhone_WhenItAsksForTheHomeScreenIcon_ThenItGetsA180PixelPng", async () => {
    expect(await pngSize(AppleIcon())).toBe("180x180");
  });
});
