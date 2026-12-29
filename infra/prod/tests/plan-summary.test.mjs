// What a PR's plan may print in a public log (ADR-0112), and when it applies (ADR-0124). terraform is a stand-in; needs bash.
import { spawnSync } from "node:child_process";
import {
  chmodSync,
  copyFileSync,
  existsSync,
  mkdtempSync,
  readFileSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test } from "vitest";

let dir;

beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "plan-summary-"));
  const script = fileURLToPath(new URL("../plan-summary.sh", import.meta.url));
  copyFileSync(script, join(dir, "plan-summary.sh"));
  writeFileSync(
    join(dir, "terraform"),
    `#!/usr/bin/env bash
case "$1" in
  plan) echo "$*" > "$STUB/flags"; cat "$STUB/plan"; exit "$RC" ;;
  apply)
    touch "$STUB/applied"
    if [ -n "\${APPLY_FAILS:-}" ]; then printf '│ Error: Bad "hunter2"\\n│   hunter2\\n'; exit 1; fi
    echo "Apply complete! Resources: 1 added, 0 changed, 0 destroyed." ;;
esac
`,
  );
  chmodSync(join(dir, "terraform"), 0o755);
});

function run(plan, rc = 0, mode = "pr", env = {}) {
  writeFileSync(join(dir, "plan"), plan);
  return spawnSync("bash", [join(dir, "plan-summary.sh"), mode], {
    encoding: "utf8",
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      STUB: dir,
      RC: `${rc}`,
      TFVARS: 'alert_email = "me@example.com"',
      STATE_BUCKET: "b",
      GITHUB_OUTPUT: join(dir, "output"),
      ...env,
    },
  });
}

test("prints the counts and the names, never a value", () => {
  const { status, stdout } = run(`
  # google_x.a will be updated in-place
  ~ resource "google_x" "a" {
      ~ email = "old@example.com" -> "me@example.com"
    }
  # google_x.b must be replaced
  # google_x.d["me@example.com"] will be created
  # google_x.e["web"] will be destroyed
  # google_x.c[0] has moved to google_x.c

Plan: 1 to add, 1 to change, 1 to destroy.
`);
  expect(status).toBe(0);
  expect(stdout.trim().split("\n")).toEqual([
    "::notice title=Terraform plan::Plan: 1 to add, 1 to change, 1 to destroy.",
    "google_x.a will be updated in-place",
    "google_x.b must be replaced",
    'google_x.d["..."] will be created',
    'google_x.e["web"] will be destroyed',
    "google_x.c[0] has moved to google_x.c",
  ]);
  expect(existsSync(join(dir, "terraform.tfvars"))).toBe(false);
});

test("says so when nothing changes", () => {
  expect(run("No changes. Your infrastructure matches.\n").stdout).toContain("::No changes.");
});

test("a plan that changes only outputs says so", () => {
  const { status, stdout } = run('Changes to Outputs:\n  + a = "secret"\n');
  expect(status).toBe(0);
  expect(stdout.trim()).toBe("::notice title=Terraform plan::Only outputs change.");
});

test("a failed plan prints the headline without what it quotes", () => {
  const { status, stdout } = run(
    '│ Error: Bad value "hunter2" for me@example.com\n│   hunter2\n',
    1,
  );
  expect(status).toBe(1);
  expect(stdout).toContain('::error::Error: Bad value "..." for ...');
  expect(stdout).not.toMatch(/hunter2|me@/);
});

test("never touches a real terraform.tfvars", () => {
  writeFileSync(join(dir, "terraform.tfvars"), "real");
  expect(run("No changes.\n").status).toBe(2);
  expect(existsSync(join(dir, "terraform.tfvars"))).toBe(true);
});

const plan = `
  # google_secret_manager_secret_version.runtime_settings["medi-web"] must be replaced

Plan: 1 to add, 0 to change, 1 to destroy.
`;
const approved = `Plan: 1 to add, 0 to change, 1 to destroy.
google_secret_manager_secret_version.runtime_settings["medi-web"] must be replaced`;
const output = () => readFileSync(join(dir, "output"), "utf8");
const applied = () => existsSync(join(dir, "applied"));

test("a PR's plan never asks what is live; the check on main does", () => {
  run(plan);
  expect(readFileSync(join(dir, "flags"), "utf8")).toContain("-refresh=false");
  run(plan, 0, "check");
  expect(readFileSync(join(dir, "flags"), "utf8")).not.toContain("-refresh=false");
});

test("check hands on the plan to approve, and never applies", () => {
  expect(run(plan, 0, "check").status).toBe(0);
  expect(output()).toBe(`needed=true\nplan<<END_OF_PLAN\n${approved}\nEND_OF_PLAN\n`);
  expect(applied()).toBe(false);
});

test("the summary to approve points out changes to who can do what", () => {
  const summary = join(dir, "summary");
  run(
    "  # google_project_iam_member.applier will be created\n  # google_x.a will be created\n",
    0,
    "check",
    {
      GITHUB_STEP_SUMMARY: summary,
    },
  );
  expect(readFileSync(summary, "utf8")).toMatch(
    /who can do what.*approve: google_project_iam_member\.applier\n$/,
  );
});

test("check needs no approval when nothing changes", () => {
  run("No changes. Your infrastructure matches.\n", 0, "check");
  expect(output()).toContain("needed=false");
});

test("apply goes on with the approved plan, and says that settings changed", () => {
  const { status, stdout } = run(plan, 0, "apply", { APPROVED: approved });
  expect(status).toBe(0);
  expect(stdout).toContain("Apply complete!");
  expect(applied()).toBe(true);
  expect(output()).toContain("settings=true");
});

test("apply goes on when only outputs change", () => {
  expect(
    run("Changes to Outputs:\n", 0, "apply", { APPROVED: "Only outputs change." }).status,
  ).toBe(0);
  expect(applied()).toBe(true);
});

test.each([
  ["another plan than the approved one", { APPROVED: `${approved}\ngoogle_x.a will be destroyed` }],
  ["no approved plan", {}],
])("apply stops with %s", (_, env) => {
  expect(run(plan, 0, "apply", env).status).toBe(1);
  expect(applied()).toBe(false);
});

test("apply starts no deploy when no settings changed", () => {
  const other = "  # google_x.a will be created\nPlan: 1 to add, 0 to change, 0 to destroy.\n";
  const APPROVED = "Plan: 1 to add, 0 to change, 0 to destroy.\ngoogle_x.a will be created";
  expect(run(other, 0, "apply", { APPROVED }).status).toBe(0);
  expect(applied()).toBe(true);
  expect(existsSync(join(dir, "output"))).toBe(false);
});

test("a failed apply starts no deploy and prints only the headline", () => {
  const { status, stdout } = run(plan, 0, "apply", { APPROVED: approved, APPLY_FAILS: "1" });
  expect(status).toBe(1);
  expect(stdout).toContain('::error::Error: Bad "..."');
  expect(stdout).not.toContain("hunter2");
  expect(existsSync(join(dir, "output"))).toBe(false);
});

test("a failed check hands on nothing to approve", () => {
  expect(run('│ Error: Bad "hunter2"\n', 1, "check").status).toBe(1);
  expect(existsSync(join(dir, "output"))).toBe(false);
});
