// The Gemini key goes from GitHub to Secret Manager only when it changed, and is never printed.
// gcloud is a stand-in; needs bash.
import { spawnSync } from "node:child_process";
import { chmodSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, expect, test } from "vitest";

const script = fileURLToPath(new URL("../deploy-gemini-key.sh", import.meta.url));
let dir;

function run(key, { stored, addFails = false } = {}) {
  if (stored) writeFileSync(join(dir, "stored"), stored);
  if (addFails) writeFileSync(join(dir, "add-fails"), "");
  const result = spawnSync("bash", [script], {
    encoding: "utf8",
    env: { PATH: `${dir}:${process.env.PATH}`, STUB: dir, GEMINI_API_KEY: key },
  });
  const added = join(dir, "added");
  return { ...result, added: existsSync(added) ? readFileSync(added, "utf8") : null };
}

beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "gemini-key-"));
  writeFileSync(
    join(dir, "gcloud"),
    `#!/usr/bin/env bash
case "$*" in
  *"versions access"*) cat "$STUB/stored" ;;
  *"versions add"*) [ ! -e "$STUB/add-fails" ] && cat > "$STUB/added" ;;
esac
`,
  );
  chmodSync(join(dir, "gcloud"), 0o755);
});

test("saves a first or changed key without its line break, and doesn't print it", () => {
  for (const stored of [undefined, "old-key"]) {
    const { status, added, stdout, stderr } = run("new-key\n", { stored });
    expect(status).toBe(0);
    expect(added).toBe("new-key");
    expect(stdout + stderr).not.toContain("new-key");
  }
});

test("leaves the same key alone, so versions don't pile up", () => {
  expect(run("same-key", { stored: "same-key" })).toMatchObject({ status: 0, added: null });
});

test("an empty GitHub secret changes nothing", () => {
  expect(run("", { stored: "old-key" })).toMatchObject({ status: 0, added: null });
});

test("before the first apply it warns and doesn't fail the deploy", () => {
  const { status, stdout } = run("new-key", { addFails: true });
  expect(status).toBe(0);
  expect(stdout).toContain("::warning::Could not save the Gemini key");
});
