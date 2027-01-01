// Renaming a decision record (ADR) must not leave a link to its old file name in the docs.
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { expect, test } from "vitest";

const DOCS = import.meta.dirname;

test("every link to a decision record in the docs opens a file", () => {
  const links = readdirSync(DOCS, { recursive: true })
    .filter((name) => name.endsWith(".md"))
    .flatMap((name) => {
      const file = resolve(DOCS, name);
      const found = readFileSync(file, "utf8").matchAll(/\]\(([^)\s#:]+\.md)/g);
      return [...found].map(([, link]) => ({ name, link, target: resolve(dirname(file), link) }));
    })
    .filter(({ target }) => /\/docs\/architecture\/adr\/\d{4}-[^/]+$/.test(target));

  expect(links.length).toBeGreaterThan(0);
  const broken = links.filter(({ target }) => !existsSync(target));
  expect(broken.map(({ name, link }) => `docs/${name} links to ${link}`)).toEqual([]);
});
