import { describe, expect, it } from "vitest";
import {
  callerAddress,
  CALLS_AT_ONCE,
  FAILED_CALLS_PER_MINUTE,
  failedCallLimit,
  MAX_ADDRESSES,
  type FailedCallLimit,
} from "./api-pass-through-limit";

const NOW = 1_800_000_000_000;

/** One call from start to end. Returns the seconds to wait when it was refused. */
function call(limit: FailedCallLimit, address: string, failed: boolean, nowMs = NOW) {
  const wait = limit.start(address, nowMs);
  if (wait === null) limit.end(address, failed, nowMs);
  return wait;
}
const times = (n: number, run: () => unknown) => Array.from({ length: n }, run);

describe("failedCallLimit", () => {
  it("GivenThirtyFailedCallsInAMinute_WhenAnotherComes_ThenItWaitsUntilTheMinuteEnds", () => {
    const limit = failedCallLimit();
    expect(times(30, () => call(limit, "a", true))).toEqual(times(30, () => null));
    expect(call(limit, "a", true, NOW + 15_500)).toBe(45);
    // A call that would have worked waits too: only the API can tell.
    expect(call(limit, "a", false, NOW + 59_000)).toBe(1);
    expect(call(limit, "b", true)).toBeNull();
    expect(call(limit, "a", true, NOW + 60_000)).toBeNull();
    expect(call(limit, "a", true, NOW + 60_001)).toBeNull();
  });

  it("GivenBurstsOnBothSidesOfAMinute_WhenAllFail_ThenTheSecondOneWaits", () => {
    const limit = failedCallLimit();
    const burst = (nowMs: number) => {
      const sent = times(500, () => limit.start("a", nowMs)).filter((wait) => wait === null).length;
      times(sent, () => limit.end("a", true, nowMs));
      return sent;
    };
    call(limit, "a", true);
    expect(burst(NOW + 59_000)).toBe(CALLS_AT_ONCE);
    // A minute after the first failure. The burst a second ago still counts.
    expect(burst(NOW + 60_000)).toBe(0);
    expect(call(limit, "a", true, NOW + 60_000)).toBe(59);
    expect(burst(NOW + 119_000)).toBe(CALLS_AT_ONCE);
  });

  it("GivenFailuresSpreadOverAMinute_WhenTheOldOnesPass_ThenOnlyTheLastSixtySecondsCount", () => {
    const limit = failedCallLimit();
    times(15, () => call(limit, "a", true));
    times(15, () => call(limit, "a", true, NOW + 50_000));
    expect(call(limit, "a", true, NOW + 55_000)).toBe(5);
    const waits = times(15, () => call(limit, "a", true, NOW + 60_000));
    expect(waits).toEqual(times(15, () => null));
    expect(call(limit, "a", true, NOW + 60_000)).toBe(50);
  });

  it("GivenAnyNumberOfCallsThatWork_WhenOneFails_ThenTheyWereNeverCounted", () => {
    const limit = failedCallLimit();
    for (const wait of times(1_000, () => call(limit, "claude", false))) expect(wait).toBeNull();
    for (const wait of times(29, () => call(limit, "claude", true))) expect(wait).toBeNull();
    for (const wait of times(1_000, () => call(limit, "claude", false))) expect(wait).toBeNull();
  });

  it("GivenABurstSentAllAtOnce_WhenAllFail_ThenOneAddressStaysUnderTheApis120Lookups", () => {
    const limit = failedCallLimit();
    times(FAILED_CALLS_PER_MINUTE - 1, () => call(limit, "a", true));
    const waits = times(500, () => limit.start("a", NOW));
    const sent = waits.filter((wait) => wait === null).length;
    expect(sent).toBe(CALLS_AT_ONCE);
    expect(waits.at(-1)).toBe(1);
    expect(sent + FAILED_CALLS_PER_MINUTE - 1).toBeLessThan(120);
    times(sent, () => limit.end("a", true, NOW));
    expect(limit.start("a", NOW)).toBe(60);
  });

  it("GivenMoreAddressesThanItRemembers_WhenTheyFail_ThenTheOldestIsForgotten", () => {
    const limit = failedCallLimit();
    times(30, () => call(limit, "first", true));
    expect(call(limit, "first", true)).toBe(60);
    for (let i = 1; i < MAX_ADDRESSES; i++) call(limit, `other-${i}`, true);
    expect(call(limit, "first", true)).toBe(60);
    call(limit, "one-more", true);
    expect(call(limit, "first", true)).toBeNull();
  });
});

describe("callerAddress", () => {
  it.each([
    ["203.0.113.7", "203.0.113.7"],
    // Everything but the last entry is what the caller wrote.
    ["198.51.100.1, 10.0.0.1, 203.0.113.7", "203.0.113.7"],
    ["::ffff:203.0.113.7", "203.0.113.7"],
    ["2001:db8:1:2:3:4:5:6", "2001:db8:1:2"],
    ["2001:DB8:1:2::9", "2001:db8:1:2"],
    ["2001:db8::9", "2001:db8:0:0"],
    ["2001::1:2:3:4:5", "2001:0:0:1"],
    ["::1", "0:0:0:0"],
    [null, ""],
  ])("GivenXForwardedFor %s_WhenRead_ThenTheCallerIs %s", (header, address) => {
    expect(callerAddress(header)).toBe(address);
  });
});
