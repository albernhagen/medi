// Installing Medi on a phone (MEDI-648): whether to offer it and which steps to give. Plain
// functions and fixed values only; use-install.ts reads the browser and the components draw.

/** A phone: a touch screen 700 px wide or narrower (design.md's phone width). */
export const PHONE_QUERY = "(pointer: coarse) and (max-width: 700px)";

/** True when Medi was opened from its own icon (the manifest's display). */
export const STANDALONE_QUERY = "(display-mode: standalone)";

/** The localStorage key saying the person dismissed the note on this device. */
export const DISMISSED_KEY = "medi-install-dismissed";

/** The window event that says the browser's install state changed. */
export const INSTALL_EVENT = "medi-install";

/**
 * Runs in <head> before the page's scripts load, because Android Chrome may offer its install
 * prompt (beforeinstallprompt) before React is there to hear it. It keeps the offer on
 * `window.mediInstall`. It also stops the browser's own banner where Medi has a button instead: on a
 * phone, signed in, and not on /welcome, which hides the footer that holds the button.
 */
export const installScript = (signedIn: boolean) =>
  `(function(w){var s=w.mediInstall={prompt:null,installed:false,dismissed:false};function tell(){w.dispatchEvent(new Event(${JSON.stringify(INSTALL_EVENT)}))}w.addEventListener("beforeinstallprompt",function(e){if(${signedIn}&&w.location.pathname!=="/welcome"&&w.matchMedia(${JSON.stringify(PHONE_QUERY)}).matches)e.preventDefault();s.prompt=e;s.installed=false;tell()});w.addEventListener("appinstalled",function(){s.prompt=null;s.installed=true;tell()})})(window)`;

/**
 * - "prompt": a button that opens the browser's own install prompt
 * - "safari": Safari's Share button, then Add to Home Screen
 * - "ios-other": another iPhone browser's Share menu, then Add to Home Screen
 * - "menu": the browser's menu, in words
 */
export type InstallSteps = "prompt" | "safari" | "ios-other" | "menu";

export interface InstallFacts {
  userAgent: string;
  maxTouchPoints: number;
  /** PHONE_QUERY matches. */
  phone: boolean;
  /** Running as the installed app. */
  standalone: boolean;
  /** The browser said it installed Medi, or the person accepted its prompt. */
  installed: boolean;
  dismissed: boolean;
  /** The browser has offered an install prompt that isn't used up. */
  hasPrompt: boolean;
}

export interface InstallView {
  /** The note on the Areas page. */
  note: boolean;
  /** The permanent "Install Medi on this phone" entry in the footer. */
  entry: boolean;
  steps: InstallSteps;
}

/** iPadOS calls itself a Mac, and is told apart by its touch screen. */
export function isIos(userAgent: string, maxTouchPoints: number): boolean {
  return /iPhone|iPad|iPod/.test(userAgent) || (/Macintosh/.test(userAgent) && maxTouchPoints > 1);
}

/** Safari itself says "Version/x … Safari/y"; other iOS browsers and in-app pages don't. */
function isSafari(userAgent: string): boolean {
  return (
    /Version\/[\d.]+.*Safari\//.test(userAgent) &&
    !/CriOS|FxiOS|EdgiOS|OPiOS|OPT\/|GSA\/|DuckDuckGo|Ddg\//.test(userAgent)
  );
}

function installSteps({ userAgent, maxTouchPoints, hasPrompt }: InstallFacts): InstallSteps {
  if (hasPrompt) return "prompt";
  if (!isIos(userAgent, maxTouchPoints)) return "menu";
  return isSafari(userAgent) ? "safari" : "ios-other";
}

/** What to show. The components that ask are on signed-in pages only. */
export function installView(facts: InstallFacts): InstallView {
  const offer = facts.phone && !facts.standalone && !facts.installed;
  return { note: offer && !facts.dismissed, entry: offer, steps: installSteps(facts) };
}
