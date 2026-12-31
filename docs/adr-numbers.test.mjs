// "ADR-0123" must mean one decision (MEDI-337). Two branches can each take the same next number, and
// git merges both files without a conflict. A failure here means: give the newer one a free number.
import { readdirSync, readFileSync } from "node:fs";
import { URL } from "node:url";
import { expect, test } from "vitest";

const dir = new URL("./architecture/adr/", import.meta.url);
const files = readdirSync(dir).filter((name) => /^\d{4}-.*\.md$/.test(name));

// Both were merged before this test. CODEOWNERS names one of them by its path, so neither moves.
const SHARED_BEFORE = [
  "0124-apply-terraform-from-github-after-andys-approval.md",
  "0124-merge-modes.md",
];

test("no two ADRs share a number", () => {
  const number = (name) => name.slice(0, 4);
  const checked = files.filter((name) => !SHARED_BEFORE.includes(name));
  const shared = checked.filter((name) =>
    files.some((other) => other !== name && number(other) === number(name)),
  );
  expect(shared).toEqual([]);
});

test("each ADR's heading has its file's number", () => {
  const wrong = files.filter((name) => {
    const heading = /^# ADR-(\d{4})/m.exec(readFileSync(new URL(name, dir), "utf8"));
    return heading !== null && heading[1] !== name.slice(0, 4);
  });
  expect(wrong).toEqual([]);
});
