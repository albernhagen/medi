// The practice restore (ADR-0373): what it asks Google to do, and what the public log says. gcloud, curl,
// date and sleep are stand-ins, and curl answers as a small Firestore would. Needs bash and jq.
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test, vi } from "vitest";

// Each case starts a few dozen processes, too close to the 5 s default on GitHub (as in MEDI-799).
vi.setConfig({ testTimeout: 60_000 });

const file = (path) => fileURLToPath(new URL(path, import.meta.url));
const script = file("../practice-restore.sh");
const COPY = "databases/restore-practice";
const PRIVATE = "friend@example.com";

const fakeCurl = `#!/usr/bin/env node
const { readFileSync, writeFileSync } = require("node:fs");
const file = process.env.STUB + "/google.json";
const g = JSON.parse(readFileSync(file, "utf8"));
const args = process.argv.slice(2);
const after = (flag) => args[args.indexOf(flag) + 1];
const method = after("-X");
const path = args.at(-1).replace("https://firestore.googleapis.com/v1/projects/p1/", "");
const body = args.includes("--data") ? JSON.parse(after("--data")) : undefined;
g.calls.push({ method, path, body });
const respond = () => {
  if (readFileSync(0, "utf8").trim() !== "Authorization: Bearer token") return [401, {}];
  if (path === "locations/-/backups") return [g.listStatus ?? 200, { backups: g.backups }];
  if (path === "databases:restore") {
    if (g.refuseRestore) return [400, { error: { message: g.private } }];
    g.copy = { deleteProtectionState: g.protect ? "DELETE_PROTECTION_ENABLED" : "DELETE_PROTECTION_DISABLED" };
    g.busy = g.polls ?? 2;
    return [200, { name: "projects/p1/databases/" + body.databaseId + "/operations/op1" }];
  }
  if (path === "${COPY}/operations/op1") {
    if (g.busy > 0) {
      g.busy -= 1;
      return g.busy === 0 && !g.slow ? [503, {}] : [200, { metadata: {} }];
    }
    return [200, { done: true, ...(g.restoreError && { error: { code: 13, message: g.private } }) }];
  }
  if (!g.copy) return [404, {}];
  if (path.startsWith("${COPY}?updateMask")) {
    g.copy.deleteProtectionState = body.deleteProtectionState;
    return [200, {}];
  }
  if (path === "${COPY}/documents:runAggregationQuery") {
    const from = body.structuredAggregationQuery.structuredQuery.from[0].collectionId;
    return [200, [{ result: { aggregateFields: { n: { integerValue: String(g[from]) } } } }]];
  }
  if (method === "GET") return [200, { ...g.copy, note: g.private }];
  if (g.stuck || g.copy.deleteProtectionState === "DELETE_PROTECTION_ENABLED") return [400, { error: { message: g.private } }];
  if (g.busy > 0) { g.busy -= 1; return [400, {}]; } // a restore still runs
  delete g.copy;
  return [200, {}];
};
const [status, answer] = respond();
writeFileSync(after("-o"), JSON.stringify(answer));
writeFileSync(file, JSON.stringify(g));
process.stdout.write(String(status));
`;

const NOW = Date.parse("2027-01-10T12:00:00Z") / 1000;
const backup = (snapshotTime, more) => ({
  name: `projects/p1/locations/us-central1/backups/${snapshotTime.slice(0, 10)}`,
  database: "projects/p1/databases/(default)",
  snapshotTime,
  state: "READY",
  ...more,
});
const fresh = backup("2027-01-10T07:00:12.345678Z");

// Runs the script once for each step, against the same made-up Google.
function practice(google, steps = ["check", "delete"]) {
  const dir = mkdtempSync(join(tmpdir(), "practice-restore-"));
  const state = join(dir, "google.json");
  writeFileSync(
    state,
    JSON.stringify({
      backups: [fresh],
      users: 5,
      invites: 7,
      private: PRIVATE,
      calls: [],
      ...google,
    }),
  );
  const stub = (name, text) => writeFileSync(join(dir, name), text, { mode: 0o755 });
  stub("curl", fakeCurl);
  stub("gcloud", "#!/usr/bin/env bash\necho token\n");
  stub("date", `#!/usr/bin/env bash\necho ${NOW}\n`);
  stub("sleep", "#!/usr/bin/env bash\n");
  const runs = steps.map((step) =>
    spawnSync("bash", [script, step], {
      encoding: "utf8",
      env: { PATH: `${dir}:${process.env.PATH}`, STUB: dir, TMPDIR: dir, PROJECT_ID: "p1" },
    }),
  );
  const { calls, copy } = JSON.parse(readFileSync(state, "utf8"));
  const log = runs.map(({ stdout, stderr }) => stdout + stderr).join("");

  // True of every run, whatever happened in it.
  expect(log).not.toContain(PRIVATE);
  for (const { method, path, body } of calls) {
    expect(path).not.toContain("(default)");
    if (path === "databases:restore") expect(body.databaseId).toBe("restore-practice");
    else if (method !== "GET") expect(path.startsWith(COPY)).toBe(true);
  }
  return {
    status: runs.map((run) => run.status),
    log,
    calls: calls.map(({ method, path }) => `${method} ${path}`),
    restored: calls.find(({ path }) => path === "databases:restore")?.body.backup,
    copy,
  };
}

test("restores the newest finished backup of the live database, shows the counts and deletes the copy", () => {
  const run = practice({
    backups: [
      backup("2027-01-09T07:00:00Z"),
      fresh,
      backup("2027-01-10T11:00:00Z", { state: "CREATING" }),
      backup("2027-01-10T11:30:00Z", { database: "projects/p1/databases/other" }),
    ],
  });
  expect(run.status).toEqual([0, 0]);
  expect(run.restored).toBe(fresh.name);
  expect(run.log).toContain(
    "The backup from 2027-01-10T07:00Z works. The copy holds 5 users and 7 invites.",
  );
  expect(run.log).toContain("The copy is deleted.");
  expect(run.copy).toBeUndefined();
});

test.each([
  ["no backup at all", undefined, "There is no finished backup"],
  [
    "a newest backup older than 2 days",
    [backup("2027-01-08T11:59:59Z")],
    "The newest is from 2027-01-08T11:59Z",
  ],
])("%s fails and restores nothing", (_, backups, words) => {
  const { status, log, restored } = practice({ backups });
  expect(status).toEqual([1, 0]);
  expect(log).toContain(words);
  expect(restored).toBeUndefined();
});

test("a backup just inside 2 days is new enough", () => {
  expect(practice({ backups: [backup("2027-01-08T12:00:01Z")] }).status).toEqual([0, 0]);
});

test.each([
  ["an empty copy", { users: 0, invites: 0 }, "0 users and 0 invites"],
  ["a copy without invites", { invites: 0 }, "5 users and 0 invites"],
  [
    "a restore that Google ends with an error",
    { restoreError: true },
    "could not restore the backup (error 13)",
  ],
  ["a restore that never finishes", { polls: 170, slow: true }, "wasn't finished after 80 minutes"],
])("%s fails, and the copy is still deleted", (_, google, words) => {
  const { status, log, copy } = practice(google);
  expect(status).toEqual([1, 0]);
  expect(log).toContain(words);
  expect(log).not.toContain("works.");
  expect(copy).toBeUndefined();
});

test.each([
  ["the list of backups", { listStatus: 403 }, "Google answered 403"],
  ["the restore", { refuseRestore: true }, "Google refused the restore (it answered 400)"],
])("when Google refuses %s, only the status is shown", (_, google, words) => {
  const { status, log } = practice(google);
  expect(status).toEqual([1, 0]);
  expect(log).toContain(words);
});

test("a copy that an earlier run left behind is deleted before the restore", () => {
  const { status, calls } = practice({ copy: {} });
  expect(status).toEqual([0, 0]);
  expect(calls.indexOf(`DELETE ${COPY}`)).toBeLessThan(calls.indexOf("POST databases:restore"));
});

test("a protected copy is deleted too", () => {
  const { status, copy } = practice({ protect: true });
  expect(status).toEqual([0, 0]);
  expect(copy).toBeUndefined();
});

test("a copy that can't be deleted fails the run and says what to do", () => {
  const { status, log } = practice({ copy: {}, stuck: true }, ["delete"]);
  expect(status).toEqual([1]);
  expect(log).toContain("Run this workflow again");
});

test("the workflow is only started by hand, on main, waits for Andy and always deletes the copy", () => {
  const workflow = readFileSync(file("../../../.github/workflows/restore-practice.yml"), "utf8");
  expect(workflow).toMatch(/^on:\n {2}workflow_dispatch:\n\n/m);
  expect(workflow).toContain("    if: github.ref == 'refs/heads/main'\n");
  expect(workflow).toMatch(/^ {4}environment: apply\b/m);
  expect(workflow).toMatch(
    /if: always\(\) && steps\.check\.outcome != 'skipped'\n(?: {8}.*\n)*? {8}run: infra\/prod\/practice-restore\.sh delete/,
  );
  // One job, so nothing runs without the approval.
  expect(workflow.split("\njobs:\n")[1].match(/^ {2}\S+:$/gm)).toEqual(["  practice:"]);
});
