"use client";
// Runs on every signed-in page load where notifications were turned on (MEDI-588): browsers drop a
// subscription at times, and only the page can make a new one. It draws nothing. A browser where
// nobody turned them on asks the server nothing.
import { useEffect } from "react";
import { checkDevice, readMark, type CheckActions } from "./this-device";

export function KeepDevice({ actions }: { actions: CheckActions }) {
  useEffect(() => {
    if (readMark()) void checkDevice(actions);
    // Once for each page load: the layout stays while the person moves between pages.
  }, []);
  return null;
}
