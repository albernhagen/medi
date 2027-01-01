// CI runs the Firestore emulator tests by name, so `make check-emulator-names` (apps/api/Makefile) must
// fail on one it would skip.
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";

const MAKEFILE = join(import.meta.dirname, "../apps/api/Makefile");
const TAG = "//go:build integration\n\npackage store\n\n";
const HELPER = `${TAG}func emulatorStore(t *testing.T) { os.Getenv("FIRESTORE_EMULATOR_HOST") }\n`;

let dir;
afterEach(() => rmSync(dir, { recursive: true, force: true }));

function check(files) {
  dir = mkdtempSync(join(tmpdir(), "emulator-names-"));
  for (const [name, text] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, name)), { recursive: true });
    writeFileSync(join(dir, name), text);
  }
  return spawnSync("make", ["-f", MAKEFILE, "check-emulator-names"], {
    cwd: dir,
    encoding: "utf8",
  });
}

describe("GivenAPackageWhoseTestsReadTheEmulatorAddress", () => {
  it("WhenATestInAnotherFileUsesTheHelperUnderAnotherName_ThenTheCheckFailsAndNamesIt", () => {
    const result = check({
      "store/store_integration_test.go": `${HELPER}func TestEmulator_Saves(t *testing.T) {}\n`,
      "store/paging_integration_test.go": `${TAG}func TestPaging(t *testing.T) { emulatorStore(t) }\n`,
    });

    expect(result.status).not.toBe(0);
    expect(result.stdout).toContain("paging_integration_test.go:5:func TestPaging");
  });

  it("WhenOnlyUnitTestsAndOtherPackagesHaveOtherNames_ThenTheCheckPasses", () => {
    const result = check({
      "store/store_integration_test.go": `${HELPER}func TestEmulator_Saves(t *testing.T) {}\n`,
      "store/store_test.go": "package store\n\nfunc TestUnit(t *testing.T) {}\n",
      "weather/live_integration_test.go": `${TAG}func TestLive(t *testing.T) {}\n`,
    });

    expect(result.stderr).toBe("");
    expect(result.status).toBe(0);
  });
});
