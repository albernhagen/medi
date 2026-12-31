// The browser's side of the kept pages (kept-pages.ts): turning them on, whether this page is a kept one
// and how old it is, and deleting them. A kept page is the same HTML the person loaded, with its load
// time in `data-kept` on <html>.
import { useSyncExternalStore } from "react";
import { isStandalone } from "../app/shell/use-install";
import { KEPT_FILES, KEPT_PAGES } from "./kept-pages";

/**
 * Starts keeping pages, in the installed app only: a browser on a shared computer keeps none. Not in
 * `next dev`, whose scripts change under the same name.
 */
export async function startKeeping(): Promise<void> {
  if (process.env.NODE_ENV !== "production" || !isStandalone()) return;
  if (!("serviceWorker" in navigator) || !("caches" in window)) return;
  try {
    await caches.open(KEPT_FILES);
    await navigator.serviceWorker.register("/sw.js");
  } catch {
    // Storage blocked or full: pages need a connection, as in a browser.
  }
}

/** Deletes every kept page on this device. The service worker does too, when it runs this page. */
export async function forgetKeptPages(): Promise<void> {
  try {
    await caches.delete(KEPT_PAGES);
  } catch {
    // No such storage here, so nothing was kept.
  }
}

const listeners = new Set<() => void>();
/** When the data on the kept page was loaded, by the page's own clock line. */
let firstLoad: string | null = null;

const root = (): HTMLElement | null =>
  typeof document === "undefined" ? null : (document.documentElement ?? null);

/** When the kept page on screen was loaded, or null for a page from the network. */
export function keptAt(): number | null {
  const at = Number(root()?.dataset?.kept);
  return at > 0 ? at : null;
}

/** Whether the kept page shows because Medi was slow to answer, not because it couldn't. */
export const keptForSlow = (): boolean => root()?.dataset?.keptSlow !== undefined;

/** The page now shows data from the network: the banner goes and the ratings are as sent. */
export function endKept(): void {
  if (keptAt() === null) return;
  delete root()!.dataset.kept;
  delete root()!.dataset.keptSlow;
  listeners.forEach((listener) => listener());
}

/** Tells a kept page's own data from data that a refresh or another view brought since. */
export function noteLoad(loadedAt: string): void {
  if (keptAt() === null) return;
  firstLoad ??= loadedAt;
  if (loadedAt !== firstLoad) endKept();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  // An app that comes back to the front may have slept past a forecast's end.
  document.addEventListener("visibilitychange", listener);
  const timer = setInterval(listener, 10_000);
  return () => {
    listeners.delete(listener);
    document.removeEventListener("visibilitychange", listener);
    clearInterval(timer);
  };
}

const MINUTE_MS = 60_000;

/** The end of the current minute, so the answer is the same all through it and never late. */
const now = () => (keptAt() === null ? null : (Math.floor(Date.now() / MINUTE_MS) + 1) * MINUTE_MS);

/**
 * The time to check a kept page's avalanche forecasts against, or null on a page from the network,
 * which the server has checked. Also null for the first paint, so that agrees with the kept HTML:
 * until then globals.css hides what could be out of date.
 */
export const useKeptNow = (): number | null => useSyncExternalStore(subscribe, now, () => null);
