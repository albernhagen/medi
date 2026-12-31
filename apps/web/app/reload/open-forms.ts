"use client";
// The forms and sheets that are open with something the user may have typed (MEDI-647). While one
// is open the page's data is not loaded again. They sit in different parts of the page from the
// component that loads it (data-age.tsx), so the count lives here, outside React.
import { useEffect, useSyncExternalStore } from "react";

let open = 0;
const listeners = new Set<() => void>();

function change(by: number) {
  open += by;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export const formIsOpen = () => open > 0;

/** A form calls this with whether it is open; it counts as closed once it leaves the page. */
export function useOpenForm(isOpen: boolean): void {
  useEffect(() => {
    if (!isOpen) return;
    change(1);
    return () => change(-1);
  }, [isOpen]);
}

/** Whether any form is open, kept up to date. */
export const useFormIsOpen = () => useSyncExternalStore(subscribe, formIsOpen, () => false);
