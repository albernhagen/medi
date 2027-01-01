// A decision record (ADR) is cited by its number, so two files must not share one.
import { readdirSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Two records took this number before this check existed.
const ALREADY_SHARED = ["0124"];

describe("GivenTheDecisionRecords", () => {
  it("ThenNoNewNumberIsShared", () => {
    const numbers = readdirSync(`${import.meta.dirname}/../docs/architecture/adr`)
      .filter((name) => name.endsWith(".md"))
      .map((name) => name.slice(0, 4));
    const shared = numbers.filter((number, index) => numbers.indexOf(number) !== index);

    expect(shared.filter((number) => !ALREADY_SHARED.includes(number))).toEqual([]);
  });
});
