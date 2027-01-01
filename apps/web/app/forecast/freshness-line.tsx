"use client";
// The one line that says how fresh a part of the area page is (MEDI-756): "Weather forecast from Thu,
// Dec 31, 2:17 AM MST (3 hours ago)". The age comes from the browser's clock, so a page kept open or
// cached never shows a wrong one; the server, and a browser without JavaScript, show the time alone.
import { useEffect, useState } from "react";
import { ageText, isOld, type Dated } from "./freshness";
import "./freshness.css";

const MINUTE_MS = 60_000;

/** The browser's clock, each minute and when the page is shown again; null in the first render. */
function useNow(): number | null {
  const [now, setNow] = useState<number | null>(null);
  useEffect(() => {
    const tick = () => setNow(Date.now());
    tick();
    const timer = setInterval(tick, MINUTE_MS);
    document.addEventListener("visibilitychange", tick);
    window.addEventListener("pageshow", tick);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
      window.removeEventListener("pageshow", tick);
    };
  }, []);
  return now;
}

/** Text for inside a paragraph, with no full stop. Quiet when fresh; in ink and "Old:" past its limit. */
export function FreshnessLine({
  what,
  whatOld = what,
  at,
}: {
  /** What the time is of, with its verb or preposition: "Weather forecast from", "Issued". */
  what: string;
  /** In place of `what` past the limit, when `what` is only true before it, such as "still in force". */
  whatOld?: string;
  at: Dated;
}) {
  const now = useNow();
  const age = now === null ? null : ageText(at.iso, now);
  const old = now !== null && isOld(at, now);
  return (
    <span className={old ? "freshness old" : "freshness"}>
      {old ? "Old: " : null}
      {old ? whatOld : what} <time dateTime={at.iso}>{at.text}</time>
      {age ? <span className="freshness-age"> ({age})</span> : null}
      {at.expires ? (
        <>
          {/* Never the word "expired" (design.md, States). A source that expires is old from then on. */}
          , {old ? "ran until" : "expires"} <time dateTime={at.expires.iso}>{at.expires.text}</time>
        </>
      ) : null}
    </span>
  );
}
