// What the docs of the practice restore (ADR-0373) must not leave out: they are what a person follows.
import { readFileSync } from "node:fs";
import { URL } from "node:url";
import { expect, test } from "vitest";

const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

// GitHub stops a cancelled run after 5 minutes, sooner than Google may let the copy be deleted.
test.each([
  "runbooks/alerts.md",
  "security/restore-practice.md",
  "security/risks/R-MEDI-598.md",
  "architecture/adr/0373-practice-a-database-restore-from-github.md",
])("%s says that a cancelled run can leave the copy behind", (path) => {
  expect(read(path)).toMatch(/cancelled .*can (also )?leave the (full )?copy behind/);
});

test("the runbook has a backup checked before it gives the commands that delete the live database", () => {
  const section = read("runbooks/alerts.md").split("### Bring the live database back")[1];
  const [list, destroy] = section.match(/```sh\n[\s\S]*?```/g);
  expect(list).toContain("backups list");
  expect(list).not.toContain("gcloud firestore databases");
  expect(destroy).toContain("databases delete --database='(default)'");
  const between = section.slice(section.indexOf(list) + list.length, section.indexOf(destroy));
  expect(between).toContain("`READY` backup from before the damage");
  expect(between).toContain("(#practice-it)");
});
