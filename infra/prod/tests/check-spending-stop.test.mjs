// What the public log says about the spending stop (ADR-0129). gcloud is a stand-in; needs bash and jq.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "vitest";

const script = fileURLToPath(new URL("../check-spending-stop.sh", import.meta.url));

function run(state, result) {
  const dir = mkdtempSync(join(tmpdir(), "spending-stop-"));
  const execution = { name: "e1", startTime: "2026-12-29T20:00:00Z", state };
  writeFileSync(join(dir, "list"), JSON.stringify(state ? [execution] : []));
  writeFileSync(join(dir, "describe"), JSON.stringify({ ...execution, result }));
  writeFileSync(join(dir, "gcloud"), `#!/usr/bin/env bash\ncat "${dir}/$3"\n`);
  chmodSync(join(dir, "gcloud"), 0o755);
  return spawnSync("bash", [script], {
    encoding: "utf8",
    env: { PATH: `${dir}:${process.env.PATH}`, REGION: "us-central1" },
  });
}

test("a rehearsed stop passes, and the bill stays out of the log", () => {
  const { status, stdout } = run(
    "SUCCEEDED",
    '"under the limit: 3.21 of 20, and able to stop the site"',
  );
  expect(status).toBe(0);
  expect(stdout).toContain("able to stop the site");
  expect(stdout).not.toContain("3.21");
});

test("a run from before the rehearsal doesn't claim the site can be stopped", () => {
  const { status, stdout } = run("SUCCEEDED", '"under the limit: 3.21 of 20"');
  expect(status).toBe(0);
  expect(stdout).toContain("the bill is under the limit");
  expect(stdout).not.toContain("able to stop");
  expect(stdout).not.toContain("3.21");
});

test("a site taken offline is a warning", () => {
  const { stdout } = run("SUCCEEDED", '"over the limit: site offline, schedules paused"');
  expect(stdout).toContain("::warning");
  expect(stdout).toContain("taken offline");
});

test("a failed run fails the check", () => {
  const { status, stdout } = run("FAILED");
  expect(status).toBe(1);
  expect(stdout).toContain("didn't succeed");
});

test("a run in progress is neither good nor bad", () => {
  const { status, stdout } = run("ACTIVE");
  expect(status).toBe(0);
  expect(stdout).toContain("right now");
});

test("an unknown result fails the check and isn't printed", () => {
  const { status, stdout } = run("SUCCEEDED", '"3.21"');
  expect(status).toBe(1);
  expect(stdout).not.toContain("offline");
  expect(stdout).not.toContain("3.21");
});

test("no run at all fails the check", () => {
  const { status, stdout } = run();
  expect(status).toBe(1);
  expect(stdout).toContain("No budget message");
});
