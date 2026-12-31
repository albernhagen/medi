// Keeps per-feature entries out of the docs every pull request shares, where they cause merge
// conflicts (MEDI-508). A failure here means: move the text to the feature's own file.
import { readFileSync } from "node:fs";
import { URL } from "node:url";
import { expect, test } from "vitest";

const MAX_LINE = 1000; // Paragraphs are written on one line, so a line is a paragraph.
const lines = (path) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8").split(/\r?\n/);

// A heading, table header, list entry or risk ID that starts a list of entry points or risks.
const FEATURE_ENTRY = [
  /^#+ .*\b(entry points?|risks?)\b/i,
  /^\|\s*(entry point|risk|id)\s*\|/i,
  /^\s*[-*] \*\*entry point/i,
  /^(\||\s*[-*])\s*[*`]*R(\d|-[A-Z])/,
];
const isFeatureEntry = (line) => FEATURE_ENTRY.some((pattern) => pattern.test(line));

test.each([
  "## Trust boundaries and entry points",
  "| Entry point | Who can reach it | Authn/authz | Notes |",
  "- **Entry point:** Go API (`apps/api`, ADR-0006)",
  "## Open risks",
  "| ID  | Risk | Severity |",
  "| R3  | No per-client limit before sign-in | low |",
  "- **R-MEDI-508:** a new risk",
])("knows a feature's entry when it sees one: %s", (line) => {
  expect(isFeatureEntry(line)).toBe(true);
});

test("the threat model lists no entry points or risks: they go in docs/security/<feature>.md", () => {
  expect(lines("docs/security/threat-model.md").filter(isFeatureEntry)).toEqual([]);
});

test.each(["docs/architecture/overview.md", "docs/features/areas-dashboard.md"])(
  `%s has no paragraph over ${MAX_LINE} characters`,
  (path) => {
    const long = lines(path).filter((line) => line.length > MAX_LINE);
    expect(long.map((line) => `${line.length} characters: ${line.slice(0, 80)}`)).toEqual([]);
  },
);
