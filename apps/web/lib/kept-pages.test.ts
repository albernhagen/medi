import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { forgetKeptPages, keepPage } from "./kept-pages";

// What the page hands the service worker (MEDI-651), on a stand-in for the browser. Making the copy
// needs a real page: e2e/offline-pages.spec.ts.

let sent: object[];
let answers: boolean;
let registered: boolean;
let deleted: string[];
const register = vi.fn(async () => {});

beforeEach(() => {
  sent = [];
  answers = true;
  registered = true;
  deleted = [];
  register.mockClear();
  const active = {
    postMessage: (message: object, ports: MessagePort[] = []) => {
      sent.push(message);
      if (answers) ports[0]?.postMessage("done");
    },
  };
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal("window", globalThis);
  vi.stubGlobal("navigator", {
    serviceWorker: {
      register,
      getRegistration: async () => (registered ? { active } : undefined),
      ready: Promise.resolve({ active }),
    },
  });
  vi.stubGlobal("caches", {
    keys: async () => ["medi-kept-1", "other"],
    delete: async (name: string) => deleted.push(name),
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("keepPage in a browser tab", () => {
  it("GivenAWorkerThatIsThere_ThenItOnlyHearsWhichAreasExist", async () => {
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    expect(sent).toEqual([{ type: "loaded", account: "ann", page: null, areas: ["a1"] }]);
    await keepPage("ann", { loadedAt: 1, area: "a1" }, null);
    expect(sent).toHaveLength(1);
    expect(register).not.toHaveBeenCalled();
  });

  it("GivenNoWorker_ThenNoneIsInstalled", async () => {
    registered = false;
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    vi.stubGlobal("navigator", {});
    await keepPage("ann", { loadedAt: 1 }, ["a1"]);
    expect(sent).toEqual([]);
    expect(register).not.toHaveBeenCalled();
  });
});

describe("forgetKeptPages", () => {
  it("GivenTheWorker_ThenItDeletesThem", async () => {
    await forgetKeptPages();
    expect(sent).toEqual([{ type: "forget" }]);
    expect(deleted).toEqual([]);
  });

  it("GivenAWorkerThatDoesntAnswer_ThenThePageDeletesThem", async () => {
    vi.useFakeTimers();
    answers = false;
    const done = forgetKeptPages();
    await vi.advanceTimersByTimeAsync(3_000);
    await done;
    expect(deleted).toEqual(["medi-kept-1"]);
  });

  it("GivenNoWorker_ThenNothingHappens", async () => {
    registered = false;
    await forgetKeptPages();
    vi.stubGlobal("navigator", {});
    await forgetKeptPages();
    expect([sent, deleted]).toEqual([[], []]);
  });
});
