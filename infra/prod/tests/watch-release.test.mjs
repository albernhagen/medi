// When a release goes back, and to what (ADR-0111). gcloud and curl are stand-ins; needs bash and jq.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test } from "vitest";

const script = fileURLToPath(new URL("../watch-release.sh", import.meta.url));
let dir;

const service = (traffic, annotations = {}) =>
  JSON.stringify({ metadata: { annotations }, status: { traffic } });
const all = (revisionName) => service([{ revisionName, percent: 100 }]);
const series = (codeClass, n) => ({
  metric: { labels: { response_code_class: codeClass } },
  points: [{ value: { int64Value: `${n}` } }],
});
const metrics = (failed, fine) =>
  JSON.stringify({ timeSeries: [series("5xx", failed), series("2xx", fine)] });

function run(command, { api = all("api-2"), web = all("web-2"), answer, env = {} } = {}) {
  const containers = [{ image: "img:2" }];
  const job = { spec: { template: { spec: { template: { spec: { containers } } } } } };
  writeFileSync(join(dir, "medi-api"), api);
  writeFileSync(join(dir, "medi-web"), web);
  writeFileSync(join(dir, "medi-digest"), JSON.stringify(job));
  if (answer) writeFileSync(join(dir, "answer"), answer);
  const result = spawnSync("bash", [script, command], {
    encoding: "utf8",
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      STUB: dir,
      REGION: "r",
      PROJECT_ID: "p",
      MINUTES: "2",
      PAUSE: "0",
      GITHUB_OUTPUT: join(dir, "output"),
      ...env,
    },
  });
  return { ...result, calls: readFileSync(join(dir, "calls"), "utf8") };
}

beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "watch-release-"));
  writeFileSync(join(dir, "calls"), "");
  writeFileSync(
    join(dir, "gcloud"),
    `#!/usr/bin/env bash
case "$*" in
  *describe*) cat "$STUB/$4" ;;
  *print-access-token*) echo token ;;
  *) echo "$*" >> "$STUB/calls" ;;
esac
`,
  );
  // Fails like curl when there is no answer.
  writeFileSync(join(dir, "curl"), '#!/usr/bin/env bash\ncat "$STUB/answer"\n');
  for (const name of ["gcloud", "curl"]) chmodSync(join(dir, name), 0o755);
});

test.each([
  ["3 errors in 18 requests", 3, 15, 0],
  ["4 errors and nothing else", 4, 0, 0],
  ["5 errors in 26 requests, under a fifth", 5, 21, 0],
  ["5 errors in 25 requests, a fifth", 5, 20, 1],
  ["6 errors in 21 requests", 6, 15, 1],
])("watch: %s", (_, failed, fine, status) => {
  expect(run("watch", { answer: metrics(failed, fine) }).status).toBe(status);
});

test("watch: no traffic yet is fine", () => {
  expect(run("watch", { answer: "{}" }).status).toBe(0);
});

test("watch: unreadable metrics warn and don't undo a release", () => {
  const { status, stdout } = run("watch");
  expect(status).toBe(0);
  expect(stdout).toContain("::warning::Could not read the error count of api-2");
});

test("save records what serves now, and nothing for split traffic", () => {
  const web = service([
    { revisionName: "web-1", percent: 50 },
    { revisionName: "web-2", percent: 50 },
  ]);
  expect(run("save", { web }).status).toBe(0);
  expect(readFileSync(join(dir, "output"), "utf8")).toBe("api=api-2\nweb=\ndigest=img:2\n");
});

test("save stops the deploy while the spending stop holds the site offline", () => {
  const web = service([{ revisionName: "web-2", percent: 100 }], {
    "run.googleapis.com/scalingMode": "manual",
    "run.googleapis.com/manualInstanceCount": "0",
  });
  const { status, stdout } = run("save", { web });
  expect(status).toBe(1);
  expect(stdout).toContain("docs/runbooks/alerts.md");
});

test("back changes only what the deploy changed", () => {
  const env = { API_BEFORE: "api-1", WEB_BEFORE: "web-2", DIGEST_BEFORE: "img:1" };
  const { status, calls } = run("back", { env });
  expect(status).toBe(0);
  expect(calls).toContain("update-traffic medi-api --region r --to-revisions=api-1=100");
  expect(calls).not.toContain("medi-web");
  expect(calls).toContain("jobs update medi-digest --region r --image img:1");
});

test("back leaves split traffic alone and says so", () => {
  const env = { API_BEFORE: "api-1", WEB_BEFORE: "", DIGEST_BEFORE: "img:2" };
  const { status, stdout, calls } = run("back", { env });
  expect(status).toBe(1);
  expect(stdout).toContain("::error::medi-web: traffic was split");
  expect(calls).toContain("medi-api");
  expect(calls).not.toContain("medi-digest");
});
