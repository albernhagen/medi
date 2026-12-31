"use client";
// Keeps the page on screen for when there is no connection (MEDI-651, lib/kept-pages.ts), and deletes
// the kept pages where the session has ended. Both draw nothing.
import { useEffect } from "react";
import { forgetKeptPages, keepPage, type KeptFacts } from "../../lib/kept-pages";

/** Longer than React may hold back the last parts that streamed in. */
const SETTLE_MS = 1_000;

/**
 * The server sends this after every part of the page (kept-page.tsx), so a load that fails or is cut
 * off never gets here. It runs again when a Refresh or another view brings new data.
 */
export function KeepPage({
  account,
  facts,
  areas,
}: {
  account: string;
  /** Null for a page that isn't worth keeping. */
  facts: KeptFacts | null;
  /** The saved areas' ids, when the page read them for its list. */
  areas: string[] | null;
}) {
  const props = JSON.stringify({ facts, areas });
  useEffect(() => {
    const read = JSON.parse(props) as { facts: KeptFacts | null; areas: string[] | null };
    let timer: ReturnType<typeof setTimeout> | undefined;
    const settle = () => {
      timer = setTimeout(() => void keepPage(account, read.facts, read.areas), SETTLE_MS);
    };
    if (document.readyState === "complete") settle();
    else window.addEventListener("load", settle, { once: true });
    return () => {
      clearTimeout(timer);
      window.removeEventListener("load", settle);
    };
  }, [account, props]);
  return null;
}

/** On the sign-in page of someone with no session: nothing of an earlier one stays on the device. */
export function ForgetKeptPages() {
  useEffect(() => void forgetKeptPages(), []);
  return null;
}
