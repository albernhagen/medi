// What a PR's plan may print in a public log (ADR-0112), and when it applies (ADR-0124). terraform is a stand-in; needs bash.
import { spawnSync } from "node:child_process";
import {
  chmodSync,
  copyFileSync,
  existsSync,
  mkdtempSync,
  readFileSync,
  rmSync,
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
  copyFileSync(
    fileURLToPath(new URL("../plan-fingerprint.mjs", import.meta.url)),
    join(dir, "plan-fingerprint.mjs"),
  );
  // Which infrastructure code this is. approval.test.mjs uses the real script.
  writeFileSync(join(dir, "infra-code.sh"), '#!/bin/sh\necho "$INFRA_CODE"\n', { mode: 0o755 });
  writeFileSync(
    join(dir, "terraform"),
    `#!/usr/bin/env bash
case "$1" in
  plan) echo "$*" > "$STUB/flags"; cat "$STUB/plan"; exit "$RC" ;;
  show) cat "$STUB/plan.json"; if [ -n "\${SHOW_FAILS:-}" ]; then echo "│ Error: hunter2" >&2; exit 1; fi ;;
  apply)
    touch "$STUB/applied"
    if [ -n "\${APPLY_FAILS:-}" ]; then printf '│ Error: Bad "hunter2"\\n│   hunter2\\n'; exit 1; fi
    echo "Apply complete! Resources: 1 added, 0 changed, 0 destroyed." ;;
esac
`,
  );
  chmodSync(join(dir, "terraform"), 0o755);
});

function run(plan, rc = 0, mode = "pr", env = {}, json = {}) {
  writeFileSync(join(dir, "plan"), plan);
  writeFileSync(join(dir, "plan.json"), typeof json === "string" ? json : JSON.stringify(json));
  return spawnSync("bash", [join(dir, "plan-summary.sh"), mode], {
    encoding: "utf8",
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      STUB: dir,
      TMPDIR: dir,
      RC: `${rc}`,
      TFVARS: 'alert_email = "me@example.com"',
      STATE_BUCKET: "b",
      INFRA_CODE: "one",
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

// What the live-plan job hands on for this plan.
function approve(text, json, env) {
  expect(run(text, 0, "check", env, json).status).toBe(0);
  const handedOn = output().match(/END_OF_PLAN\n([^]*)\nEND_OF_PLAN/)[1];
  rmSync(join(dir, "output"));
  return handedOn;
}

test("a PR's plan never asks what is live; the check on main does", () => {
  run(plan);
  expect(readFileSync(join(dir, "flags"), "utf8")).toContain("-refresh=false");
  run(plan, 0, "check");
  expect(readFileSync(join(dir, "flags"), "utf8")).not.toContain("-refresh=false");
});

test("check hands on the plan to approve, and never applies", () => {
  expect(run(plan, 0, "check").status).toBe(0);
  expect(output().replace(/[0-9a-f]{64}/, "<hash>")).toBe(
    `needed=true\nplan<<END_OF_PLAN\n${approved}\nFingerprint: <hash>\nEND_OF_PLAN\n`,
  );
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
  const { status, stdout } = run(plan, 0, "apply", { APPROVED: approve(plan) });
  expect(status).toBe(0);
  expect(stdout).toContain("Apply complete!");
  expect(applied()).toBe(true);
  expect(output()).toContain("settings=true");
});

test("apply goes on when only outputs change", () => {
  const text = "Changes to Outputs:\n";
  expect(run(text, 0, "apply", { APPROVED: approve(text) }).status).toBe(0);
  expect(applied()).toBe(true);
});

test.each([
  [
    "another plan than the approved one",
    () => ({ APPROVED: approve(`  # google_x.a will be destroyed\n${plan}`) }),
  ],
  ["an approved plan that has no fingerprint", () => ({ APPROVED: approved })],
  ["no approved plan", () => ({})],
])("apply stops with %s", (_, env) => {
  expect(run(plan, 0, "apply", env()).status).toBe(1);
  expect(applied()).toBe(false);
});

test("apply starts no deploy when no settings changed", () => {
  const other = "  # google_x.a will be created\nPlan: 1 to add, 0 to change, 0 to destroy.\n";
  expect(run(other, 0, "apply", { APPROVED: approve(other) }).status).toBe(0);
  expect(applied()).toBe(true);
  expect(existsSync(join(dir, "output"))).toBe(false);
});

test("a failed apply starts no deploy and prints only the headline", () => {
  const { status, stdout } = run(plan, 0, "apply", {
    APPROVED: approve(plan),
    APPLY_FAILS: "1",
  });
  expect(status).toBe(1);
  expect(stdout).toContain('::error::Error: Bad "..."');
  expect(stdout).not.toContain("hunter2");
  expect(existsSync(join(dir, "output"))).toBe(false);
});

test("a failed check hands on nothing to approve", () => {
  expect(run('│ Error: Bad "hunter2"\n', 1, "check").status).toBe(1);
  expect(existsSync(join(dir, "output"))).toBe(false);
});

// The same counts and names in every case below: only the fingerprint (ADR-0280) tells them apart.
const text =
  '  # module.m.google_x.a["k"] will be changed\nPlan: 0 to add, 1 to change, 0 to destroy.\n';
const json = (change, { expressions = {}, code = {}, outputs, ...entry } = {}) => ({
  resource_changes: [
    {
      address: 'module.m.google_x.a["k"]',
      change: { actions: ["update"], before: {}, after: {}, after_unknown: {}, ...change },
      ...entry,
    },
    { address: "google_x.same", change: { actions: ["no-op"], before: change.before, after: {} } },
  ],
  output_changes: outputs,
  configuration: {
    root_module: {
      module_calls: {
        m: { module: { resources: [{ address: "google_x.a", expressions, ...code }] } },
      },
    },
  },
});
const survives = (from, to, env = {}) => {
  const APPROVED = approve(text, from);
  const { status, stdout } = run(text, 0, "apply", { APPROVED, INFRA_CODE: "two", ...env }, to);
  expect(applied()).toBe(status === 0);
  if (status !== 0) expect(stdout).toContain("newest Terraform apply run");
  return status === 0;
};
const update = { before: { v: "a", live: "1" }, after: { v: "b", live: "1" } };
const create = {
  actions: ["create"],
  before: null,
  after: { v: "b" },
  after_unknown: { id: true },
};
const output1 = { url: { actions: ["update"], before: "a", after: "b", after_unknown: false } };

test.each([
  ["nothing", json(update), json(update)],
  [
    "a live value the plan leaves alone, as a deploy does",
    json(update),
    json({ before: { v: "a", live: "2" }, after: { v: "b", live: "2" } }),
  ],
  [
    "the value it replaces",
    json(update),
    json({ before: { v: "z", live: "1" }, after: { v: "b", live: "1" } }),
  ],
  [
    "the code of a new resource, and only Google picks its unknown values",
    json(create, { expressions: { v: { constant_value: "b" } } }),
    json(create, { expressions: { v: { references: ["local.b"] } } }),
  ],
  [
    "an output that doesn't change",
    json(update),
    json(update, { outputs: { a: { actions: ["no-op"], after: "x" } } }),
  ],
])("an approval survives newer code that changes %s", (_, from, to) => {
  expect(survives(from, to)).toBe(true);
});

const unknown = { v: { references: ["google_x.b.id"] } };
test.each([
  ["a planned value", json(update), json({ ...update, after: { v: "c", live: "1" } })],
  ["one more value", json(update), json({ ...update, after: { v: "b", live: "2" } })],
  [
    "a value to one known only later",
    json(update),
    json({ ...update, after: { live: "1" }, after_unknown: { v: true } }),
  ],
  ["a new resource's value", json(create), json({ ...create, after: { v: "c" } })],
  [
    "a replaced resource's value",
    json({ ...update, actions: ["delete", "create"] }),
    json({
      actions: ["delete", "create"],
      before: { v: "a", live: "2" },
      after: { v: "b", live: "2" },
    }),
  ],
  [
    "the order of a replacement",
    json({ ...update, actions: ["delete", "create"] }),
    json({ ...update, actions: ["create", "delete"] }),
  ],
  [
    "what is imported",
    json({ ...update, importing: { id: "1" } }),
    json({ ...update, importing: { id: "2" } }),
  ],
  [
    "where a resource moves from",
    json(update, { previous_address: "google_x.b" }),
    json(update, { previous_address: "google_x.c" }),
  ],
  [
    "an output",
    json(update, { outputs: output1 }),
    json(update, { outputs: { url: { ...output1.url, after: "c" } } }),
  ],
  // From here on the plan itself looks the same, so any newer code counts as a change.
  ...[
    [
      "a value known only later",
      json({ ...create, after: {}, after_unknown: { v: true } }, { expressions: unknown }),
    ],
    [
      "part of a value known only later",
      json({ ...create, after: { b: [{}] }, after_unknown: { b: [{ v: true }] } }),
    ],
    [
      "a value the provider never shows",
      json({ ...create, after: { v: null } }, { expressions: unknown }),
    ],
    ["a provisioner", json(create, { code: { provisioners: [{ type: "local-exec" }] } })],
    ["a resource whose code isn't found", { ...json(create), configuration: {} }],
    ["an action", { ...json(update), action_invocations: [{ address: "action.x.a" }] }],
    [
      "an output known only later",
      json(update, { outputs: { url: { actions: ["update"], after_unknown: true } } }),
    ],
  ].map(([name, same]) => [name, same, same]),
])("an approval is refused when newer code may change %s", (_, from, to) => {
  expect(survives(from, to)).toBe(false);
});

test("a value known only later doesn't matter while the code is the same", () => {
  const later = json(
    { ...create, after: {}, after_unknown: { v: true } },
    { expressions: unknown },
  );
  expect(survives(later, later, { INFRA_CODE: "one" })).toBe(true);
});

test("the fingerprint is keyed with the private settings, not with how they were pasted", () => {
  const handedOn = (TFVARS) => approve(text, json(update), { TFVARS });
  expect(handedOn("a = 1\r\nb = 2\r\n")).toBe(handedOn("a = 1\nb = 2"));
  expect(handedOn("a = 1")).not.toBe(handedOn("a = 2"));
});

test.each([
  ["a good plan", json({ ...update, after: { v: "hunter2" } }), {}, 0],
  ["a plan that can't be shown", "", { SHOW_FAILS: "1" }, 1],
  ["a plan that can't be read", '{"resource_changes": hunter2', {}, 1],
  ["a plan of another shape", '{"resource_changes": [{"hunter2": "hunter2"}]}', {}, 1],
])("nothing public holds a planned value: %s", (_, plan, env, expected) => {
  const GITHUB_STEP_SUMMARY = join(dir, "summary");
  const { status, stdout, stderr } = run(text, 0, "check", { GITHUB_STEP_SUMMARY, ...env }, plan);
  expect(status).toBe(expected);
  expect(existsSync(join(dir, "output"))).toBe(expected === 0);
  const files = ["output", "summary"].map((f) => join(dir, f)).filter((f) => existsSync(f));
  expect([stdout, stderr, ...files.map((f) => readFileSync(f, "utf8"))].join("\n")).not.toMatch(
    /hunter2|me@example/,
  );
});
