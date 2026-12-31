import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { defineConfig } from "vitest/config";

// Fast unit tests (AI-511, AI-513): test files share one module graph per worker (`isolate: false`)
// instead of re-importing every module per file. Files that swap modules (vi.mock, vi.doMock,
// vi.unmock, vi.doUnmock) need a fresh graph, so a scan finds them at config time and runs them in
// the `unit-isolated` project. Nothing is listed by hand. If a test fails because it relies on a
// fresh module graph, give it its own isolated project instead of turning isolation back on.
const TEST_FILE = /\.(test|spec)\.[cm]?[jt]sx?$/;
const MODULE_SWAP = /\bvi\s*\.\s*(mock|doMock|unmock|doUnmock)\s*\(/;
const SKIP_DIRS = new Set(["node_modules", ".git", "dist", "build", "coverage", ".next"]);
// Playwright runs these in a real browser (docs/features/browser-tests.md), never Vitest.
const BROWSER_TESTS = "apps/web/e2e/**/*.spec.ts";

function findTestFiles(dir: string, out: string[] = []): string[] {
  let entries;
  try {
    entries = readdirSync(dir, { withFileTypes: true });
  } catch {
    return out; // unreadable directory: nothing to scan
  }
  for (const entry of entries) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!SKIP_DIRS.has(entry.name)) findTestFiles(path, out);
    } else if (TEST_FILE.test(entry.name)) {
      out.push(path.split("\\").join("/"));
    }
  }
  return out;
}

const swapsModules = findTestFiles(".").filter((file) =>
  MODULE_SWAP.test(readFileSync(file, "utf8")),
);

// Test coverage (AI-407): CI (the baseline `ci-check` action) runs the tests with `--coverage` and
// fails when coverage drops below these floors. Raise them as the project's coverage grows; a
// floor a little under the measured number catches regressions without blocking every PR.
// `pnpm test --coverage` runs it locally.
export default defineConfig({
  test: {
    coverage: {
      provider: "v8",
      include: ["apps/web/**/*.{ts,tsx}"],
      // Generated or config-only files hold no logic to test.
      exclude: [
        "**/*.test.{ts,tsx}",
        "**/node_modules/**",
        "**/.next/**",
        "**/next-env.d.ts",
        "**/next.config.ts",
        // The browser tests, their config and their stand-ins are test code.
        "**/playwright.config.ts",
        "apps/web/e2e/**",
      ],
      reporter: ["text-summary", "json-summary", "json"],
      thresholds: { lines: 80, statements: 80, functions: 80, branches: 70 },
    },
    projects: [
      {
        extends: true,
        test: {
          name: "unit",
          isolate: false,
          exclude: [
            "**/node_modules/**",
            "**/dist/**",
            "**/.next/**",
            BROWSER_TESTS,
            ...swapsModules,
          ],
        },
      },
      // An empty include list would fall back to every test file, so the isolated project exists
      // only when some test swaps modules.
      ...(swapsModules.length > 0
        ? [
            {
              extends: true,
              test: { name: "unit-isolated", isolate: true, include: swapsModules },
            },
          ]
        : []),
    ],
  },
});
