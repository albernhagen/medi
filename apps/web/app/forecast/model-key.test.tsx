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
const field = (props: { hidden?: string[]; hour?: number; phone?: boolean; width?: number } = {}) =>
  renderToStaticMarkup(
    <SnowField
      startClosed={[]}
      startWidth={props.width}
      hourly={view.hourly}
      days={view.fieldDays}
      start={props.hour ?? 47}
      startAsPhone={props.phone ?? true}
      startDays={7}
      savedModels={{ hidden: props.hidden ?? [], account: "a", readAt: 0 }}
    />,
  );
/** The key's markup: it sits in the sticky block, under the stake row and before the first chart. */
const key = (html: string) => {
  const start = html.indexOf('aria-label="Models"');
  return html.slice(start, html.indexOf('<div class="field-row', start));
};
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
  it("GivenTheForecast_WhenItLoads_ThenTheKeyHasOneCheckedBoxPerModelInOneRow", () => {
    const html = key(field());
    const names = [...html.matchAll(/class="key-name"[^>]*>([^<]+)</g)].map((m) => m[1]);
    expect(names).toEqual(["AIFS", "AIGFS", "ECMWF", "GEM", "GFS", "ICON", "NBM", "RRFS"]);
    const boxes = [...html.matchAll(/<input type="checkbox"[^>]*>/g)].map((m) => m[0]);
    expect(boxes).toHaveLength(8);
    for (const box of boxes) expect(box).toContain('checked=""');
    expect(boxes[0]).toContain('aria-label="AIFS line"');
    // Each box carries the line sample, drawn as on the charts.
    expect(html).toMatch(
      /<label class="key-check"><input [^>]*aria-label="ECMWF line"[^>]*\/><svg class="line-sample"[^>]*><line class="line model-ecmwf"/,
    );
    expect(html).toContain('aria-label="Show only ECMWF"');
    expect(html).toContain('aria-label="About ECMWF"');
    // Every model is on, so Show all has nothing to do.
    expect(html).toMatch(/<button type="button" class="key-all" disabled="">Show all<\/button>/);
    // No group headings: one row.
    expect(html).not.toContain("<h3");
  });

  it("GivenTheHourlyCharts_WhenDrawn_ThenTheKeySticksWithTheStakeRowAboveEveryChart", () => {
    const html = field({ phone: false });
    const sticky = html.slice(html.indexOf('class="field-sticky"'), html.indexOf(">Snow total<"));
    expect(sticky).toContain('class="field-row row-slider');
    expect(sticky.indexOf('class="day-band')).toBeLessThan(sticky.indexOf('aria-label="Models"'));
    expect(html.indexOf('class="field-hours"')).toBeLessThan(html.indexOf('class="field-sticky"'));
  });

  it("GivenAModelUnchecked_WhenDrawn_ThenItsLineGoesFromEveryChartAndTheShadingFollows", () => {
    const all = field({ phone: false });
    // RRFS is a copy of NBM here, so both go to move the shading.
    const off = field({ hidden: ["NcepNbmConus", "NcepRrfsConus"], phone: false });
    expect(key(off)).toMatch(
      /<li class="key-item key-off"><label class="key-check"><input type="checkbox" aria-label="NBM line"/,
    );
    const unchecked = [...key(off).matchAll(/<input type="checkbox"[^>]*>/g)].filter(
      (m) => !m[0].includes("checked"),
    );
    expect(unchecked).toHaveLength(2);
    expect(key(off)).toMatch(/<button type="button" class="key-all">Show all<\/button>/);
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
    expect(plain(row(off, "Snow total"))).toContain("Models shown say");
    expect(plain(off)).not.toMatch(/Shading: lowest to highest of NBM/);
    expect(plain(all)).toMatch(/Shading: lowest to highest of NBM/);
    // Checked again, the line is back.
    expect(chart(field({ hidden: [] }), "Snow total")).toContain('class="line model-nbm"');
  });

  it("GivenOneModelOn_WhenTheKeyIsDrawn_ThenItsNameOffersEveryModelBack", () => {
    const others = view.hourly.models.map((m) => m.id).filter((id) => id !== "EcmwIfs");
    const html = key(field({ hidden: others }));
    expect(html).toContain('aria-label="ECMWF: show all models"');
    expect(html).toContain('aria-label="Show only NBM"');
  });

  it("GivenAModelSwitchedOff_WhenTheChartsAreDrawn_ThenReadingsAndCardsListTheRestAlphabetically", () => {
    const html = field({ phone: false, width: 936, hidden: ["EcmwIfs"] });
    const heading = row(html, "Snow total");
    const card = heading.slice(heading.indexOf('class="stake-card"'));
    const names = (part: string) =>
      [...part.matchAll(/class="model-name">([^<]+)</g)].map((m) => m[1]);
    const rest = ["AIFS", "AIGFS", "GEM", "GFS", "ICON", "NBM", "RRFS"];
    expect(names(heading.slice(0, heading.indexOf('<div class="plot')))).toEqual(rest);
    expect(names(card)).toEqual(rest);
  });

  it("GivenEachChartWithModelLines_WhenDrawn_ThenEachLineIsNamedAtItsRightEndInItsColour", () => {
    const html = field({ phone: false });
    for (const heading of ["Snow total", "Temperature", "Snow depth"]) {
      const names = [
        ...chart(html, heading).matchAll(/class="tick line-name model-([a-z]+)"[^>]*>([^<]+)</g),
      ];
      expect(names.length).toBeGreaterThanOrEqual(2);
      for (const [, cls, text] of names) {
        const model = view.hourly.models.find((m) => m.name === text)!;
        expect(model.key).toBe(cls);
      }
    }
    // An unchecked model has no name on any chart.
    const off = field({ hidden: ["EcmwIfs"], phone: false });
    expect(chart(off, "Temperature")).not.toContain("line-name model-ecmwf");
  });

  it("GivenAModelOutOfConsensus_WhenDrawn_ThenItHasItsOwnLineButNotInTheShadingNote", () => {
    const html = field();
    expect(chart(html, "Snow total")).toContain('class="line model-aigfs"');
    expect(plain(key(html))).not.toMatch(/Shading:[^.]*AIGFS/);
  });

  it("GivenARunThatEnds_WhenTheSnowTotalIsDrawn_ThenItsLineStopsWithAnEndsLabel", () => {
    const snow = chart(field(), "Snow total");
    expect(snow).toMatch(/class="tick end-label model-aifs"[^>]*>AIFS ends<\/text>/);
    // A line that stops early is named by its "ends" label, not again at the right edge.
    expect(snow).not.toMatch(/line-name model-aifs/);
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
        hidden={[]}
        open="EcmwfAifs025Single"
        onToggle={() => {}}
        onName={() => {}}
        onShowAll={() => {}}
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

  it("GivenTheKey_WhenStyled_ThenEveryTargetIs44PxAndTheRowIsOneLineAtAFixedHeight", () => {
    expect(rule(".key-check")).toContain("min-height: 44px");
    expect(rule(".key-check")).toContain("min-width: 44px");
    expect(rule(".key-item button,\n.key-all")).toContain("min-height: 44px");
    expect(rule(".key-item .key-about")).toContain("min-width: 44px");
    expect(rule(".model-card-close")).toContain("min-height: 44px");
    const row = rule(".key-row");
    expect(row).toContain("flex-wrap: nowrap");
    expect(row).toContain("height: 60px");
    expect(row).toContain("overflow-x: auto");
    expect(row).toContain("overflow-y: hidden");
    // The row scrolls inside itself; the blocks around it can't grow past the page.
    expect(rule(".field-hours")).toContain("grid-template-columns: minmax(0, 1fr)");
    expect(rule(".field-sticky")).toContain("grid-template-columns: minmax(0, 1fr)");
    expect(rule('.model-key[role="group"]')).toContain("min-width: 0");
    // The card opens over the charts, so opening it never changes the key's height.
    expect(rule(".model-key .model-card")).toContain("position: absolute");
  });

  it("GivenTheStakeRowAndKey_WhenStyled_ThenTheyStickTogetherAtTheTop", () => {
    const sticky = rule(".field-sticky");
    expect(sticky).toContain("position: sticky");
    expect(sticky).toContain("top: env(safe-area-inset-top)");
    expect(sticky).toContain("background: var(--field)");
  });

  it("GivenALineName_WhenStyled_ThenItTakesItsLinesColourOverAFieldRim", () => {
    expect(css).toMatch(/\.plot \.line-name\.model-aifs \{\s*fill: var\(--model-ecmwf\);/);
    expect(css).toMatch(/\.plot \.line-name\.model-nbm \{\s*fill: var\(--model-nbm\);/);
    expect(rule(".plot .end-label,\n.plot .line-name")).toContain("stroke: var(--field)");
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

  // A line's name is SVG text: filled in the model's token, over a rim of the field colour.
  // Contrast scanners read `background` as what is behind it, even though SVG text paints none.
  it("GivenAModelClass_WhenStyled_ThenItDeclaresNoBackgroundInTheModelColour", () => {
    expect(css.match(/background[^;:{}]*:[^;{}]*var\(--model-[a-z0-9-]+\)/g) ?? []).toEqual([]);
  });

  it("GivenEveryModelToken_WhenItNamesALine_ThenItReaches4Point5To1OnTheFieldInBothThemes", () => {
    const values = (name: string) =>
      [...css.matchAll(new RegExp(`(--${name}):\\s*([^;]+);`, "g"))].map((m) => [m[1]!, m[2]!]);
    const tokens = values("model-[a-z0-9-]+");
    const fields = values("field");
    expect(tokens.length).toBeGreaterThanOrEqual(5);
    expect(new Set(fields.map(([, hex]) => hex))).toEqual(new Set(["#17181b", "#1f2124"]));
    for (const [token, colour] of tokens) {
      // Any other way of writing a colour would slip past the measurement.
      expect(colour, token).toMatch(/^#[0-9a-f]{6}$/i);
      for (const [, field] of fields) {
        expect(contrast(colour!, field!), `${token} on ${field}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it("GivenTheNewIconToken_WhenMeasured_ThenDesignListsItAtLeast3To1OnTheFieldInBothThemes", () => {
    const icon = css.match(/--model-icon: (#[0-9a-f]{6});/)![1]!;
    expect(design).toContain(`\`${icon.toUpperCase()}\``);
    for (const field of ["#17181b", "#1f2124"]) {
      expect(contrast(icon, field)).toBeGreaterThanOrEqual(3);
    }
    expect(design).toMatch(/ICON[^\n]*9\.7 and 8\.8 to 1/);
  });
});
