// Claude's view of Medi stays complete (MEDI-837). The API's table says which of Claude's tools has each
// piece of data, or why none has. apps/api/cmd/api/mcpcoverage_test.go checks the API's routes and that the
// tools exist. This checks what the pages get or link to without the API: every host in their code.
import { readdirSync, readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const TABLE = "apps/api/cmd/api/testdata/mcp-coverage.json";
const WEB = new URL("../", import.meta.url);
const SKIPPED_FOLDERS = ["node_modules", ".next", "e2e", "scripts", "public"];
/**
 * Tests, made-up data, test stand-ins and type declarations: no page a person uses gets them. Next.js writes
 * next-env.d.ts, with a link to its manual, when the app is type-checked or built.
 */
const NOT_A_PAGE = /\.test\.|sample|fake-|\.d\.ts$/;
const isPageCode = (file: string) => /\.tsx?$/.test(file) && !NOT_A_PAGE.test(file);

const { hosts } = JSON.parse(readFileSync(new URL(`../../${TABLE}`, WEB), "utf8")) as {
  hosts: Record<string, unknown>;
};

/** The hosts of the web addresses written in a file, without a port or a sentence's full stop. */
function hostsIn(text: string): string[] {
  return [...text.matchAll(/https?:\/\/([a-z0-9.-]*[a-z0-9])/gi)].map((match) => match[1]!);
}

/** Every host in the web app's code, with the files that name it. */
function hostsOfThePages(): Map<string, string[]> {
  const found = new Map<string, string[]>();
  const files = readdirSync(WEB, { withFileTypes: true }).flatMap((entry) => {
    if (!entry.isDirectory()) return [entry.name];
    if (SKIPPED_FOLDERS.includes(entry.name)) return [];
    return readdirSync(new URL(`${entry.name}/`, WEB), { recursive: true, encoding: "utf8" }).map(
      (path) => `${entry.name}/${path}`,
    );
  });
  for (const file of files) {
    if (!isPageCode(file)) continue;
    for (const host of new Set(hostsIn(readFileSync(new URL(file, WEB), "utf8")))) {
      found.set(host, [...(found.get(host) ?? []), file]);
    }
  }
  return found;
}

describe("Claude's view of what the pages get without the API", () => {
  const found = hostsOfThePages();

  it("GivenEveryHostInThePages_WhenComparedWithTheTable_ThenEachHasAToolOrAReason", () => {
    // The map's tiles are only ever named in the page's code, so a scan that misses them is broken.
    expect([...found.keys()]).toContain("tiles.openfreemap.org");
    const missing = [...found].filter(([host]) => !(host in hosts));
    expect(
      missing.map(
        ([host, files]) =>
          `${host} (${files.join(", ")}) has no entry in ${TABLE}. Add it under hosts with the tool that gives Claude the same data, {"tools": ["get_forecast"]}, or with a short reason, {"reason": "a credit"}`,
      ),
    ).toEqual([]);
  });

  it("GivenTheTable_WhenNoPageNamesAHostAnyMore_ThenItsEntryGoes", () => {
    expect(Object.keys(hosts).filter((host) => !found.has(host))).toEqual([]);
  });

  it("GivenAFileNoPageIsMadeFrom_WhenTheCodeIsRead_ThenItIsSkipped", () => {
    const files = ["app/page.tsx", "lib/csp.ts", "next-env.d.ts", "app/page.test.tsx", "app/a.css"];
    expect(files.filter(isPageCode)).toEqual(["app/page.tsx", "lib/csp.ts"]);
  });

  it("GivenAnAddressInText_WhenItsHostIsRead_ThenWithoutPathPortOrFullStop", () => {
    expect(
      hostsIn("`https://a.example/{z}` http://localhost:* and https://b.example. 'https://${x}'"),
    ).toEqual(["a.example", "localhost", "b.example"]);
  });
});
