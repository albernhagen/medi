import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { act, type ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode } from "../areas/fake-dom";
import WelcomePage, { generateMetadata } from "./page";
import { START_STEP } from "./sample";
import { SampleChart, SampleChartView } from "./sample-chart";

const css = readFileSync(join(import.meta.dirname, "welcome.css"), "utf8");
const page = () => renderToStaticMarkup(<WelcomePage />);

/** The page's words as a sighted reader gets them, with one space between any two pieces. */
const words = (html: string) =>
  html
    .replace(/<span class="visually-hidden">[^<]*<\/span>/g, "")
    .replace(/<[^>]*>/g, " ")
    .replaceAll("&#x27;", "'")
    .replace(/\s+/g, " ");

/** The part of the page from one heading or class to the next. */
function part(html: string, from: string, to: string): string {
  const start = html.indexOf(from);
  const end = html.indexOf(to, start);
  expect(start, from).toBeGreaterThan(-1);
  expect(end, to).toBeGreaterThan(start);
  return html.slice(start, end);
}

const fetch = vi.fn(() => Promise.reject(new Error("the welcome page asked for data")));

beforeEach(() => vi.stubGlobal("fetch", fetch.mockClear()));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});

describe("WelcomePage metadata", () => {
  it("GivenThePublicAddress_WhenRead_ThenSearchEnginesMayListItUnderThatAddress", () => {
    vi.stubEnv("MEDI_PUBLIC_URL", "https://medi.example/");
    const title = "Mountain weather and avalanche forecasts | Medi";
    const description = expect.stringContaining("Invite only, for the US and Canada.");
    expect(generateMetadata()).toEqual({
      title,
      description,
      robots: { index: true, follow: true },
      alternates: { canonical: "https://medi.example/welcome" },
      openGraph: {
        type: "website",
        siteName: "Medi",
        title,
        description,
        url: "https://medi.example/welcome",
      },
    });
  });

  it.each(["", "not a url", "http://medi.example"])(
    "GivenThePublicAddressIs'%s'_WhenRead_ThenNoCanonicalAddressIsNamed",
    (value) => {
      vi.stubEnv("MEDI_PUBLIC_URL", value);
      const metadata = generateMetadata();
      expect(metadata.alternates).toBeUndefined();
      expect(metadata.openGraph).toMatchObject({ url: undefined });
      expect(metadata.robots).toEqual({ index: true, follow: true });
    },
  );

  it("GivenEveryOtherPageAndLayout_WhenRead_ThenOnlyThisPageLiftsTheNoindex", () => {
    const app = join(import.meta.dirname, "..");
    const setsRobots = readdirSync(app, { recursive: true, encoding: "utf8" })
      .filter((file) => /(^|[\\/])(page|layout|not-found)\.tsx$/.test(file))
      .filter((file) => /\brobots\s*:/.test(readFileSync(join(app, file), "utf8")))
      .map((file) => file.replaceAll("\\", "/"));
    // The root layout's is noindex (page.test.tsx checks its value).
    expect(setsRobots.sort()).toEqual(["layout.tsx", "welcome/page.tsx"]);
  });
});

describe("WelcomePage", () => {
  it("GivenAVisitor_WhenTheyOpenIt_ThenTheNinePartsAreInOrderWithTheirCopy", () => {
    const text = words(page());
    const parts = [
      "Mountain weather and avalanche forecasts in one place",
      "Medi compares eight weather models with the avalanche center's forecast and nearby snow stations for the places you ride. Each morning it emails you the short version.",
      "Invite only, for the US and Canada.",
      "See where the models disagree",
      "Sample data for an invented place, six of the eight models. Drag to read any hour.",
      "Snow by Tue 6 AM",
      "Avalanche danger comes first",
      "The day's rating and avalanche problems sit at the top of every forecast, in the center's own words, with a link to the original. When a center hasn't published a new forecast, Medi says so.",
      "For each saved area, AI writes a short summary from the avalanche and weather forecasts. It names the slopes to avoid from the center's problems, and says what data is missing.",
      "Larkspur Pass, today",
      "Wind slabs on north to east slopes above treeline are the main concern. Friday night's snow adds to them, and models range from 4 to 8 inches.",
      "AI summary. Suggestion, not safety guidance.",
      "Compare all your areas at a glance",
      "Save the places you ride and sort them by danger, snow, freezing level or snowpack.",
      "Sample areas and numbers.",
      "One email before you leave",
      "Between 5:30 and 7:30 AM Mountain time, once the day's avalanche forecasts are out, Medi sends one email covering every area you saved. Quiet areas get a line. The ones with danger, snow or alerts get a short block.",
      "Also on every forecast",
      "Chances, not just totals Five model families, each run about 20 to 50 times, give the chance of 1, 6 or 12 inches and the range half of the runs land in, out to 14 days.",
      "Measured snow nearby Depth and water from the closest SNOTEL or British Columbia stations, with 30-day charts at SNOTEL sites.",
      "This season against normal Percent of normal snowpack, with the whole winter charted against past years.",
      "More than one elevation Follow the pass and the slope above it. Each saved area can hold up to three elevations.",
      "The forecaster's reasoning The National Weather Service discussion in full, or Environment Canada's town forecast and alerts.",
      "A map of today's danger Every forecast zone shaded by its rating. Press anywhere to see the zone and save the spot.",
      "Medi doesn't replace the avalanche center",
      "Read the full forecast from your local center, carry rescue gear, and know how to use it. Models are often wrong in the mountains.",
      "Where the data comes from",
      "Discussions, alerts and snow stations from public weather and snow agencies. None of them endorse Medi.",
      "Medi is invite only.",
    ];
    let from = 0;
    for (const copy of parts) {
      const found = text.indexOf(copy, from);
      expect(found, copy).toBeGreaterThan(-1);
      from = found + copy.length;
    }
  });

  it("GivenThePage_WhenRendered_ThenItHasOneTopBarAndOneFooterThatLinkToSignIn", () => {
    const html = page();
    for (const tag of ["header", "footer", "main", "h1"]) {
      expect(html.match(new RegExp(`<${tag}[ >]`, "g")), tag).toHaveLength(1);
    }
    expect(html).toMatch(/<header[^>]*><div[^>]*><a class="shell-brand" href="\/">/);
    // The bar, the opening's button and the footer; no search, page links or theme switch.
    expect(html.match(/<a[^>]*href="\/sign-in"[^>]*>Sign in<\/a>/g)).toHaveLength(3);
    expect(html).not.toMatch(/<nav|theme-switch|type="search"|<form/);
    // The root layout still draws the app shell around the page, so the stylesheet takes it away.
    expect(css).toMatch(
      /body:has\(\.welcome\) \.shell-bar,\s*body:has\(\.welcome\) \.shell-foot \{\s*display: none;/,
    );
    expect(css).toMatch(/body:has\(\.welcome\) \{\s*padding-bottom: 0;/);
    expect(html).toMatch(/^<div class="welcome">/);
  });

  it("GivenTheSampleParts_WhenRendered_ThenEachSaysItIsASample", () => {
    const html = page();
    const field = part(html, 'id="welcome-models"', 'id="welcome-avalanche"');
    const avalanche = part(html, 'id="welcome-avalanche"', 'id="welcome-areas"');
    const areas = part(html, 'id="welcome-areas"', 'id="welcome-email"');
    const email = part(html, 'id="welcome-email"', 'id="welcome-also"');
    expect(field).toContain("Sample data for an invented place");
    expect(avalanche).toContain('<p class="welcome-note">Sample</p>');
    expect(areas).toContain("Sample areas and numbers.");
    expect(email).toContain("<figcaption>Sample email</figcaption>");

    const danger = words(avalanche);
    expect(danger).toMatch(
      /3 Considerable Above treeline 2 Moderate Near treeline 1 Low Below treeline/,
    );
    const table = words(areas);
    for (const row of [
      "Area Danger today Snow 7 days Freezing level today Snowpack vs normal",
      "Larkspur Pass 11,200 ft 3 Considerable 12–22″ 6,900 to 8,400 ft 112%",
      "Cinder Bowl 9,850 ft 2 Moderate 8–15″ 7,300 to 8,800 ft 97%",
      "North Fork 7,400 ft 2 Moderate 5–11″ 6,100 to 7,000 ft 104%",
      "Teller Creek 10,300 ft 1 Low 1–3″ 8,200 to 9,600 ft 88%",
    ]) {
      expect(table).toContain(row);
    }
    expect(words(email)).toContain("Quiet today: Teller Creek.");
    for (const name of ["Larkspur Pass", "Cinder Bowl", "North Fork"]) {
      expect(email).toContain(`<strong>${name}</strong>`);
    }
  });

  it("GivenTheContentRules_WhenThePageIsRead_ThenItNamesNoForbiddenSourceOrUnbuiltFeature", () => {
    const html = page();
    expect(html).not.toMatch(/CAIC|Tomer/i);
    expect(html).not.toMatch(/colorado avalanche|phone app|notification|metric|accura|\$\d|@/i);
  });

  it("GivenThePage_WhenRenderedAndMounted_ThenItRequestsNothing", async () => {
    const html = page();
    // Nothing in the markup or the styles makes a browser fetch: only links the reader can press.
    expect(html).not.toMatch(/<(img|link|script|iframe|video|source|object|embed|image|use)\b/);
    expect(html).not.toMatch(/\s(src|srcset|action|poster|data|ping)=/);
    expect(css).not.toMatch(/url\(|@import/);
    const outside = [...html.matchAll(/href="(https?:[^"]+)"/g)].map((m) => m[1]);
    expect(outside).toEqual([
      "https://open-meteo.com/",
      "https://creativecommons.org/licenses/by/4.0/",
      "https://avalanche.org/",
      "https://avalanche.ca/",
    ]);
    // In the browser too, after its effects run.
    const { root } = await mountOnFakeDom();
    await act(async () => root.render(<WelcomePage />));
    await act(async () => root.unmount());
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheStylesheet_WhenRead_ThenItUsesOnlyTokensForColoursAndSizes", () => {
    expect(css).not.toMatch(/#[0-9a-f]{3,8}\b|\brgba?\(|gradient|box-shadow/i);
    expect(css).not.toMatch(/font-size:\s*[\d.]/);
    // Only the areas table's box scrolls sideways.
    expect(css.match(/overflow[^:]*:[^;]+;/g)).toEqual(["overflow-x: auto;"]);
    expect(page()).toContain('<div class="welcome-table-box" role="region"');
  });
});

describe("SampleChart", () => {
  it("GivenNoJavaScript_WhenTheServerDrawsIt_ThenItShowsSixLinesTheShadingAndTheTuesdayValues", () => {
    const html = renderToStaticMarkup(<SampleChart />);
    expect(words(html)).toContain(
      "Snow by Tue 6 AM 11–22″ NBM 14″ ECMWF 18″ GEM 11″ GFS 22″ ICON 16″ AIFS 13″",
    );
    expect(html.match(/<path class="line model-/g)).toHaveLength(6);
    expect(html).toMatch(/<path class="range" d="M/);
    const label = /<label[^>]*for="([^"]+)">Day and hour<\/label>/.exec(html)!;
    expect(html).toContain(`id="${label[1]}"`);
    expect(html).toContain('aria-valuetext="Tuesday, 6 AM: 11 to 22 inches"');
  });

  it("GivenTheReader_WhenTheRangeInputMoves_ThenTheStakeTheRangeAndAllSixValuesMoveTogether", async () => {
    const { container, root } = await mountOnFakeDom();
    await act(async () => root.render(<SampleChart />));
    const has = (name: string) => (node: FakeNode) =>
      (node.attributes.get("class") ?? "").split(" ").includes(name);
    const shown = () => ({
      text: container.textContent.replace(/\s+/g, " "),
      values: container.all(has("model-readings"))[0]!.childNodes.map((li) => li.textContent),
    });
    const before = shown();
    expect(before.text).toContain("Snow by Tue 6 AM");

    const slider = container.all((n) => n.nodeName === "input")[0]!;
    // React keeps an element's current props on its node; the change handler is what a drag calls.
    const key = Object.keys(slider).find((k) => k.startsWith("__reactProps$"))!;
    const props = (slider as unknown as Record<string, { onChange: (e: object) => void }>)[key]!;
    await act(async () => props.onChange({ currentTarget: { value: "12" } }));

    const after = shown();
    expect(after.text).toContain("Snow by Sun 12 AM");
    expect(after.text).toContain("4–8″");
    expect(after.values.map((v) => /^([A-Z]+) ([\d.]+″)/.exec(v)!.slice(1).join(" "))).toEqual([
      "NBM 5″",
      "ECMWF 7″",
      "GEM 4″",
      "GFS 8″",
      "ICON 6″",
      "AIFS 5″",
    ]);
    await act(async () => root.unmount());
  });

  it("GivenAStep_WhenDrawn_ThenTheStakeAndEveryDotStandAtThatStep", () => {
    for (const step of [0, START_STEP, 27]) {
      const html = renderToStaticMarkup(<SampleChartView step={step} onStep={() => {}} />);
      const left = `left:${(step / 28) * 100}%`;
      expect(html).toMatch(new RegExp(`class="welcome-stake"[^>]*style="${left}"`));
      expect(html.match(new RegExp(`class="welcome-dot [^>]*style="${left};`, "g"))).toHaveLength(
        6,
      );
      expect(html).toContain(`value="${step}"`);
    }
  });

  it("GivenAMouse_WhenItMovesOverTheChart_ThenTheStepUnderItIsRead", () => {
    const moved: number[] = [];
    type Props = { className?: string; children?: unknown; onPointerMove?: (e: object) => void };
    let plot: ReactElement<Props> | undefined;
    const find = (node: unknown) => {
      if (Array.isArray(node)) node.forEach(find);
      const element = node as ReactElement<Props> | null;
      if (element?.props?.className?.includes("welcome-plot")) plot = element;
      else if (element?.props) find(element.props.children);
    };
    function Probe() {
      find(SampleChartView({ step: 0, onStep: (step) => moved.push(step) }));
      return null;
    }
    renderToStaticMarkup(<Probe />);
    const box = { getBoundingClientRect: () => ({ left: 10, width: 280 }) };
    for (const clientX of [10, 220, 400]) {
      plot!.props.onPointerMove!({ clientX, clientY: 0, pointerType: "mouse", currentTarget: box });
    }
    expect(moved).toEqual([0, 21, 27]);
  });
});
