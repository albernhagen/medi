// A merged decision record (ADR) keeps its text, so only its status can tell a reader that a later one
// changed a rule in it (AGENTS.md, Architecture, Decisions).
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, it } from "vitest";

const folder = join(import.meta.dirname, "../docs/architecture/adr");

const records = readdirSync(folder)
  .filter((name) => /^\d{4}-.*\.md$/.test(name))
  .map((name) => {
    const text = readFileSync(join(folder, name), "utf8");
    return {
      number: name.slice(0, 4),
      status: /^status:.*$/m.exec(text)?.[0] ?? "",
      // The line under the title, such as "Amends [ADR-0189](…) (…) and [ADR-0273](…) (…)."
      amends: /^Amends \[ADR-.*$/m.exec(text)?.[0] ?? "",
    };
  });

it("GivenARecordThatAmendsOthers_ThenTheStatusOfEachNamesIt (MEDI-907)", () => {
  const missing = records.flatMap(({ number, amends }) =>
    records
      .filter((old) => amends.includes(`[ADR-${old.number}]`))
      .filter((old) => !old.status.includes(`ADR-${number}`))
      .map((old) => `ADR-${old.number} doesn't name ADR-${number}`),
  );

  // The one from before this check.
  expect(missing).toEqual(["ADR-0068 doesn't name ADR-0102"]);
});
