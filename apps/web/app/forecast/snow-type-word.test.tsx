import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { ForecastScreen } from "./forecast-screen";
import { sampleForecast } from "./sample";
import { SnowTypeWord } from "./snow-type-word";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const TYPE = { word: "Average", line: "0.8″ of water at about 14 to 1 makes 11″ of snow" };

let page: FakePage;
beforeEach(async () => {
  page = await mountOnFakeDom();
  await act(async () => page.root.render(<SnowTypeWord type={TYPE} />));
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

const word = () => page.container.all((n) => n.nodeName === "button")[0]!;
const line = () =>
  page.container.all((n) => n.attributes.get("class") === "snow-type-line")[0]?.textContent ?? null;

describe("the snow type word", () => {
  it("GivenTheWord_WhenNothingIsPressed_ThenOnlyTheWordShowsAndTheLineDescribesIt", () => {
    expect(line()).toBeNull();
    const html = renderToStaticMarkup(<SnowTypeWord type={TYPE} />);
    const id = /aria-describedby="([^"]+)"/.exec(html)![1];
    expect(html).toContain(
      `<span id="${id}" hidden="">0.8 inches of water at about 14 to 1 makes 11 inches of snow</span>`,
    );
  });

  it("GivenAPress_WhenItLands_ThenTheLineShowsUntilAPressElsewhere", async () => {
    await page.press(word());
    expect(line()).toBe(TYPE.line);
    await page.send("pointerdown", word());
    expect(line()).toBe(TYPE.line);
    await page.send("pointerdown", page.container);
    expect(line()).toBeNull();
  });

  it("GivenFocus_WhenItComesAndGoes_ThenTheLineFollowsIt", async () => {
    await page.send("focusin", word());
    expect(line()).toBe(TYPE.line);
    await page.send("focusout", word());
    expect(line()).toBeNull();
  });

  it("GivenAMouse_WhenItIsOverTheWord_ThenTheLineShowsAndAPressKeepsIt", async () => {
    await page.send("pointerover", word());
    expect(line()).toBe(TYPE.line);
    await page.send("pointerout", word());
    expect(line()).toBeNull();
    await page.send("pointerover", word());
    await page.press(word());
    await page.send("pointerout", word());
    expect(line()).toBe(TYPE.line);
  });

  it("GivenTheOpenLine_WhenEscapeIsPressed_ThenItCloses", async () => {
    await page.press(word());
    await page.send("keydown", word(), { key: "a" });
    expect(line()).toBe(TYPE.line);
    await page.send("keydown", word(), { key: "Escape" });
    expect(line()).toBeNull();
  });
});

describe("the storm's snow type", () => {
  it("GivenAStorm_WhenThePageShows_ThenItsDetailNamesTheSnowInOneWord", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen
        state={{
          status: "ready",
          input: { latitude: "39.11539", longitude: "-107.65840" },
          forecast: sampleForecast(),
        }}
        now={new Date("2026-02-20T00:30:00Z")}
      />,
    );
    const from = html.indexOf('<div class="storm-detail storm-type">');
    const row = html.slice(from, html.indexOf("</div>", from));
    expect(row).toMatch(/Snow type: <button[^>]*>Dense<\/button>/);
  });
});
