// The key that signs phone notifications is made once, never again, and never shown (MEDI-600).
// gcloud is a stand-in; needs bash and openssl.
import { spawnSync } from "node:child_process";
import { createPrivateKey } from "node:crypto";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test } from "vitest";

const script = fileURLToPath(new URL("../deploy-push-key.sh", import.meta.url));
let dir;

const stub = (name, body) => {
  writeFileSync(join(dir, name), `#!/usr/bin/env bash\n${body}`);
  chmodSync(join(dir, name), 0o755);
};
const read = (name) => (existsSync(join(dir, name)) ? readFileSync(join(dir, name), "utf8") : null);

// Runs the file itself, as the workflow does, so it must be executable. `refusals` is how many times
// Google refuses to list the versions first.
function run({ refusals = 0 } = {}) {
  writeFileSync(join(dir, "refusals"), "x".repeat(refusals));
  const result = spawnSync(script, [], {
    encoding: "utf8",
    cwd: join(dir, "work"),
    env: {
      PATH: `${dir}:${process.env.PATH}`,
      STUB: dir,
      TMPDIR: join(dir, "work"),
      PUSH_KEY_LOOKS: "3",
      PUSH_KEY_PAUSE: "0",
    },
  });
  return { ...result, out: result.stdout + result.stderr, added: read("added") };
}

beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "push-key-"));
  mkdirSync(join(dir, "work"));
  writeFileSync(join(dir, "versions"), "[]\n");
  stub(
    "gcloud",
    `echo "$*" >> "$STUB/calls"
case "$*" in
  "secrets versions list medi-push-private-key "*"--format=json"*)
    left="$(cat "$STUB/refusals")"
    if [ -n "$left" ]; then
      printf '%s' "\${left#x}" > "$STUB/refusals"
      echo "ERROR: PERMISSION_DENIED (or it may not exist)" >&2
      exit 1
    fi
    cat "$STUB/versions" ;;
  "secrets versions add medi-push-private-key --data-file=- "*)
    [ ! -e "$STUB/add-fails" ] || exit 1
    cat >> "$STUB/added"
    echo '[{"name": "projects/1/secrets/medi-push-private-key/versions/1", "state": "ENABLED"}]' > "$STUB/versions" ;;
  *) exit 2 ;;
esac
`,
  );
});

test("the first deploy saves a P-256 key, and doesn't show it or write it to a file", () => {
  const { status, out, added } = run();
  expect(status).toBe(0);
  expect(createPrivateKey(added).asymmetricKeyDetails).toEqual({ namedCurve: "prime256v1" });
  for (const line of added.trim().split("\n")) {
    expect(out).not.toContain(line);
    expect(read("calls")).not.toContain(line);
  }
  expect(readdirSync(join(dir, "work"))).toEqual([]);
});

test("a later deploy keeps the key", () => {
  const first = run().added;
  const second = run();
  expect(second).toMatchObject({ status: 0, added: first });
  expect(second.stdout).toContain("so it stays");
});

test.each(["DISABLED", "DESTROYED"])("a key that is %s is not replaced", (state) => {
  writeFileSync(
    join(dir, "versions"),
    JSON.stringify([{ name: "projects/1/secrets/x/versions/1", state }]),
  );
  expect(run()).toMatchObject({ status: 0, added: null });
  expect(read("calls")).not.toContain("--filter");
});

test("when Google keeps refusing, it adds none, says so and lets the deploy go on", () => {
  const { status, stdout, added } = run({ refusals: 3 });
  expect({ status, added }).toEqual({ status: 0, added: null });
  expect(stdout).toContain("::warning::Can't tell whether phone notifications have a signing key");
});

test.each(["", "something new"])("an answer it doesn't know (%j) adds none", (answer) => {
  writeFileSync(join(dir, "versions"), answer);
  const { status, stdout, added } = run();
  expect({ status, added }).toEqual({ status: 0, added: null });
  expect(stdout).toContain("::warning::Can't tell");
});

test("asks again while new rights aren't working yet, then makes one key", () => {
  const { status, added } = run({ refusals: 2 });
  expect(status).toBe(0);
  expect(added.match(/BEGIN/g)).toHaveLength(1);
});

test("stops the deploy when the key can't be made or saved", () => {
  writeFileSync(join(dir, "add-fails"), "");
  const failed = {
    status: 1,
    added: null,
    stdout: expect.stringContaining("::error::Could not save"),
  };
  expect(run()).toMatchObject(failed);
  stub("openssl", "exit 1\n");
  expect(run()).toMatchObject(failed);
  expect(read("calls").match(/versions add/g)).toHaveLength(1); // the run without openssl added nothing
});

test("the deploy makes the key after a running apply, and before it updates the API and the digest", () => {
  const workflow = readFileSync(
    new URL("../../../.github/workflows/deploy-prod.yml", import.meta.url),
    "utf8",
  );
  const order = [
    "run: infra/prod/take-turns.sh deploy",
    "run: infra/prod/deploy-push-key.sh",
    "service: medi-api",
    "run: infra/prod/deploy-job.sh medi-digest",
  ].map((step) => workflow.indexOf(step));
  expect(order).not.toContain(-1);
  expect(order).toEqual([...order].sort((a, b) => a - b));
});
