import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(join(__dirname, "globals.css"), "utf8");
// Everything after the token blocks (:root and its dark override) is component styling.
const rules = css.slice(css.indexOf("* {"));
const forecastSource = ["page.tsx", "charts.tsx", "avalanche.tsx"]
  .map((f) => readFileSync(join(__dirname, "forecast", f), "utf8"))
  .join("\n");

describe("design tokens", () => {
  it("keeps colours and font sizes out of the component rules", () => {
    expect(rules).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
    expect(rules).not.toMatch(/\brgba?\(/);
    expect(rules).not.toMatch(/font-size:\s*[\d.]+(px|rem|em)/);
  });

  it("keeps colours and font sizes out of the forecast components", () => {
    expect(forecastSource).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
    expect(forecastSource).not.toMatch(/fontSize|font-size/);
  });

  it("gives every themed colour a dark value", () => {
    const dark = css.slice(css.indexOf("prefers-color-scheme: dark"), css.indexOf("* {"));
    for (const name of [
      "ground",
      "ink",
      "quiet",
      "rule",
      "link",
      "on-link",
      "raised",
      "field",
      "footer",
    ]) {
      expect(dark).toContain(`--${name}:`);
    }
  });
});
