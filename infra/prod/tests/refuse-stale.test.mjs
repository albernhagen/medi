// An old Terraform run must not undo newer infrastructure. Uses real git repos; needs bash and git.
import { execFileSync, spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test } from "vitest";

const script = fileURLToPath(new URL("../refuse-stale.sh", import.meta.url));
let origin;
let job;

// Without the variables a git hook sets, which would point these commands at the real repo.
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith("GIT_")));
const git = (cwd, ...args) =>
  execFileSync(
    "git",
    ["-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", ...args],
    { cwd, env },
  );

function merge(path, text) {
  mkdirSync(dirname(join(origin, path)), { recursive: true });
  writeFileSync(join(origin, path), text);
  git(origin, "add", "-A");
  git(origin, "commit", "-q", "-m", path);
}

const run = () => spawnSync("bash", [script], { cwd: job, env, encoding: "utf8" });

beforeEach(() => {
  const dir = mkdtempSync(join(tmpdir(), "refuse-stale-"));
  origin = join(dir, "origin");
  job = join(dir, "job");
  mkdirSync(origin);
  git(origin, "init", "-q", "-b", "main");
  merge("infra/prod/main.tf", "old");
  merge("firestore.rules", "old");
  git(dir, "clone", "-q", "--depth=1", `file://${origin}`, job); // as actions/checkout does
});

test("the newest commit may apply", () => {
  expect(run().status).toBe(0);
});

test("so may one that only the app has moved past", () => {
  merge("apps/web/page.tsx", "new");
  merge("infra/prod/tests/services.tftest.hcl", "new");
  expect(run().status).toBe(0);
});

test.each([
  "infra/prod/main.tf",
  "infra/prod/spending-stop.workflow.yaml",
  "infra/prod/.terraform.lock.hcl",
  "infra/modules/x/main.tf",
  "firestore.rules",
  ".terraform-version",
])("newer %s stops it", (path) => {
  merge(path, "new");
  const { status, stdout } = run();
  expect(status).toBe(1);
  expect(stdout).toContain(path);
});
