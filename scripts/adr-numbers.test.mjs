// A decision record (ADR) is cited by its number, so two files must not share one.
import { readdirSync } from "node:fs";
import { describe, expect, it } from "vitest";

describe("GivenTheDecisionRecords", () => {
  it("ThenNoNumberIsShared", () => {
    const numbers = readdirSync(`${import.meta.dirname}/../docs/architecture/adr`)
      .filter((name) => name.endsWith(".md"))
      .map((name) => name.slice(0, 4));
    const shared = numbers.filter((number, index) => numbers.indexOf(number) !== index);

    expect(shared).toEqual([]);
  });
});
