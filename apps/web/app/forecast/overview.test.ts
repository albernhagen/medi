import { describe, expect, it } from "vitest";
import { toApiAvalancheForecast } from "../../lib/medi-api-client";
import { bandRow, toProblems, type ApiAvalancheForecast } from "./avalanche-forecast";
import {
  aspectRange,
  avalancheWarningLines,
  dangerWord,
  problemFacts,
  weatherWarningLines,
} from "./overview";
import { sampleAvalancheBody, sampleTownForecastBody } from "./sample";

const ZONE = "America/Denver";
const at = (...aspects: string[]) => new Set(aspects.map((aspect) => `${aspect} upper`));

describe("aspectRange", () => {
  it.each([
    [["northwest", "north", "northeast", "east"], "northwest to east"],
    [["north", "northeast"], "north and northeast"],
    [["northwest", "north"], "northwest and north"],
    [["south"], "south"],
    [["north", "northeast", "east", "southwest"], "north to east, southwest"],
  ])("Given%s_ThenEachStretchGoesClockwise", (aspects, words) => {
    expect(aspectRange(at(...aspects))).toBe(words);
  });

  it("GivenEveryAspectAcrossTheBands_ThenAllAspects_AndNoneIsNull", () => {
    const north = ["northwest", "north", "northeast", "east"].map((a) => `${a} upper`);
    const south = ["southeast", "south", "southwest", "west"].map((a) => `${a} lower`);
    expect(aspectRange(new Set([...north, ...south]))).toBe("all aspects");
    expect(aspectRange(new Set())).toBeNull();
  });
});

describe("problemFacts", () => {
  const problem = {
    name: "Wind Slab",
    rank: 1,
    likelihood: "veryLikely",
    size: { min: 1, max: 2 },
    locations: ["north upper", "northeast upper", "east middle"],
    discussion: "",
  };
  const facts = (change: object) => problemFacts(toProblems([{ ...problem, ...change }])[0]!);

  it("GivenEveryFact_ThenLikelihoodSizeAndAspects", () => {
    expect(facts({})).toBe("Very likely, size 1 to 2, north to east");
  });

  it("GivenAMissingFact_ThenOnlyItIsLeftOut", () => {
    expect(facts({ likelihood: null })).toBe("Size 1 to 2, north to east");
    expect(facts({ size: null, locations: [] })).toBe("Very likely");
    expect(facts({ likelihood: null, size: null, locations: [] })).toBe("");
  });
});

describe("dangerWord", () => {
  const word = (level: number | null, display?: string) =>
    dangerWord(bandRow("upper", { level, ...(display ? { display } : {}) }, "Alpine"));

  it("GivenARating_ThenTheWordWithoutTheNumberOnItsChip", () => {
    expect(word(4)).toBe("High");
    expect(word(3, "3 - Considerable")).toBe("Considerable");
    expect(word(2, "Moderate")).toBe("Moderate");
    expect(word(2, "2")).toBe("Moderate");
  });

  it("GivenNoRating_ThenTheCentersOwnWords", () => {
    expect(word(null)).toBe("No rating");
    expect(word(null, "Early Season")).toBe("Early Season");
  });
});

describe("the warning lines", () => {
  const forecast = (change: Partial<ApiAvalancheForecast>): ApiAvalancheForecast => ({
    ...toApiAvalancheForecast(sampleAvalancheBody())!,
    notices: [
      { kind: "warning", content: "<p>Stay out.</p>" },
      { kind: "info", content: "<p>A note.</p>" },
    ],
    ...change,
  });

  it("GivenAWeatherAlert_ThenItsNameAndWhenItEnds", () => {
    const [alert] = sampleTownForecastBody().alerts.items;
    expect(weatherWarningLines([alert!], "America/Vancouver")).toEqual([
      { title: "Snowfall warning", runs: "until Fri, Feb 20, 1:30 PM PST" },
    ]);
    expect(weatherWarningLines([{ ...alert!, expiresAt: null }], ZONE)[0]?.runs).toBe(
      "Environment Canada gave no expiry time",
    );
  });

  it("GivenAnAvalancheWarning_ThenItsNameAndTheForecastsEnd_AndANoteIsNotOne", () => {
    expect(avalancheWarningLines(forecast({}), ZONE)).toEqual([
      {
        title: "Avalanche warning",
        runs: "with the forecast that runs until Fri, Feb 20, 4:30 PM MST",
      },
    ]);
  });

  it("GivenTheForecastHasEnded_ThenTheWarningStillShowsWithNoEnd", () => {
    expect(avalancheWarningLines(forecast({ expired: true }), ZONE)).toEqual([
      { title: "Avalanche warning", runs: null },
    ]);
    expect(avalancheWarningLines(forecast({ expiresAt: null }), ZONE)[0]?.runs).toBeNull();
  });
});
