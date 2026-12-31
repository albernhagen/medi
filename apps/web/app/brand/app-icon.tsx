// The installed app's icons (design.md, Logo: Icon): the slanted bars and the M in white on a black
// tile, drawn as PNG because phones don't take the SVG tab icon. Every route that calls this is
// built once at build time, so a request never draws anything.
import { ImageResponse } from "next/og";
import { BARS_AND_M } from "./paths";

/** The tile and mark colours of app/icon.svg. */
const TILE = "#0a0a0a";
const MARK = "#ffffff";

/** The bars and the M in the logo's own units (paths.ts). */
const MARK_WIDTH = 1142;
const MARK_HEIGHT = 367;

/**
 * - `rounded`: app/icon.svg's rounded tile on a clear background, shown as it is.
 * - `square`: black to every edge, for iPhones, which round the corners themselves.
 * - `maskable`: black to every edge with a smaller mark, because Android may cut the icon down to
 *   its middle circle, 80% of the width across.
 */
export type AppIconShape = "rounded" | "square" | "maskable";

export function appIcon(size: number, shape: AppIconShape): ImageResponse {
  const markWidth = size * (shape === "maskable" ? 0.64 : 0.8125);
  return new ImageResponse(
    <div
      style={{
        display: "flex",
        alignItems: "center",
        justifyContent: "center",
        width: "100%",
        height: "100%",
        background: TILE,
        borderRadius: shape === "rounded" ? size * 0.1875 : 0,
      }}
    >
      <svg
        width={markWidth}
        height={(markWidth * MARK_HEIGHT) / MARK_WIDTH}
        viewBox={`0 0 ${MARK_WIDTH} ${MARK_HEIGHT}`}
        fill={MARK}
      >
        {BARS_AND_M.map((d) => (
          <path key={d} d={d} />
        ))}
      </svg>
    </div>,
    {
      width: size,
      height: size,
      // The default is a year; these addresses never change, so a new logo would not arrive.
      headers: { "cache-control": "public, max-age=86400" },
    },
  );
}
