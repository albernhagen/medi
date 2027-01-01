import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(join(__dirname, "globals.css"), "utf8");
// Everything after the token blocks (:root and its dark override) is component styling.
const rules = css.slice(css.indexOf("* {"));
const forecastSource = [
  "forecast/page.tsx",
  "forecast/charts.tsx",
  "forecast/avalanche.tsx",
  "shell/app-shell.tsx",
  "shell/nav.tsx",
  "shell/theme-switch.tsx",
]
  .map((f) => readFileSync(join(__dirname, f), "utf8"))
  .join("\n");

/** The custom properties set inside the first block that follows `selector`. */
function tokensAfter(selector: string): string[] {
  const start = css.indexOf(selector);
  const block = css.slice(start, css.indexOf("}", start));
  return [...block.matchAll(/(--[\w-]+):\s*([^;]+);/g)].map((m) => `${m[1]}: ${m[2]}`);
}

describe("design tokens", () => {
  it("keeps colours and font sizes out of the component rules", () => {
    expect(rules).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
    expect(rules).not.toMatch(/\brgba?\(/);
    expect(rules).not.toMatch(/font-size:\s*[\d.]+(px|rem|em)/);
  });

  it("keeps colours and font sizes out of the forecast and shell components", () => {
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

  it("gives the stored dark choice the same values as the system dark theme", () => {
    const system = tokensAfter(':root:not([data-theme="light"])');
    expect(system.length).toBeGreaterThan(0);
    expect(tokensAfter(':root[data-theme="dark"]')).toEqual(system);
  });

  it("only uses variables that exist, and never negates one with a bare minus", () => {
    // A browser drops the whole declaration for either mistake, without an error.
    const defined = new Set([...css.matchAll(/(--[\w-]+)\s*:/g)].map((m) => m[1]));
    defined.add("--thumb"); // Set by charts.tsx on the slider.
    const used = [...css.matchAll(/var\((--[\w-]+)\)/g)].map((m) => m[1]);
    expect(used.filter((name) => !defined.has(name))).toEqual([]);
    expect(css).not.toMatch(/-var\(/);
  });

  // The lighter part of the 14 days' snow bar is a mix of two tokens (design.md, 14 days).
  it("keeps the snow bar's lighter part 3 to 1 against its track in both themes", () => {
    const [, share] =
      /\.day-card-bar-high \{[^}]*color-mix\(in srgb, var\(--link\) (\d+)%, var\(--rule\)\)/.exec(
        css,
      )!;
    const luminance = (rgb: number[]) => {
      const [r, g, b] = rgb.map((v) => {
        const c = v / 255;
        return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
    };
    for (const theme of [":root {", ':root[data-theme="dark"]']) {
      const tokens = tokensAfter(theme);
      const rgb = (name: string) => {
        const hex = tokens.find((t) => t.startsWith(`--${name}:`))!.split("#")[1]!;
        return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16));
      };
      const rule = rgb("rule");
      const part = rgb("link").map(
        (v, i) => (v * Number(share) + rule[i]! * (100 - Number(share))) / 100,
      );
      const [light, dark] = [luminance(part), luminance(rule)].sort((a, b) => b - a);
      expect((light! + 0.05) / (dark! + 0.05), theme).toBeGreaterThanOrEqual(3);
    }
  });
});
