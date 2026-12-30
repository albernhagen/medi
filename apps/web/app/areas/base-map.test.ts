import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import { BASE_MAP_TIMEOUT_MS, WORKER_PATH, isFatalMapError, loadBaseStyle } from "./base-map";
import { BASE_STYLE_URL } from "./map-style";

const style = { version: 8, sources: {}, layers: [{ id: "land", type: "background" }] };
const answer = (body: unknown, ok = true, status = 200) =>
  ({ ok, status, json: async () => body }) as unknown as Response;

describe("loadBaseStyle", () => {
  it("GivenTheHostSendsAStyle_ThenThatStyleFromOpenFreeMapOnly", async () => {
    const asked: string[] = [];
    const fetcher = vi.fn(async (url: string) => {
      asked.push(url);
      return answer(style);
    });
    await expect(loadBaseStyle(fetcher)).resolves.toEqual(style);
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(asked).toEqual([BASE_STYLE_URL]);
  });

  it.each([
    ["an error status", async () => answer(style, false, 503)],
    ["something that isn't a style", async () => answer({ version: 7, layers: "none" })],
    ["a page that isn't JSON", async () => ({ ok: true, json: async () => JSON.parse("<html>") })],
    [
      "no connection",
      async () => {
        throw new TypeError("Failed to fetch");
      },
    ],
  ])("Given %s_ThenItRejectsSoThePlainMapStays", async (_name, fetcher) => {
    await expect(loadBaseStyle(fetcher as never)).rejects.toBeDefined();
  });

  it("GivenTheHostNeverAnswers_ThenTheRequestIsStoppedAtTheTimeLimit", async () => {
    vi.useFakeTimers();
    try {
      const fetcher = (_url: string, { signal }: { signal: AbortSignal }) =>
        new Promise<Response>((_resolve, reject) =>
          signal.addEventListener("abort", () => reject(new Error("stopped"))),
        );
      const waiting = expect(loadBaseStyle(fetcher)).rejects.toThrow("stopped");
      await vi.advanceTimersByTimeAsync(BASE_MAP_TIMEOUT_MS);
      await waiting;
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("isFatalMapError", () => {
  it("GivenAWholeSourceCantLoad_ThenThePlainMapStays", () => {
    expect(isFatalMapError({ sourceId: "openmaptiles" })).toBe(true);
  });

  it.each([
    ["one tile", { sourceId: "openmaptiles", tile: {} }],
    ["an icon or a font range", {}],
  ])("Given %s fails_ThenTheBaseMapStaysWithAGap", (_name, event) => {
    expect(isFatalMapError(event)).toBe(false);
  });
});

describe("the map library's worker", () => {
  it("GivenTheBuild_ThenTheWorkerIsCopiedToWhereTheMapLoadsItFrom", () => {
    // The copy is made before every build and dev run, and is never committed.
    const pkg = JSON.parse(readFileSync(new URL("../../package.json", import.meta.url), "utf8"));
    expect(pkg.scripts.build).toMatch(/^node scripts\/copy-map-worker\.mjs && next build$/);
    expect(pkg.scripts.dev).toMatch(/^node scripts\/copy-map-worker\.mjs && /);
    const script = readFileSync(
      new URL("../../scripts/copy-map-worker.mjs", import.meta.url),
      "utf8",
    );
    expect(script).toContain(`"public", "${WORKER_PATH.slice(1)}"`);
    // Pinned, so an upgrade is a reviewed change.
    expect(pkg.dependencies["maplibre-gl"]).toMatch(/^\d+\.\d+\.\d+$/);
  });
});
