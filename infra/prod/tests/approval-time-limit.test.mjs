// approval.test.mjs starts many processes per test, so Vitest's 5 second default failed it at random
// on GitHub (MEDI-799). This asks Vitest which time limit each of its cases gets, without running them.
import { fileURLToPath } from "node:url";
import { expect, test } from "vitest";
import { createVitest } from "vitest/node";

const root = fileURLToPath(new URL("../../../", import.meta.url));

test("every case in approval.test.mjs has at least 60 seconds", { timeout: 60_000 }, async () => {
  const vitest = await createVitest({ root, config: false, watch: false, reporters: [{}] });
  try {
    const file = "infra/prod/tests/approval.test.mjs";
    // staticParse would only read the source, and miss a limit the file sets when it loads.
    const { testModules } = await vitest.collect([file], { staticParse: false });
    const cases = testModules.flatMap((module) => [...module.children.allTests()]);
    expect(cases.length).toBeGreaterThanOrEqual(5);
    for (const { name, options } of cases) {
      expect(options.timeout, name).toBeGreaterThanOrEqual(60_000);
    }
  } finally {
    await vitest.close();
  }
});
