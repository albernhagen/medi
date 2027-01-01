"use client";
// What the snow field gets after its first drawing: the likely range's panel, and the other elevations'
// lines (MEDI-653). When the page's data is loaded again (MEDI-647) or moves to another elevation, a
// new answer may come after the new hours. Each is lists with one value an hour, so one made for
// other hours or another elevation is not shown against the new ones.
import { useEffect, useState } from "react";

/**
 * The answer that belongs to `key`: `waiting` until the first one is in, and again while the key has
 * moved on and its answer isn't in yet. With the same key the last answer stays.
 */
export function useStreamed<T>(
  /** Never rejects: the server turns a failure into an answer that says so. */
  answer: Promise<T>,
  /** What the answer was made for, such as the page's hours, in one string so that equal ones match. */
  key: string,
  waiting: T,
): T {
  const [held, setHeld] = useState({ key, answer: waiting });
  useEffect(() => {
    let current = true;
    void answer.then((ready) => {
      if (current) setHeld({ key, answer: ready });
    });
    return () => {
      current = false;
    };
  }, [answer, key]);
  return held.key === key ? held.answer : waiting;
}
