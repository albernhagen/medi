// What a PR's plan may print in a public log (ADR-0112). terraform is a stand-in; needs bash.
import { spawnSync } from "node:child_process";
import { chmodSync, copyFileSync, existsSync, mkdtempSync, writeFileSync } from "node:fs";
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
    '#!/usr/bin/env bash\n[ "$1" = init ] || { cat "$STUB/plan"; exit "$RC"; }\n',
  );
  chmodSync(join(dir, "terraform"), 0o755);
});

function run(plan, rc = 0) {
  writeFileSync(join(dir, "plan"), plan);
  return spawnSync("bash", [join(dir, "plan-summary.sh")], {
    encoding: "utf8",
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      STUB: dir,
      RC: `${rc}`,
      TFVARS: 'alert_email = "me@example.com"',
      STATE_BUCKET: "b",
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
