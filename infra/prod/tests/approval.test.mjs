// When an approved Terraform apply still goes through after newer merges (ADR-0280). Runs the scripts of
// terraform-apply.yml, in its order, in real git repos. terraform is a stand-in; needs bash, git and perl.
import { execFileSync, spawnSync } from "node:child_process";
import {
  cpSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test, vi } from "vitest";

// Each test here starts many git, bash and node processes: about 4 s each on GitHub, too close to the
// 5 s default (MEDI-799). This applies to this file only; approval-time-limit.test.mjs checks it.
vi.setConfig({ testTimeout: 60_000, hookTimeout: 60_000 });

const repo = fileURLToPath(new URL("../../../", import.meta.url));
const workflow = readFileSync(join(repo, ".github/workflows/terraform-apply.yml"), "utf8");
const jobs = workflow.split(/^ {2}(?=live-plan:|apply:)/m);
const steps = (job) =>
  [
    ...jobs
      .find((text) => text.startsWith(`${job}:`))
      .matchAll(/run: (infra\/prod\/(?:refuse-stale|use-newest-main|plan-summary)\.sh.*)/g),
  ].map(([, command]) => command);

// Plans one resource from main.tf's `v = ` line and the rules, minus what firestore.tf takes out of them.
const [, pattern] = readFileSync(join(repo, "infra/prod/firestore.tf"), "utf8").match(
  /firestore\.rules"\), "\/\(\?m\)(.+)\/", ""\)/,
);
const terraform = `#!/usr/bin/env node
const { readFileSync, writeFileSync } = require("node:fs");
const code = readFileSync("main.tf", "utf8");
const rules = readFileSync("../../firestore.rules", "utf8")
  .replace(new RegExp(${JSON.stringify(pattern.replaceAll("\\\\", "\\"))}, "gm"), "");
const after = { v: code.match(/^v = (.*)$/m)[1], rules };
if (process.argv[2] === "plan")
  console.log("  # google_x.a will be updated in-place\\nPlan: 0 to add, 1 to change, 0 to destroy.");
if (process.argv[2] === "show")
  console.log(JSON.stringify({
    resource_changes: [{ address: "google_x.a", change: { actions: ["update"], before: {}, after } }],
    configuration: { root_module: { resources: [{ address: "google_x.a" }] } },
  }));
if (process.argv[2] === "apply") writeFileSync(process.env.STUB + "/applied", code);
`;

const RULES = "// a comment\nallow read: if false;\n";
let dir;
let origin;

// Without the variables a git hook sets, which would point these commands at the real repo.
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith("GIT_")));
const git = (cwd, ...args) =>
  execFileSync(
    "git",
    ["-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", ...args],
    { cwd, env },
  );

function merge(files) {
  for (const [path, text] of Object.entries(files)) writeFileSync(join(origin, path), text);
  git(origin, "add", "-A");
  git(origin, "commit", "-q", "-m", "merge");
}

const applied = () =>
  existsSync(join(dir, "applied")) ? readFileSync(join(dir, "applied"), "utf8") : null;

// Runs one job's scripts from a checkout of `commit`, which actions/checkout makes for every job.
function run(job, commit, APPROVED = "") {
  const checkout = mkdtempSync(join(dir, "job-"));
  git(checkout, "init", "-q");
  git(checkout, "remote", "add", "origin", `file://${origin}`);
  git(checkout, "fetch", "-q", "--depth=1", "origin", commit);
  git(checkout, "checkout", "-q", "--detach", "FETCH_HEAD");
  const GITHUB_OUTPUT = join(dir, "output");
  rmSync(GITHUB_OUTPUT, { force: true });
  let log = "";
  for (const step of steps(job)) {
    const { status, stdout, stderr } = spawnSync("bash", ["-ec", step], {
      cwd: checkout,
      encoding: "utf8",
      env: {
        ...env,
        PATH: `${join(dir, "bin")}:${env.PATH}`,
        STUB: dir,
        TFVARS: "a = 1",
        STATE_BUCKET: "b",
        GITHUB_OUTPUT,
        GITHUB_STEP_SUMMARY: join(dir, "summary"),
        APPROVED,
      },
    });
    log += stdout + stderr;
    if (status !== 0) return { ok: false, log };
  }
  const plan = existsSync(GITHUB_OUTPUT)
    ? readFileSync(GITHUB_OUTPUT, "utf8").match(/END_OF_PLAN\n([^]*)\nEND_OF_PLAN/)?.[1]
    : undefined;
  return { ok: true, log, plan };
}

// A run whose plan Andy approved, still waiting to start.
function approvedRun() {
  const commit = git(origin, "rev-parse", "HEAD").toString().trim();
  const { ok, plan } = run("live-plan", commit);
  expect(ok).toBe(true);
  return { apply: () => run("apply", commit, plan), again: () => run("live-plan", commit) };
}

beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "approval-"));
  origin = join(dir, "origin");
  mkdirSync(join(origin, "infra/prod"), { recursive: true });
  mkdirSync(join(dir, "bin"));
  writeFileSync(join(dir, "bin/terraform"), terraform, { mode: 0o755 });
  for (const file of readdirSync(join(repo, "infra/prod")).filter((f) => /\.(sh|mjs)$/.test(f)))
    cpSync(join(repo, "infra/prod", file), join(origin, "infra/prod", file));
  git(origin, "init", "-q", "-b", "main");
  git(origin, "config", "uploadpack.allowAnySHA1InWant", "true"); // as GitHub does
  merge({ "infra/prod/main.tf": "v = 1\n", "firestore.rules": RULES });
});

test("an approval survives when only whole comment lines in firestore.rules changed", () => {
  const { apply } = approvedRun();
  merge({ "firestore.rules": `// another\n  // and one more\n${RULES}` });
  expect(apply().ok).toBe(true);
  expect(applied()).toBe("v = 1\n");
});

test("an approval survives newer code with the same plan, and the newest code is applied", () => {
  const { apply } = approvedRun();
  merge({ "infra/prod/main.tf": "# tidier\nv = 1\n" });
  expect(apply().ok).toBe(true);
  expect(applied()).toBe("# tidier\nv = 1\n");
});

test.each([
  ["value", { "infra/prod/main.tf": "v = 2\n" }],
  ["rule", { "firestore.rules": "// a comment\nallow read;\n" }],
])("a newer %s is refused until Andy approves the newest plan", (_, files) => {
  const { apply } = approvedRun();
  merge(files);
  const refused = apply();
  expect(refused.ok).toBe(false);
  expect(refused.log).toContain("newest Terraform apply run");
  expect(applied()).toBe(null);
  expect(approvedRun().apply().ok).toBe(true);
  expect(applied()).toBe(files["infra/prod/main.tf"] ?? "v = 1\n");
});

test("running an old run again never puts its infrastructure back", () => {
  const old = approvedRun();
  merge({ "infra/prod/main.tf": "v = 2\n" });
  approvedRun().apply();
  expect(old.again().ok).toBe(false);
  expect(old.apply().ok).toBe(false);
  expect(applied()).toBe("v = 2\n");
});
