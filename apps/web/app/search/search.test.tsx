import { NextRequest } from "next/server";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SignedOutError } from "../../lib/medi-api-client";
import { searchWithToken } from "./load";
import type { Place, PlaceSearchSource } from "./places";
import { GET, searchStatus } from "./places/route";
import { SearchResultsView } from "./results-view";

const pass: Place = {
  name: "Red Mountain Pass",
  kind: "pass",
  region: "San Juan County, Colorado, United States",
  latitude: 37.8986,
  longitude: -107.7123,
  official: false,
};

const text = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&amp;/g, "&");

describe("SearchResultsView (/search without JavaScript)", () => {
  it("GivenPlaces_WhenRendered_ThenListsEachAsALinkToItsForecast", () => {
    const html = renderToStaticMarkup(
      <SearchResultsView query="red mountain" result={{ ok: true, places: [pass] }} />,
    );
    expect(html).toContain(
      '<a href="/forecast?latitude=37.8986&amp;longitude=-107.7123&amp;name=Red+Mountain+Pass">',
    );
    expect(text(html)).toContain("1 place matches “red mountain”.");
    expect(text(html)).toContain("Red Mountain Passpass, San Juan County, Colorado, United States");
  });

  const molas: Place = {
    ...pass,
    name: "Molas Pass",
    region: "San Juans, Colorado, United States",
    latitude: 37.7383,
    longitude: -107.698,
    official: true,
  };

  it("GivenBothKinds_WhenRendered_ThenMediPlacesComeFirstUnderTheirOwnHeading", () => {
    const html = renderToStaticMarkup(
      <SearchResultsView query="pass" result={{ ok: true, places: [molas, pass] }} />,
    );
    expect(html.match(/<h2>.*?<\/h2>|<a href="[^"]*">/g)).toEqual([
      "<h2>Medi places</h2>",
      '<a href="/forecast?latitude=37.7383&amp;longitude=-107.698&amp;name=Molas+Pass">',
      "<h2>Other map results</h2>",
      '<a href="/forecast?latitude=37.8986&amp;longitude=-107.7123&amp;name=Red+Mountain+Pass">',
    ]);
    expect(text(html)).toContain("2 places match “pass”.");
  });

  it("GivenOnlyMapResults_WhenRendered_ThenTheyHaveNoHeading", () => {
    const html = renderToStaticMarkup(
      <SearchResultsView query="red" result={{ ok: true, places: [pass] }} />,
    );
    expect(html).not.toContain("<h2>");
  });

  it("GivenTheMapCouldNotBeSearched_WhenRendered_ThenTheMapPartSaysSo", () => {
    const html = renderToStaticMarkup(
      <SearchResultsView
        query="molas"
        result={{ ok: true, places: [molas], mapUnavailable: true }}
      />,
    );
    expect(text(html)).toMatch(
      /Medi placesMolas Pass.*Other map resultsSearch of the wider map isn't working right now\. Try again in a few minutes\.$/,
    );
  });

  it("GivenNoResultsAFailureOrTheRateLimit_WhenRendered_ThenEachShowsItsOwnSentence", () => {
    const render = (result: Parameters<typeof SearchResultsView>[0]["result"]) =>
      renderToStaticMarkup(<SearchResultsView query="zzq" result={result} />);
    const none = render({ ok: true, places: [] });
    const failed = render({ ok: false, failure: "unavailable" });
    const limited = render({ ok: false, failure: "rate_limited" });
    expect(text(none)).toContain('No places match "zzq".');
    expect(none).not.toContain('role="alert"');
    expect(text(failed)).toContain("Place search isn't working right now.");
    expect(failed).toContain('role="alert"');
    expect(text(limited)).toContain("You've searched a lot in the last minute.");
    expect(none).not.toContain("<a href");
  });

  it("GivenATooShortQuery_WhenRendered_ThenAsksForMore", () => {
    const html = renderToStaticMarkup(
      <SearchResultsView query="r" result={{ ok: true, places: [] }} />,
    );
    expect(text(html)).toContain("Type at least 2 letters");
  });
});

describe("searchWithToken", () => {
  const source = (search: PlaceSearchSource["searchPlaces"]) => {
    const searchPlaces = vi.fn(search);
    return { searchPlaces, make: vi.fn(() => ({ searchPlaces })) };
  };

  it("GivenASession_WhenSearching_ThenAsksTheApiWithItsToken", async () => {
    const { searchPlaces, make } = source(async () => ({ ok: true, places: [pass] }));
    expect(await searchWithToken("token-1", "red", make)).toEqual({ ok: true, places: [pass] });
    expect(make).toHaveBeenCalledWith("token-1");
    expect(searchPlaces).toHaveBeenCalledWith("red");
  });

  it("GivenNoSessionOrAShortQuery_WhenSearching_ThenTheApiIsNotAsked", async () => {
    const { make } = source(async () => ({ ok: true, places: [pass] }));
    expect(await searchWithToken(undefined, "red", make)).toEqual({
      ok: false,
      failure: "signed_out",
      reason: "expired",
    });
    expect(await searchWithToken("t", "r", make)).toEqual({ ok: true, places: [] });
    expect(make).not.toHaveBeenCalled();
  });

  it("GivenTheApiRefusesTheSession_WhenSearching_ThenItIsSignedOut", async () => {
    const { make } = source(async () => {
      throw new SignedOutError("not-invited");
    });
    expect(await searchWithToken("t", "red", make)).toEqual({
      ok: false,
      failure: "signed_out",
      reason: "not-invited",
    });
  });
});

describe("GET /search/places", () => {
  it("GivenNoSessionCookie_WhenAsked_ThenAnswers401WithoutCallingTheApi", async () => {
    const response = await GET(new NextRequest("http://medi.test/search/places?q=red"));
    expect(response.status).toBe(401);
    expect(await response.json()).toEqual({ ok: false, failure: "signed_out" });
    expect(response.headers.get("cache-control")).toBe("private, no-store");
  });

  it("GivenEachAnswer_WhenSent_ThenOnlyALostSessionIsNot200", () => {
    expect(searchStatus({ ok: true, places: [] })).toBe(200);
    expect(searchStatus({ ok: false, failure: "rate_limited" })).toBe(200);
    expect(searchStatus({ ok: false, failure: "unavailable" })).toBe(200);
    expect(searchStatus({ ok: false, failure: "signed_out", reason: "expired" })).toBe(401);
  });
});
