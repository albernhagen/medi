// A deploy and a Terraform apply take turns, by start time. gh is a stand-in; needs bash and jq.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "vitest";

const script = fileURLToPath(new URL("../take-turns.sh", import.meta.url));

// `other` is the other workflow's job, or null when none runs. It ends after `looks` looks.
function run(me, startedAt, other, { looks = 2, failFirst = false } = {}) {
  const dir = mkdtempSync(join(tmpdir(), "take-turns-"));
  const json = (name, value) => writeFileSync(join(dir, name), JSON.stringify(value));
  json("mine", { jobs: [{ name: me, status: "in_progress", started_at: startedAt }] });
  json("runs", { workflow_runs: other ? [{ id: 7 }] : [] });
  json("none", { workflow_runs: [] });
  json("other", { jobs: other ? [{ html_url: "https://example.com/other", ...other }] : [] });
  writeFileSync(
    join(dir, "gh"),
    `#!/usr/bin/env bash
cd "${dir}"
case "$2" in
  */runs/1/attempts/2/jobs)
    echo x >> looked
    if [ -n "${failFirst ? "yes" : ""}" ] && [ "$(wc -l < looked)" = 1 ]; then exit 1; fi
    file=mine ;;
  *status=in_progress) file=runs; [ "$(wc -l < looked)" -le ${looks} ] || file=none ;;
  */runs/7/jobs) file=other ;;
  *) exit 1 ;;
esac
jq -r "$4" "$file"
`,
  );
  chmodSync(join(dir, "gh"), 0o755);
  const { status, stdout } = spawnSync("bash", [script, me], {
    encoding: "utf8",
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      GITHUB_REPOSITORY: "o/r",
      GITHUB_RUN_ID: "1",
      GITHUB_RUN_ATTEMPT: "2",
      TURN_PAUSE: "0",
      TURN_LOOKS: "4",
    },
  });
  return { status, waits: stdout.split("\n").filter((l) => l.startsWith("Waiting")).length };
}

const early = "2026-12-30T14:26:59Z";
const late = "2026-12-30T14:27:04Z";
const running = (name, started_at) => ({ name, started_at, status: "in_progress" });

test("nothing else runs: go at once", () => {
  expect(run("deploy", late, null)).toEqual({ status: 0, waits: 0 });
  expect(run("apply", late, null)).toEqual({ status: 0, waits: 0 });
});

test("an apply waits for the deploy that was running, and then goes", () => {
  expect(run("apply", late, running("deploy", early))).toEqual({ status: 0, waits: 2 });
});

test("an apply doesn't wait for a deploy that started after it", () => {
  expect(run("apply", early, running("deploy", late))).toEqual({ status: 0, waits: 0 });
});

test("a deploy waits for an apply that started before it", () => {
  expect(run("deploy", late, running("apply", early))).toEqual({ status: 0, waits: 2 });
});

test("a deploy doesn't wait for an apply that started after it", () => {
  expect(run("deploy", early, running("apply", late))).toEqual({ status: 0, waits: 0 });
});

test("started in the same second: only the deploy waits", () => {
  expect(run("deploy", late, running("apply", late)).waits).toBe(2);
  expect(run("apply", late, running("deploy", late)).waits).toBe(0);
});

test("an apply that waits for approval holds back no deploy", () => {
  const waiting = { name: "apply", started_at: early, status: "waiting" };
  expect(run("deploy", late, waiting)).toEqual({ status: 0, waits: 0 });
});

test("the read-only plan holds back no deploy", () => {
  expect(run("deploy", late, running("live-plan", early))).toEqual({ status: 0, waits: 0 });
});

test("no answer from GitHub is never a turn", () => {
  expect(run("deploy", late, running("apply", early), { failFirst: true })).toEqual({
    status: 0,
    waits: 1,
  });
});

test("a turn that never comes fails, and changes nothing", () => {
  expect(run("deploy", late, running("apply", early), { looks: 1000 }).status).toBe(1);
});
