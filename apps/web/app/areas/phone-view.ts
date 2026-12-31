// A phone shows the Areas page's table or its map, one at a time (MEDI-649): which one, kept on the
// device. No React or network code. The widths live in areas-phone.css; PHONE_QUERY matches them.

export type PhoneView = "list" | "map";

/** The localStorage key holding the view the user chose with the switch. */
export const VIEW_STORAGE_KEY = "medi.areasView";

/** The id of the switch's Map button, which "Show on map" goes to. */
export const MAP_TAB_ID = "areas-view-map";

/** design.md's phone: 700 px wide and narrower. */
export const PHONE_QUERY = "(max-width: 700px)";

/** Whether the screen is a phone's right now. For presses and effects, never while rendering. */
export const onPhone = (): boolean => window.matchMedia(PHONE_QUERY).matches;

/** The browser's storage for the device; null on the server or when reading it throws. */
export function deviceStore(): Storage | null {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
}

/** The view to open in: the list, unless the device holds "map". */
export function readView(store: Pick<Storage, "getItem"> | null): PhoneView {
  try {
    return store?.getItem(VIEW_STORAGE_KEY) === "map" ? "map" : "list";
  } catch {
    return "list";
  }
}

/** Keeps the view on the device; when storage is missing or throws, it lasts until the page closes. */
export function writeView(store: Pick<Storage, "setItem"> | null, view: PhoneView): void {
  try {
    store?.setItem(VIEW_STORAGE_KEY, view);
  } catch {
    // Blocked or full storage: the switch still works on this page.
  }
}
