// Each risk in docs/security/risks/ is its own file, in the format the weekly security review
// reads. Risks written before that folder existed are still table rows in the feature's file.
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { URL } from "node:url";
import { expect, test } from "vitest";

const here = (path) => new URL(path, import.meta.url);
const read = (path) => readFileSync(here(path), "utf8");
const markdownIn = (path) => readdirSync(here(path)).filter((name) => name.endsWith(".md"));

test.each(markdownIn("./risks/"))("%s has the front matter and paragraphs of a risk", (name) => {
  const id = name.replace(/\.md$/, "");
  const [, frontMatter, body] = /^---\n([\s\S]*?)\n---\n([\s\S]*)$/.exec(read(`./risks/${name}`));
  expect(id).toMatch(/^R-[A-Z]+-\d+(-\d+)?$/);
  expect(frontMatter.split("\n")).toContain(`id: ${id}`);
  expect(frontMatter).toMatch(/^severity: (critical|high|medium|low)$/m);
  expect(frontMatter).toMatch(/^status: (open|mitigated|accepted|closed)$/m);
  expect(frontMatter).toMatch(/^owner: \S/m);
  expect(body).toMatch(/^\*\*Risk:\*\* \S/m);
  expect(body).toMatch(/^\*\*Mitigation \/ next step:\*\* \S/m);
});

test.each(markdownIn("./"))("%s links only to risk files that exist", (name) => {
  const links = [...read(`./${name}`).matchAll(/\]\((risks\/[^)#]+)/g)].map(([, path]) => path);
  expect(links.filter((path) => !existsSync(here(path)))).toEqual([]);
});

test.each([
  ["area-history", ["R-MEDI-683", "R-MEDI-683-2", "R-MEDI-683-3"]],
  ["admin-status", ["R-MEDI-609"]],
])("the %s risks are files, not table rows", (area, ids) => {
  const page = read(`./${area}.md`);
  expect(page).not.toMatch(/^\|\s*R-/m);
  for (const id of ids) {
    expect(page).toContain(`](risks/${id}.md)`);
  }
});

test("the risk of the owner's CAIC switch is a file, not a table row", () => {
  const page = read("./caic-regional-discussion.md");
  expect(page).not.toMatch(/^\|\s*R-MEDI-607\s*\|/m);
  expect(markdownIn("./risks/")).toContain("R-MEDI-607.md");
  for (const name of ["./caic-regional-discussion.md", "./invites.md"]) {
    expect(read(name)).toContain("[R-MEDI-607](risks/R-MEDI-607.md)");
  }
});
