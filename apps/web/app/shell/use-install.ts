"use client";
// Reads the browser for install.ts and acts on a press (MEDI-648). Everything it remembers is on
// `window.mediInstall`, which installScript sets up, so it lasts until the page is reloaded; a
// dismissal is also kept in localStorage.
import { useSyncExternalStore } from "react";
import {
  DISMISSED_KEY,
  INSTALL_EVENT,
  installView,
  PHONE_QUERY,
  STANDALONE_QUERY,
  type InstallView,
} from "./install";

/** Chrome's install offer; TypeScript's DOM types don't have it. */
interface PromptEvent {
  prompt: () => Promise<unknown>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

interface InstallState {
  prompt: PromptEvent | null;
  installed: boolean;
  dismissed: boolean;
}

function state(): InstallState {
  const w = window as unknown as { mediInstall?: InstallState };
  return (w.mediInstall ??= { prompt: null, installed: false, dismissed: false });
}

const listeners = new Set<() => void>();
const changed = () => listeners.forEach((listener) => listener());

function subscribe(listener: () => void) {
  listeners.add(listener);
  const media = [PHONE_QUERY, STANDALONE_QUERY].map((query) => window.matchMedia(query));
  media.forEach((list) => list.addEventListener("change", listener));
  window.addEventListener(INSTALL_EVENT, listener);
  return () => {
    listeners.delete(listener);
    media.forEach((list) => list.removeEventListener("change", listener));
    window.removeEventListener(INSTALL_EVENT, listener);
  };
}

function storedDismissal(): boolean {
  try {
    return localStorage.getItem(DISMISSED_KEY) === "1";
  } catch {
    return false; // Storage blocked.
  }
}

/** Medi was opened from its own icon. */
export const isStandalone = (): boolean =>
  window.matchMedia(STANDALONE_QUERY).matches ||
  // iPhones before iOS 17 say it only here.
  (navigator as Navigator & { standalone?: boolean }).standalone === true;

/** The view as text, so React sees no change while the answer stays the same. */
function snapshot(): string {
  const { prompt, installed, dismissed } = state();
  return JSON.stringify(
    installView({
      userAgent: navigator.userAgent,
      maxTouchPoints: navigator.maxTouchPoints,
      phone: window.matchMedia(PHONE_QUERY).matches,
      standalone: isStandalone(),
      installed,
      dismissed: dismissed || storedDismissal(),
      hasPrompt: prompt !== null,
    }),
  );
}

/** What to show about installing, or null on the server and the first paint. */
export function useInstall(): InstallView | null {
  const view = useSyncExternalStore(subscribe, snapshot, () => null);
  return view === null ? null : (JSON.parse(view) as InstallView);
}

export function dismissInstallNote() {
  state().dismissed = true;
  try {
    localStorage.setItem(DISMISSED_KEY, "1");
  } catch {
    // Storage blocked: the dismissal lasts until the page reloads.
  }
  changed();
}

let asking = false;

/** Opens the browser's install prompt. An offer works once, so it is dropped after the answer. */
export async function promptInstall() {
  const current = state();
  const offer = current.prompt;
  if (!offer || asking) return;
  asking = true;
  try {
    await offer.prompt();
    if ((await offer.userChoice).outcome === "accepted") current.installed = true;
  } catch {
    // The browser refused to open it: the offer is spent all the same.
  }
  asking = false;
  // A newer offer that came in the meantime stays.
  if (current.prompt === offer) current.prompt = null;
  changed();
}
