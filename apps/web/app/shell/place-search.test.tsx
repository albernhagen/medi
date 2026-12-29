import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { MessageState } from "../../components/states";
import type { Place } from "../search/places";
import { PlaceSearchView, SEARCH_PLACEHOLDER, type BoxAnswer } from "./place-search";
import {
  LOCATION_REFUSED,
  locationMessage,
  roundedPoint,
  UseMyLocationView,
} from "./use-my-location";

const pass: Place = {
  name: "Red Mountain Pass",
  kind: "pass",
  region: "San Juan County, Colorado, United States",
  latitude: 37.8986,
  longitude: -107.7123,
};
const town: Place = { ...pass, name: "Red Mountain", kind: "town", latitude: 37.9 };
const found: BoxAnswer = { query: "red mountain", result: { ok: true, places: [pass, town] } };

const text = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&amp;/g, "&");
const render = (props: Partial<Parameters<typeof PlaceSearchView>[0]>) =>
  renderToStaticMarkup(
    <PlaceSearchView
      id="s"
      value="red mountain"
      answer={null}
      open={false}
      active={-1}
      {...props}
    />,
  );

describe("PlaceSearchView", () => {
  it("GivenNoScripts_WhenRendered_ThenItIsALabelledGetFormToTheResultsPage", () => {
    const html = render({ value: "" });
    expect(html).toMatch(
      /^<form role="search" class="place-search" action="\/search" method="get">/,
    );
    expect(html).toContain('<label for="s-input" class="visually-hidden">Search places</label>');
    expect(html).toContain('name="q"');
    expect(html).toContain(`placeholder="${SEARCH_PLACEHOLDER}"`);
    expect(SEARCH_PLACEHOLDER).toBe("Search a peak, pass, town or ski area");
    expect(html).toContain('role="combobox" aria-autocomplete="list" aria-expanded="false"');
    expect(html).toContain('<div class="place-search-popup" hidden="">');
  });

  it("GivenResults_WhenTheListIsOpen_ThenEachOptionShowsNameKindAndRegion", () => {
    const html = render({ answer: found, open: true });
    expect(html).toContain('aria-expanded="true" aria-controls="s-list"');
    expect(html).not.toContain("aria-activedescendant");
    expect(html).toContain('<ul id="s-list" role="listbox" aria-label="Places">');
    expect([...html.matchAll(/role="option"/g)]).toHaveLength(2);
    expect(text(html)).toContain("Red Mountain Passpass, San Juan County, Colorado, United States");
    expect(text(html)).toContain("Red Mountaintown, San Juan County");
  });

  it("GivenAHighlightedOption_WhenRendered_ThenTheBoxPointsAtItForScreenReaders", () => {
    const html = render({ answer: found, open: true, active: 1 });
    expect(html).toContain('aria-activedescendant="s-option-1"');
    expect(html).toContain('<li id="s-option-1" role="option" aria-selected="true">');
    expect(html).toContain('<li id="s-option-0" role="option" aria-selected="false">');
  });

  it("GivenTheListOpens_WhenRendered_ThenALiveRegionAnnouncesTheResults", () => {
    const open = render({ answer: found, open: true });
    expect(open).toContain(
      '<div role="status" class="visually-hidden">2 places found. Use the up and down arrows to choose one, then Enter to open it.</div>',
    );
    const closed = render({ answer: found, open: false });
    expect(closed).toContain('<div role="status" class="visually-hidden"></div>');
    expect(closed).toContain('<div class="place-search-popup" hidden="">');
  });

  it("GivenNoResultsAFailureOrTheRateLimit_WhenOpen_ThenShowsItsOwnSentenceAndNoList", () => {
    const none = render({ answer: { query: "zzq", result: { ok: true, places: [] } }, open: true });
    expect(text(none)).toContain('No places match "zzq".');
    expect(none).toContain('aria-expanded="false"');
    expect(none).toContain('role="listbox" aria-label="Places" hidden=""');
    expect(none).toMatch(/<div role="status" class="visually-hidden">No places match/);
    const limited = render({
      answer: { query: "zzq", result: { ok: false, failure: "rate_limited" } },
      open: true,
    });
    expect(limited).toContain('<section class="state-message place-search-message" role="alert">');
    expect(text(limited)).toContain("You've searched a lot in the last minute.");
    expect(limited).toContain('<div role="status" class="visually-hidden"></div>');
    const failed = render({
      answer: { query: "zzq", result: { ok: false, failure: "unavailable" } },
      open: true,
    });
    expect(text(failed)).toContain("Place search isn't working right now.");
  });
});

describe("Use my location", () => {
  it("GivenNoScripts_WhenRendered_ThenTheButtonIsHidden", () => {
    const html = renderToStaticMarkup(
      <UseMyLocationView ready={false} busy={false} message={null} />,
    );
    expect(html).toBe(
      '<div class="use-location"><button type="button" hidden="">Use my location</button></div>',
    );
  });

  it("GivenTheBrowserRefuses_WhenPressed_ThenOnePlainSentenceSaysSo", () => {
    const sentence = locationMessage(LOCATION_REFUSED);
    expect(sentence).toBe(
      "Your browser didn't share your location. Allow it in the browser's settings, or search for a place instead.",
    );
    const html = renderToStaticMarkup(<UseMyLocationView ready busy={false} message={sentence} />);
    expect(html).toContain('<section class="state-message use-location-message" role="alert"><p>');
    expect(text(html)).toBe(`Use my location${sentence}`);
    expect(locationMessage(2)).not.toBe(sentence);
    expect(locationMessage("unsupported")).not.toBe(sentence);
  });

  it("GivenAPosition_WhenOpened_ThenItIsRoundedTo4Decimals", () => {
    expect(roundedPoint(39.115391234, -107.658412)).toEqual({
      latitude: 39.1154,
      longitude: -107.6584,
    });
  });
});

describe("MessageState", () => {
  it("GivenInformation_WhenRendered_ThenItIsOneSentenceWithNoAlert", () => {
    expect(renderToStaticMarkup(<MessageState>Nothing here.</MessageState>)).toBe(
      '<section class="state-message"><p>Nothing here.</p></section>',
    );
  });
});
