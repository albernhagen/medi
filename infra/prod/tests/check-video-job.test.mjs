// What the public log says about Chris Tomer's video job. gcloud is a stand-in; needs bash and jq.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "vitest";

const script = fileURLToPath(new URL("../check-video-job.sh", import.meta.url));

// Newest first, as gcloud gives them.
function run(...payloads) {
  const dir = mkdtempSync(join(tmpdir(), "video-job-"));
  const entries = payloads.map((textPayload) => ({
    timestamp: "2026-12-30T16:05:41.123Z",
    textPayload: `time=2026-12-30T16:05:41.123Z ${textPayload}`,
  }));
  writeFileSync(join(dir, "lines"), JSON.stringify(entries));
  writeFileSync(join(dir, "gcloud"), `#!/usr/bin/env bash\ncat "${dir}/lines"\n`);
  chmodSync(join(dir, "gcloud"), 0o755);
  return spawnSync("bash", [script], {
    encoding: "utf8",
    env: { PATH: `${dir}:${process.env.PATH}` },
  });
}

const failed =
  'level=ERROR msg="video transcript not stored; the last stored one stays" video=abcDEF_12-3';

test("shows what each run did", () => {
  const { status, stdout } = run(
    'level=INFO msg="video transcript run" outcome="already stored" video=abcDEF_12-3',
    'level=INFO msg="video transcript run" outcome=stored video=abcDEF_12-3',
    'level=INFO msg="video transcript run" outcome="no matching video" video=""',
  );
  expect(status).toBe(0);
  expect(stdout.split("\n").slice(0, 3)).toEqual([
    "2026-12-30T16:05Z already stored abcDEF_12-3",
    "2026-12-30T16:05Z stored abcDEF_12-3",
    "2026-12-30T16:05Z no matching video",
  ]);
});

test("a failed newest run gives the service and status, never the error's text", () => {
  const { status, stdout, stderr } = run(
    `${failed} error="some private text" service="Gemini API" status=402`,
    'level=INFO msg="video transcript run" outcome=stored video=abcDEF_12-3',
  );
  expect(status).not.toBe(0);
  expect(stdout).toContain("failed abcDEF_12-3 Gemini API 402");
  expect(stdout + stderr).not.toContain("private");
});

test("success words inside an error don't turn a failure into a success", () => {
  for (const words of [
    "outcome=stored video=abcDEF_12-3",
    'outcome=\\"already stored\\" video=x',
  ]) {
    const { status, stdout } = run(`${failed} error="${words}"`, `${failed} error="${words}`);
    expect(status).not.toBe(0);
    expect(stdout).not.toContain("Z stored");
    expect(stdout).not.toContain("already stored");
  }
});

test("a failure without a status, the daily limit, unknown text and no runs all fail", () => {
  const limit =
    'level=WARN msg="video transcript not stored: today\'s Gemini requests are used up; earlier runs today may have failed" video=abcDEF_12-3 limit=3';
  for (const [line, word] of [
    [`${failed} error="private: timeout"`, "failed abcDEF_12-3"],
    [limit, "daily limit reached abcDEF_12-3"],
    ['level=INFO msg="video transcript private"', "unknown"],
  ]) {
    const { status, stdout } = run(line);
    expect(status).not.toBe(0);
    expect(stdout).toContain(word);
    expect(stdout).not.toContain("private");
  }
  expect(run().stdout).toContain("No run in the last 2 days");
});
