import { readFileSync } from "node:fs";
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";

// The freshness line (MEDI-756) as the server sends it, which is also what shows without JavaScript, and
// in the browser, on the stand-in for the DOM in fake-dom.ts.

const ISSUED = "2026-12-31T00:30:00Z";
const EXPIRES = "2027-01-01T00:30:00Z";
const avalanche = <FreshnessLine what="Issued" at={dated("avalanche", ISSUED, "UTC", EXPIRES)} />;

describe("the server's line", () => {
  it("GivenNoBrowserClock_ThenTheDateTimeAndZoneInATimeElementWithNoAge", () => {
    const weather = dated("weather", "2020-01-01T09:17:00Z", "America/Denver");
    expect(renderToStaticMarkup(<FreshnessLine what="Weather forecast from" at={weather} />)).toBe(
      '<span class="freshness">Weather forecast from ' +
        '<time dateTime="2020-01-01T09:17:00Z">Wed, Jan 1, 2:17 AM MST</time></span>',
    );
  });
});

describe("the browser's line", () => {
  let page = {} as FakePage;
  beforeEach(async () => {
    vi.useFakeTimers({ now: Date.parse(ISSUED), toFake: ["Date", "setInterval", "clearInterval"] });
    page = await mountOnFakeDom();
  });
  afterEach(async () => {
    await act(async () => page.root.unmount());
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });
  const line = () => page.container.all((n) => n.nodeName === "span")[0]!;

  it("GivenAnExpiryTime_WhenItPassesOnAnOpenPage_ThenTheLineIsOldAndSaysUntilWhenItRan", async () => {
    vi.setSystemTime(Date.parse("2026-12-31T21:00:00Z"));
    await act(async () => page.root.render(avalanche));
    expect(line().textContent).toBe(
      "Issued Thu, Dec 31, 12:30 AM UTC (20 hours ago), expires Fri, Jan 1, 12:30 AM UTC",
    );
    expect(line().attributes.get("class")).toBe("freshness");

    // The phone slept past the expiry, and shows the page again.
    vi.setSystemTime(Date.parse("2027-01-01T01:00:00Z"));
    await page.sendWindow("pageshow");
    expect(line().textContent).toBe(
      "Old: Issued Thu, Dec 31, 12:30 AM UTC (24 hours ago), ran until Fri, Jan 1, 12:30 AM UTC",
    );
    expect(line().attributes.get("class")).toBe("freshness old");
  });

  it("GivenWordsThatAreOnlyTrueInForce_WhenItExpiresOnAnOpenPage_ThenTheOldLineDropsThem", async () => {
    vi.setSystemTime(Date.parse("2027-01-01T01:00:00Z"));
    const at = dated("avalanche", ISSUED, "UTC", EXPIRES);
    const words = "Avalanche forecast for today, issued";
    await act(async () =>
      page.root.render(<FreshnessLine what={words} whatOld="Issued" at={at} />),
    );
    expect(line().textContent).toMatch(/^Old: Issued Thu, Dec 31, 12:30 AM UTC/);
  });

  it("GivenAnOldLine_WhenStyled_ThenItIsInkAndAFreshOneQuiet", () => {
    const css = readFileSync(new URL("./freshness.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.forecast \.freshness \{\s*color: var\(--quiet\);/);
    expect(css).toMatch(/\.forecast \.freshness\.old \{\s*color: var\(--ink\);/);
  });
});
