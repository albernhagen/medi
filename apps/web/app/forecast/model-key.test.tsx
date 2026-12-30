import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SnowField } from "./charts";
import type { ApiForecast, ModelKind } from "./forecast";
import { ModelKey } from "./model-key";
import { sampleForecast, withRunEnding } from "./sample";
import { buildForecastView } from "./view";

const NOW = new Date("2026-02-20T00:30:00Z");
const plain = (html: string) => html.split(/<[^>]*>/).join("");

/** The sample's five models plus AIGFS, ICON and RRFS, copied from GFS, GEM and NBM. */
function withEight(forecast: ApiForecast): ApiForecast {
  const extra: [id: string, name: string, kind: ModelKind, from: string][] = [
    ["NcepAigfs025", "AIGFS", "ai", "GfsSeamless"],
    ["IconSeamless", "ICON", "conventional", "GemSeamless"],
    ["NcepRrfsConus", "RRFS", "conventional", "NcepNbmConus"],
  ];
  return {
    ...forecast,
    models: [
      ...forecast.models,
      ...extra.map(([id, name, kind]) => ({
        id,
        name,
        kind,
        primary: false,
        inConsensus: id !== "NcepAigfs025",
      })),
    ],
    hourly: {
      ...forecast.hourly,
      models: [
        ...forecast.hourly.models,
        ...extra.map(([id, , , from]) => ({
          ...forecast.hourly.models.find((m) => m.model === from)!,
          model: id,
        })),
      ],
    },
  };
}

// AIFS stands in for a run that ends early: it stops after hour 77, partway through Sunday.
const view = buildForecastView(
  withEight(withRunEnding(sampleForecast(), "EcmwfAifs025Single", 77)),
  NOW,
);
const field = (props: { hidden?: string[]; hour?: number; phone?: boolean } = {}) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={props.hour ?? 47}
      startAsPhone={props.phone ?? true}
      startDays={7}
      startHidden={props.hidden ?? []}
    />,
  );
const key = (html: string) =>
  html.slice(html.indexOf('aria-label="Models"'), html.indexOf('<div class="field-hours"'));
/** The markup of one chart row, from its heading to the next row's. */
const row = (html: string, heading: string) => {
  const start = html.indexOf(`>${heading}<`);
  const end = html.indexOf('<div class="field-row', start);
  return html.slice(start, end < 0 ? undefined : end);
};
const chart = (html: string, heading: string) => {
  const part = row(html, heading);
  return part.slice(part.indexOf('<div class="plot'));
};

describe("model key", () => {
  it("GivenTheForecast_WhenItLoads_ThenTheKeyHasOneChipPerModelGroupedByKind", () => {
    const html = key(field());
    const groups = [...html.matchAll(/<h3 class="key-label"[^>]*>([^<]+)<\/h3>/g)].map((m) => m[1]);
    expect(groups).toEqual(["Blend", "Conventional", "AI"]);
    const chips = [...html.matchAll(/class="chip-name">([^<]+)</g)].map((m) => m[1]);
    expect(chips).toEqual(["NBM", "ECMWF", "GEM", "GFS", "ICON", "RRFS", "AIFS", "AIGFS"]);
    expect(html.match(/aria-pressed="true"/g)).toHaveLength(8);
    expect(html).toContain('aria-label="About ECMWF"');
  });

  it("GivenTheStake_WhenTheKeyIsRead_ThenEachChipShowsItsSnowTotalOrEnded", () => {
    expect(plain(key(field({ hour: 47 })))).toContain("AIFS line,3.0″3.0 inches");
    expect(plain(key(field({ hour: 100 })))).toContain("AIFS line,ended");
  });

  it("GivenAChipPressed_WhenDrawn_ThenItsLineGoesFromEveryChartAndTheShadingFollows", () => {
    const all = field({ phone: false });
    // RRFS is a copy of NBM here, so both go to move the shading.
    const off = field({ hidden: ["NcepNbmConus", "NcepRrfsConus"], phone: false });
    expect(key(off)).toMatch(/<li class="chip chip-off"><button[^>]*aria-pressed="false"/);
    expect(key(off).match(/aria-pressed="false"/g)).toHaveLength(2);
    for (const heading of ["Snow total", "Temperature"]) {
      expect(chart(all, heading)).toContain('class="line model-nbm"');
      expect(chart(off, heading)).not.toContain('class="line model-nbm"');
      expect(chart(off, heading)).toContain('class="line model-ecmwf"');
    }
    // NBM is the snowiest model at the stake, so the shading's top comes down without it.
    const range = (html: string) =>
      chart(html, "Snow total").match(/class="range" d="([^"]+)"/)![1];
    expect(range(off)).not.toBe(range(all));
    // The readings beside each chart list only the lines that are on.
    expect(plain(row(off, "Snow total"))).not.toContain("NBM");
    expect(plain(row(off, "Snow total"))).toContain("Models shown");
    expect(plain(key(off))).not.toMatch(/Shading: lowest to highest of NBM/);
    // Pressed again, the line is back.
    expect(chart(field({ hidden: [] }), "Snow total")).toContain('class="line model-nbm"');
  });

  it("GivenAModelOutOfConsensus_WhenDrawn_ThenItHasItsOwnLineButNotInTheShadingNote", () => {
    const html = field();
    expect(chart(html, "Snow total")).toContain('class="line model-aigfs"');
    expect(plain(key(html))).not.toMatch(/Shading:[^.]*AIGFS/);
  });

  it("GivenARunThatEnds_WhenTheSnowTotalIsDrawn_ThenItsLineStopsWithAnEndsLabel", () => {
    const snow = chart(field(), "Snow total");
    expect(snow).toContain(">AIFS ends</text>");
    const aifs = snow.match(/class="line model-aifs" d="([^"]+)"/)![1]!;
    // The path's last point is at hour 77 of 120, never a drop to zero after it.
    const xs = [...aifs.matchAll(/[ML]([\d.]+),/g)].map((m) => Number(m[1]));
    expect(Math.max(...xs)).toBeCloseTo((77 / 120) * 328, 0);
    expect(snow).not.toContain(">NBM ends<");
  });

  it("GivenAnAboutButtonPressed_WhenTheCardOpens_ThenItGivesKindGridRangeAndWhatItIs", () => {
    const models = view.hourly.models;
    const html = renderToStaticMarkup(
      <ModelKey
        models={models}
        hidden={new Set()}
        hour={0}
        open="EcmwfAifs025Single"
        shading=""
        onToggle={() => {}}
        onOpen={() => {}}
      />,
    );
    expect(html).toMatch(/aria-label="About AIFS" aria-expanded="true" aria-controls="[^"]+-card"/);
    const card = plain(html.slice(html.indexOf('class="model-card"')));
    expect(card).toContain("AIFS");
    expect(card).toContain("AI, about 28 km grid, 14 days.");
    expect(card).toContain("The European Centre&#x27;s AI model, trained on past weather.");
    expect(card).toContain("Close");
    expect(html.match(/class="model-card"/g)).toHaveLength(1);
  });
});

describe("model key styles", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  const rule = (selector: string) => {
    const at = css.indexOf(`\n${selector} {`);
    expect(at).toBeGreaterThanOrEqual(0);
    return css.slice(at, css.indexOf("}", at));
  };

  it("GivenTheAiModels_WhenStyled_ThenEachIsDashedInItsParentsColour", () => {
    expect(rule(".model-aifs")).toContain("stroke: var(--model-ecmwf)");
    expect(rule(".model-aigfs")).toContain("stroke: var(--model-gfs)");
    expect(css).toMatch(/\.plot \.line\.model-aifs,[^{]*\{\s*stroke-dasharray: 6 4;/);
    expect(rule(".model-rrfs")).toContain("stroke: var(--model-nbm)");
  });

  it("GivenEveryModelStyle_WhenRead_ThenNoneUsesADangerColour", () => {
    const models = [...css.matchAll(/\.model-[a-z]+ \{[^}]*\}/g)].map((m) => m[0]).join("\n");
    expect(models).not.toMatch(/danger/);
    const tokens = [...css.matchAll(/--model-[a-z]+: (#[0-9a-f]{6});/g)].map((m) => m[1]);
    const danger = [...css.matchAll(/--danger-\d: (#[0-9a-f]{6});/g)].map((m) => m[1]);
    expect(tokens.length).toBeGreaterThanOrEqual(5);
    for (const t of tokens) expect(danger).not.toContain(t);
  });

  it("GivenAChip_WhenStyled_ThenBothButtonsAre44PxAndTheChipsWrap", () => {
    expect(rule(".chip button")).toContain("min-height: 44px");
    expect(rule(".chip .chip-about")).toContain("min-width: 44px");
    expect(rule(".model-card-close")).toContain("min-height: 44px");
    expect(rule(".key-chips")).toContain("flex-wrap: wrap");
    expect(rule(".key-groups")).toContain("flex-wrap: wrap");
    expect(rule(".chip")).toContain("max-width: 100%");
  });
});

describe("model colours in design.md", () => {
  const design = readFileSync(new URL("../../../../design.md", import.meta.url), "utf8");
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  const lum = (hex: string) => {
    const [r, g, b] = [1, 3, 5].map((i) => {
      const v = parseInt(hex.slice(i, i + 2), 16) / 255;
      return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
  };
  const contrast = (a: string, b: string) => {
    const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
    return (hi! + 0.05) / (lo! + 0.05);
  };

  it("GivenTheNewIconToken_WhenMeasured_ThenDesignListsItAtLeast3To1OnTheFieldInBothThemes", () => {
    const icon = css.match(/--model-icon: (#[0-9a-f]{6});/)![1]!;
    expect(design).toContain(`\`${icon.toUpperCase()}\``);
    for (const field of ["#17181b", "#1f2124"]) {
      expect(contrast(icon, field)).toBeGreaterThanOrEqual(3);
    }
    expect(design).toMatch(/ICON[^\n]*9\.7 and 8\.8 to 1/);
  });
});
