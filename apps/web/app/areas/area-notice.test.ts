import { afterEach, describe, expect, it, vi } from "vitest";

import { leaveNotice, NOTICE_MAX_AGE_MS, takeNotice } from "./area-controls";

/** A sessionStorage that keeps its items in a map, as a browser tab does. */
function storage() {
  const items = new Map<string, string>();
  return {
    items,
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
    removeItem: (key: string) => void items.delete(key),
  };
}

const broken = () => {
  throw new Error("storage is off");
};

describe("the sentence a deleted area's forecast page leaves for the Areas page", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("is read once by the Areas page and then gone", () => {
    const session = storage();
    vi.stubGlobal("window", { sessionStorage: session });

    leaveNotice("Deleted Red Mountain Pass.", 1_000);

    expect(takeNotice(1_500)).toBe("Deleted Red Mountain Pass.");
    expect(takeNotice(1_600)).toBe("");
    expect(session.items.size).toBe(0);
  });

  it("is empty when nothing was left", () => {
    vi.stubGlobal("window", { sessionStorage: storage() });

    expect(takeNotice()).toBe("");
  });

  it("is dropped unsaid once it is older than the limit, and removed", () => {
    const session = storage();
    vi.stubGlobal("window", { sessionStorage: session });
    leaveNotice("Deleted Red Mountain Pass.", 1_000);

    expect(takeNotice(1_000 + NOTICE_MAX_AGE_MS + 1)).toBe("");
    expect(session.items.size).toBe(0);
  });

  it("is still said at the limit", () => {
    vi.stubGlobal("window", { sessionStorage: storage() });
    leaveNotice("Deleted Red Mountain Pass.", 1_000);

    expect(takeNotice(1_000 + NOTICE_MAX_AGE_MS)).toBe("Deleted Red Mountain Pass.");
  });

  it.each([
    ["text that isn't the saved shape", "Deleted Red Mountain Pass."],
    ["a sentence with no time", JSON.stringify({ text: "Deleted X." })],
    ["a time from the future", JSON.stringify({ text: "Deleted X.", at: 9_000 })],
    ["null", "null"],
  ])("ignores and removes %s", (_name, raw) => {
    const session = storage();
    session.items.set("medi:areas-notice", raw);
    vi.stubGlobal("window", { sessionStorage: session });

    expect(takeNotice(2_000)).toBe("");
    expect(session.items.size).toBe(0);
  });

  it("does nothing, without an error, when storage refuses", () => {
    vi.stubGlobal("window", {
      sessionStorage: { getItem: broken, setItem: broken, removeItem: broken },
    });

    expect(() => leaveNotice("Deleted Red Mountain Pass.")).not.toThrow();
    expect(takeNotice()).toBe("");
  });

  it("does nothing, without an error, where there is no window", () => {
    expect(() => leaveNotice("Deleted Red Mountain Pass.")).not.toThrow();
    expect(takeNotice()).toBe("");
  });
});
