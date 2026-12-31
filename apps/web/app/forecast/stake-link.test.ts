import { describe, expect, it, vi } from "vitest";

import { createStakeLinkStore } from "./stake-link";

describe("the link between the 14-day strip and the stake", () => {
  it("passes a pressed day's date to the field that registered", () => {
    const store = createStakeLinkStore("2026-02-20");
    const move = vi.fn();
    store.register(move);

    store.moveTo("2026-02-23");

    expect(move).toHaveBeenCalledExactlyOnceWith("2026-02-23");
  });

  it("takes the pressed day itself in a view without the field (MEDI-706)", () => {
    const store = createStakeLinkStore("2026-02-20");
    const listener = vi.fn();
    store.subscribe(listener);

    store.moveTo("2026-02-23");

    expect(store.getDate()).toBe("2026-02-23");
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("stops moving a field once it has unregistered", () => {
    const store = createStakeLinkStore(null);
    const move = vi.fn();
    const unregister = store.register(move);

    unregister();
    store.moveTo("2026-02-23");

    expect(move).not.toHaveBeenCalled();
  });

  it("keeps a newer field when an older one unregisters late", () => {
    const store = createStakeLinkStore(null);
    const older = vi.fn();
    const newer = vi.fn();
    const unregisterOlder = store.register(older);
    store.register(newer);

    unregisterOlder();
    store.moveTo("2026-02-23");

    expect(older).not.toHaveBeenCalled();
    expect(newer).toHaveBeenCalledExactlyOnceWith("2026-02-23");
  });

  it("starts on the first date and tells listeners when the field reports a new one", () => {
    const store = createStakeLinkStore("2026-02-20");
    const listener = vi.fn();
    store.subscribe(listener);
    expect(store.getDate()).toBe("2026-02-20");

    store.report("2026-02-21");

    expect(store.getDate()).toBe("2026-02-21");
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("does not wake listeners for the same date, or after they unsubscribe", () => {
    const store = createStakeLinkStore("2026-02-20");
    const listener = vi.fn();
    const unsubscribe = store.subscribe(listener);

    store.report("2026-02-20");
    unsubscribe();
    store.report("2026-02-22");

    expect(listener).not.toHaveBeenCalled();
    expect(store.getDate()).toBe("2026-02-22");
  });
});
