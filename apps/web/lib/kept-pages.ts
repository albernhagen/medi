// The browser's side of the pages the installed app keeps for when there is no connection (MEDI-651,
// ADR-0334): makes a still copy of the page on screen and hands it to the service worker (public/sw.js),
// which stores and shows it. The copy is made from what the person's own page load put on screen, so it
// asks the network for nothing, and a Refresh or a change of view updates it too.
import { isStandalone } from "../app/shell/use-install";

/** What the service worker looks a page up by. */
export interface KeptFacts {
  /** When the server loaded the page's data, in ms. */
  loadedAt: number;
  /** The saved area's id; none for the Areas page. */
  area?: string;
  /** The forecast's view, by its name now and then its old ones. */
  views?: string[];
  latitude?: number;
  longitude?: number;
  /** The elevation the forecast is for. */
  feet?: number;
}

/** A part that goes when the avalanche forecast's valid time passes, and what takes its place. */
interface KeptPart {
  until: string;
  current: string;
  after: string;
}

export interface PageCopy {
  html: string;
  parts: KeptPart[];
  /** The addresses of the page's style sheets. */
  styles: string[];
}

/** Longer than any page of Medi by a few times; a longer one isn't kept. */
const MAX_HTML = 8_000_000;

/**
 * What a still copy can't use: scripts, controls that need Medi, the maps (their tiles aren't kept) and
 * ages counted when the copy was made. The banner says when the page was loaded.
 */
const LEFT_OUT = [
  "script, noscript, template, iframe, canvas, dialog, meta[http-equiv], next-route-announcer",
  "link:not([rel='stylesheet'])",
  ".shell-foot, .place-search, .use-location, .install-note",
  ".data-age, .data-age-note, .refresh-button, .freshness-age",
  ".area-head-top button, .area-head-save, .area-manage, .elevation-switch",
  ".areas-map, .areas-map-column, .areas-view-switch, .show-on-map, .more-elevations",
  ".official-columns, .model-notes form, .model-notes button",
].join();

/** The page on screen as text, without its live parts. The parts that can expire are kept apart. */
export function copyPage(page: Document): PageCopy {
  const root = page.documentElement.cloneNode(true) as HTMLElement;
  root.querySelectorAll(LEFT_OUT).forEach((element) => element.remove());
  // A phone may have been showing the map.
  root.querySelector(".areas-views")?.setAttribute("data-view", "list");
  // The list takes the map's room.
  root.querySelector(".areas-columns")?.classList.remove("areas-columns");
  // Pinned while the page was scrolled; the copy opens at its top.
  const bar = root.querySelector<HTMLElement>(".area-nav");
  bar?.classList.remove("pinned", "away", "cut-start", "cut-end");
  bar?.removeAttribute("style");
  bar?.querySelector(".area-nav-name")?.remove();
  for (const control of root.querySelectorAll("button, input, select, textarea")) {
    // The worker's script runs the Areas table's column buttons. Nothing runs the others.
    if (!control.hasAttribute("data-shows-group")) control.setAttribute("disabled", "");
  }

  // Backwards, so a part inside another is taken out first.
  const parts = [...root.querySelectorAll<HTMLElement>("[data-valid-until]")]
    .reverse()
    .map((part, n): KeptPart => {
      const { validUntil, afterExpiry } = part.dataset;
      const after = part.cloneNode(false) as HTMLElement;
      after.removeAttribute("data-valid-until");
      after.removeAttribute("data-after-expiry");
      after.classList.add("after-expiry");
      after.textContent = afterExpiry ?? "";
      part.replaceWith(page.createComment(`medi-kept-part-${n}`));
      return {
        until: validUntil!,
        current: part.outerHTML,
        after: afterExpiry ? after.outerHTML : "",
      };
    });
  root.querySelector("body")!.prepend(page.createComment("medi-kept-banner"));
  const styles = [...root.querySelectorAll("link[rel='stylesheet']")].map(
    (link) => new URL(link.getAttribute("href")!, page.baseURI).pathname,
  );
  return { html: root.outerHTML, parts, styles };
}

/** Whether every file is one of the app's own built ones, which are all the worker keeps. */
const ownFiles = (styles: string[]) => styles.every((path) => path.startsWith("/_next/static/"));

/**
 * Hands the worker the page on screen, and the saved areas' ids when the page read them, so it can
 * delete the forecast of an area that is gone. Only the installed app keeps pages. A browser tab only
 * tidies, because it may share the installed app's store.
 */
export async function keepPage(
  account: string,
  facts: KeptFacts | null,
  areas: string[] | null,
): Promise<void> {
  try {
    const { serviceWorker } = navigator;
    if (!serviceWorker) return;
    const keeps = facts !== null && isStandalone();
    if (keeps) await serviceWorker.register("/sw.js");
    else if (!areas || !(await serviceWorker.getRegistration())) return;
    const { active } = await serviceWorker.ready;
    const copy = keeps ? copyPage(document) : null;
    const page =
      copy && copy.html.length <= MAX_HTML && ownFiles(copy.styles) ? { facts, ...copy } : null;
    if (page || areas) active!.postMessage({ type: "loaded", account, page, areas });
  } catch {
    // No worker or no storage: Medi works as before, with nothing kept.
  }
}

/** How long to wait for the worker before deleting the pages without it. */
const FORGET_TIMEOUT_MS = 3_000;

/** Deletes every kept page on this device: at sign-out, and where the session has ended. */
export async function forgetKeptPages(): Promise<void> {
  try {
    const registration = await navigator.serviceWorker?.getRegistration();
    if (!registration?.active) return; // Nothing was ever kept.
    const { port1, port2 } = new MessageChannel();
    const done = new Promise((resolve, reject) => {
      port1.onmessage = resolve;
      setTimeout(reject, FORGET_TIMEOUT_MS, new Error("no answer"));
    });
    registration.active.postMessage({ type: "forget" }, [port2]);
    await done.catch(async () => {
      for (const name of await caches.keys()) {
        if (name.startsWith("medi-kept-")) await caches.delete(name);
      }
    });
    port1.close();
  } catch {
    // Storage is blocked, so nothing is kept.
  }
}
