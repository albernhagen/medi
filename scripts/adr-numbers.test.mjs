// A decision record (ADR) is cited by its number, so two files must not share one.
import { execFileSync } from "node:child_process";
import { basename } from "node:path";
import { describe, expect, it } from "vitest";

describe("GivenTheDecisionRecords", () => {
  it("ThenNoNumberIsShared", () => {
    // Asks git, not the folder: agent sandboxes leave empty, git-excluded stand-ins there.
    const files = execFileSync(
      "git",
      ["ls-files", "--cached", "--others", "--exclude-standard", "docs/architecture/adr"],
      { cwd: `${import.meta.dirname}/..`, encoding: "utf8" },
    ).split("\n");
    const numbers = files
      .filter((name) => name.endsWith(".md"))
      .map((name) => basename(name).slice(0, 4));
    const shared = numbers.filter((number, index) => numbers.indexOf(number) !== index);

    expect(numbers).not.toEqual([]);
    expect(shared).toEqual([]);
  });
});
