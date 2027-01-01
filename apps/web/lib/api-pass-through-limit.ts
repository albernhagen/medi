// The limit on failed calls to the paths the web server passes on to the API (MEDI-831, ADR-0343). The
// API looks up at most 120 tokens a minute for everyone together, real or made up. Without a limit here,
// one caller with made-up tokens could use those up and stop Claude for everybody (R-MEDI-830-2). Pure:
// the caller passes the time in.

/** Failed calls one address may make in any 60 seconds. After that every call from it waits. */
export const FAILED_CALLS_PER_MINUTE = 30;
/**
 * Calls from one address that may wait for the API at once. A call counts as failed only once the API
 * has answered, so without this a burst sent all at once would pass. The two together keep one address
 * under the API's 120 in any 60 seconds, wherever the API's own minute starts. A call that works frees
 * its place and leaves no count.
 */
export const CALLS_AT_ONCE = 60;
/** The most addresses remembered, so a flood from many can't fill the memory. */
export const MAX_ADDRESSES = 10_000;

const WINDOW_MS = 60_000;

/** `failures` holds when the last failed calls ended, oldest first, and no more than the limit needs. */
type Count = { failures: number[]; open: number };

export type FailedCallLimit = {
  /** Null when the call may go on, and then `end` must follow. Otherwise the seconds to wait. */
  start: (address: string, nowMs: number) => number | null;
  end: (address: string, failed: boolean, nowMs: number) => void;
};

export function failedCallLimit(): FailedCallLimit {
  /** Only addresses with a call open or a failure in the last minute. */
  const counts = new Map<string, Count>();
  /** Drops the failures that are a minute old or more. */
  function forgetOld({ failures }: Count, nowMs: number) {
    const recent = failures.findIndex((atMs) => nowMs - atMs < WINDOW_MS);
    failures.splice(0, recent === -1 ? failures.length : recent);
  }

  function makeRoom(nowMs: number) {
    if (counts.size < MAX_ADDRESSES) return;
    for (const [address, count] of counts) {
      forgetOld(count, nowMs);
      if (count.open === 0 && count.failures.length === 0) counts.delete(address);
    }
    const [oldest] = counts.keys();
    if (counts.size >= MAX_ADDRESSES && oldest !== undefined) counts.delete(oldest);
  }

  return {
    start(address, nowMs) {
      let count = counts.get(address);
      if (!count) {
        makeRoom(nowMs);
        count = { failures: [], open: 0 };
        counts.set(address, count);
      }
      forgetOld(count, nowMs);
      const [oldest] = count.failures;
      if (count.failures.length >= FAILED_CALLS_PER_MINUTE && oldest !== undefined) {
        return Math.ceil((oldest + WINDOW_MS - nowMs) / 1000);
      }
      if (count.open >= CALLS_AT_ONCE) return 1;
      count.open += 1;
      return null;
    },
    end(address, failed, nowMs) {
      const count = counts.get(address);
      if (!count) return;
      count.open = Math.max(0, count.open - 1);
      forgetOld(count, nowMs);
      if (failed) {
        count.failures.push(nowMs);
        if (count.failures.length > FAILED_CALLS_PER_MINUTE) count.failures.shift();
      }
      if (count.open === 0 && count.failures.length === 0) counts.delete(address);
    },
  };
}

/**
 * Who a call is counted against, from X-Forwarded-For. Google's front end adds the address it saw at the
 * end; everything before that is what the caller wrote, so only the last entry counts. An IPv6 address is
 * cut to its first 64 bits, which is what one customer gets, so changing the rest doesn't help.
 */
export function callerAddress(forwardedFor: string | null): string {
  const last = forwardedFor?.split(",").at(-1)?.trim() ?? "";
  // IPv4, on its own or written inside IPv6 ("::ffff:192.0.2.1").
  if (!last.includes(":") || last.includes(".")) return last.slice(last.lastIndexOf(":") + 1);
  const [head = [], tail = []] = last
    .toLowerCase()
    .split("::")
    .map((part) => part.split(":").filter(Boolean));
  const zeros = Array<string>(Math.max(0, 8 - head.length - tail.length)).fill("0");
  return [...head, ...zeros, ...tail].slice(0, 4).join(":");
}
