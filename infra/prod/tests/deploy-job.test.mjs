// One script deploys every job: each must get its own settings, and only its own.
// gcloud is a stand-in; needs bash and jq.
import { spawnSync } from "node:child_process";
import { chmodSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test } from "vitest";

const script = fileURLToPath(new URL("../deploy-job.sh", import.meta.url));
let dir;

const settings = (job, over = {}) => ({
  version: 1,
  env: { MEDI_AUTH_PROJECTID: `project-of-${job}` },
  secrets: { FIRST_KEY: "first:latest", SECOND_KEY: "second:latest" },
  serviceAccount: `${job}@example.iam.gserviceaccount.com`,
  command: `/app/${job}`,
  args: ["-project", "p"],
  timeout: "600s",
  maxRetries: 0,
  cpu: "1",
  memory: "512Mi",
  ...over,
});

function run(args, saved) {
  for (const [job, value] of Object.entries(saved)) {
    writeFileSync(join(dir, `${job}-runtime-settings`), JSON.stringify(value));
  }
  const result = spawnSync("bash", [script, ...args], {
    encoding: "utf8",
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      STUB: dir,
      TMPDIR: dir,
      IMAGE: "image@sha256:1",
      REGION: "r1",
    },
  });
  const read = (name) =>
    existsSync(join(dir, name)) ? readFileSync(join(dir, name), "utf8") : null;
  return { ...result, update: read("update")?.trim().split("\n") ?? null, env: read("env") };
}

beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "deploy-job-"));
  writeFileSync(
    join(dir, "gcloud"),
    `#!/usr/bin/env bash
set -e
for a in "$@"; do
  case "$a" in
    --secret=*) cat "$STUB/\${a#--secret=}" ;;
    --env-vars-file=*) cp "\${a#--env-vars-file=}" "$STUB/env" ;;
  esac
done
[ "$1 $2 $3" != "run jobs update" ] || printf '%s\\n' "$@" > "$STUB/update"
`,
  );
  chmodSync(join(dir, "gcloud"), 0o755);
});

test("updates the named job with that job's own settings", () => {
  const saved = {
    "medi-digest": settings("medi-digest"),
    "medi-video-forecast": settings("medi-video-forecast"),
  };
  for (const job of Object.keys(saved)) {
    const { status, update, env } = run([job], saved);
    expect(status).toBe(0);
    expect(update.slice(0, 4)).toEqual(["run", "jobs", "update", job]);
    expect(update).toEqual(
      expect.arrayContaining([
        "--image=image@sha256:1",
        "--region=r1",
        "--set-secrets=FIRST_KEY=first:latest,SECOND_KEY=second:latest",
        `--service-account=${job}@example.iam.gserviceaccount.com`,
        `--command=/app/${job}`,
        "--args=-project,p",
        "--max-retries=0",
      ]),
    );
    expect(JSON.parse(env)).toEqual({ MEDI_AUTH_PROJECTID: `project-of-${job}` });
  }
});

test("a job with no env and no secrets has both cleared", () => {
  const job = "medi-forecast-check";
  const { status, update } = run([job], { [job]: settings(job, { env: {}, secrets: {} }) });
  expect(status).toBe(0);
  expect(update).toEqual(expect.arrayContaining(["--clear-env-vars", "--clear-secrets"]));
  expect(update.join(" ")).not.toMatch(/--env-vars-file|--set-secrets/);
});

test("the benchmark job gets its env and its one retry, and no secrets", () => {
  const job = "medi-benchmark";
  const env = { MEDI_APP_USERAGENT: "https://medi.example.com" };
  const saved = { [job]: settings(job, { env, secrets: {}, maxRetries: 1 }) };
  const { status, update, env: sent } = run([job], saved);
  expect(status).toBe(0);
  expect(update).toEqual(expect.arrayContaining(["--clear-secrets", "--max-retries=1"]));
  expect(JSON.parse(sent)).toEqual(env);
});

test("deploy-prod.yml points every job at the new image and starts none", () => {
  const workflow = readFileSync(
    new URL("../../../.github/workflows/deploy-prod.yml", import.meta.url),
    "utf8",
  );
  const updated = [...workflow.matchAll(/run: infra\/prod\/deploy-job\.sh (\S+)/g)].map(
    (m) => m[1],
  );
  // Before the digest job: its new settings stop the digest's own alert check.
  expect(updated.indexOf("medi-alerts")).toBeGreaterThanOrEqual(0);
  expect(updated.indexOf("medi-alerts")).toBeLessThan(updated.indexOf("medi-digest"));
  // The job exists only once an apply is approved, so without it the deploy goes on with a warning.
  expect(workflow).toMatch(/deploy-job\.sh medi-alerts \|\| echo "::warning::/);
  expect(updated.sort()).toEqual([
    "medi-alerts",
    "medi-benchmark",
    "medi-digest",
    "medi-forecast-check",
    "medi-video-forecast",
  ]);
  expect(workflow + readFileSync(script, "utf8")).not.toMatch(/jobs execute|--execute-now/);
});

test("only the digest is warned about a missing sender", () => {
  const warned = (job) => run([job], { [job]: settings(job) }).stdout.includes("digest_from");
  expect(warned("medi-digest")).toBe(true);
  expect(warned("medi-video-forecast")).toBe(false);
});

test("stops without updating on a missing job name, unknown settings or no settings", () => {
  const job = "medi-video-forecast";
  for (const [args, saved] of [
    [[], {}],
    [[job], { [job]: settings(job, { version: 2 }) }],
    [["medi-other"], {}],
  ]) {
    const { status, update } = run(args, saved);
    expect(status).not.toBe(0);
    expect(update).toBeNull();
  }
});
