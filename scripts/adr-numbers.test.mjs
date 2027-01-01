// A decision record (ADR) is cited by its number, so two files must not share one.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { describe, expect, it } from "vitest";

// A git hook can set GIT_DIR and the like, which would point git at another repository.
const env = Object.fromEntries(
  Object.entries(process.env).filter(([name]) => !name.startsWith("GIT_")),
);
const git = (cwd, ...args) => execFileSync("git", args, { cwd, env, encoding: "utf8" });

function adrNumbers(root) {
  // Asks git, not the folder: agent sandboxes leave empty, git-excluded stand-ins there.
  // -z: without it git puts a non-ASCII name in quotes, and the ".md" filter below drops it.
  const files = git(
    root,
    "ls-files",
    "-z",
    "--cached",
    "--others",
    "--exclude-standard",
    "docs/architecture/adr",
  ).split("\0");
  return files.filter((name) => name.endsWith(".md")).map((name) => basename(name).slice(0, 4));
}

const shared = (numbers) => numbers.filter((number, index) => numbers.indexOf(number) !== index);

describe("GivenTheDecisionRecords", () => {
  it("ThenNoNumberIsShared", () => {
    const numbers = adrNumbers(`${import.meta.dirname}/..`);

    expect(numbers).not.toEqual([]);
    expect(shared(numbers)).toEqual([]);
  });

  it("ThenANonAsciiFileNameIsCounted", () => {
    const root = mkdtempSync(join(tmpdir(), "adr-numbers-"));
    try {
      git(root, "init", "--quiet");
      // Git's default, set here so a developer's own config can't hide the quoting.
      git(root, "config", "core.quotePath", "true");
      const folder = join(root, "docs/architecture/adr");
      mkdirSync(folder, { recursive: true });
      writeFileSync(join(folder, "0001-snow.md"), "");
      writeFileSync(join(folder, "0001-québec-snow.md"), "");

      expect(shared(adrNumbers(root))).toEqual(["0001"]);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
});
