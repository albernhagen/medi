// The PR descriptions of the two data workflows (MEDI-939). The `release-note` check reads every
// PR's description, and its code lives in another repo, so these tests hold the rules that
// .github/pull_request_template.md states. Each test runs the workflow's own "Open a PR" script
// with `git`, `jq` and `gh` replaced by shell functions: nothing is pushed and no network is used.
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { URL } from "node:url";
import { describe, expect, test } from "vitest";

const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
const TEMPLATE_HEADINGS = read(".github/pull_request_template.md").match(/^## .+$/gm);

const FAKES = `
git() { :; }
jq() { case "$2" in *'[0]' | .startDate) echo 2026-12-24 ;; *) echo 2026-12-28 ;; esac; }
gh() {
  [ "$1 $2" = "pr create" ] || return 0
  while [ "$#" -gt 1 ]; do
    if [ "$1" = --body ]; then printf '%s' "$2" > body.md; fi
    shift
  done
  echo https://github.com/example/medi/pull/1
}
`;

/** The shell script of the workflow step named "Open a PR with the data". */
function openPrScript(workflow) {
  const step = workflow.split("- name: Open a PR with the data\n")[1].split("\n      - name:")[0];
  return step.split("run: |\n")[1].replace(/^ {10}/gm, "");
}

/** The description that script hands to `gh pr create`. */
function description(workflow) {
  const dir = mkdtempSync(join(tmpdir(), "data-pr-"));
  try {
    execFileSync("bash", ["-c", FAKES + openPrScript(workflow)], {
      cwd: dir,
      env: {
        PATH: process.env.PATH,
        DATA_FILE: "data.json",
        GITHUB_SERVER_URL: "https://github.com",
        GITHUB_REPOSITORY: "example/medi",
        GITHUB_RUN_ID: "123",
        GITHUB_RUN_ATTEMPT: "1",
        GITHUB_OUTPUT: "output",
        GITHUB_STEP_SUMMARY: "summary",
      },
    });
    return readFileSync(join(dir, "body.md"), "utf8");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

const words = (text) => text.split(/\s+/).filter(Boolean).length;

describe.each([
  ["ridge-wind-data", "MEDI-905"],
  ["snow-ratio-data", "MEDI-470"],
])("the description of the %s PR", (name, ticket) => {
  const workflow = read(`.github/workflows/${name}.yml`);
  const body = description(workflow);

  test("starts with the ticket", () => {
    expect(body.split("\n")[0]).toBe(`Ticket: ${ticket}`);
  });

  test.each([
    ["What changed", 25],
    ["How it works", 45],
  ])("has one '%s:' line of at most %i words", (field, limit) => {
    const lines = [...body.matchAll(new RegExp(`^${field}:(.*)$`, "gm"))];
    expect(lines).toHaveLength(1);
    expect(words(lines[0][1])).toBeGreaterThan(0);
    expect(words(lines[0][1])).toBeLessThanOrEqual(limit);
  });

  test("has every heading of the PR template, in order, each with text under it", () => {
    expect(TEMPLATE_HEADINGS).toEqual(
      expect.arrayContaining(["## Summary", "## Risks", "## How verified"]),
    );
    expect(body.match(/^## .+$/gm)).toEqual(TEMPLATE_HEADINGS);
    for (const section of body.split(/^## .+$/m).slice(1)) expect(section.trim()).not.toBe("");
  });

  test("names the days fetched and the run", () => {
    expect(body).toContain("2026-12-24 to 2026-12-28");
    expect(body).toContain("https://github.com/example/medi/actions/runs/123");
  });

  test("puts no workflow expression into the script: run values arrive as env vars", () => {
    expect(openPrScript(workflow)).not.toContain("${{");
  });
});
