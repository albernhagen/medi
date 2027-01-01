// The rule for the time the hourly charts show, and when it is pinned (MEDI-622). Until it is pinned
// the time follows the pointer; pinned, only a click, a finger's drag, the slider or a day card
// moves it. Beside it, the rule for when the marker's overlay is drawn: its line, dots and card
// (MEDI-819). The time itself always stays. No React, so every case is unit tested here.

import { hourAt, xAt } from "./stake";

export interface ChosenTime {
  hour: number;
  pinned: boolean;
}

export type TimeEvent =
  /** The pointer is on a chart: a mouse moving or pressing, or a finger dragging sideways. */
  | { kind: "point"; hour: number; mouse: boolean }
  /** A click or a tap on a chart. `onMarker` is whether it hit the marker. */
  | { kind: "click"; hour: number; onMarker: boolean }
  /** The slider, which carries the pin with it. */
  | { kind: "slide"; hour: number }
  /** A reload or another range of days, which carry the pin with them too. */
  | { kind: "move"; hour: number }
  /** Enter on the slider, at the hour shown. */
  | { kind: "toggle"; hour: number }
  /** Escape, the Release button, or a choice that clears the pin. */
  | { kind: "release" }
  /**
   * A mouse has come onto a chart, maybe without moving: the page scrolled under it. The stake keeps
   * its hour. `hour` is where the mouse is, for the season chart, whose hidden marker keeps no date.
   */
  | { kind: "enter"; hour?: number }
  /** A mouse has left the chart. */
  | { kind: "leave" }
  /** A click or a tap that is not on the charts. */
  | { kind: "outside"; mouse: boolean }
  /** The keyboard's focus is in the charts, or has left them. */
  | { kind: "focus" }
  | { kind: "blur" };

/** The same object when nothing changed, so React draws nothing. */
const changed = (time: ChosenTime, hour: number, pinned: boolean): ChosenTime =>
  time.hour === hour && time.pinned === pinned ? time : { hour, pinned };

export function nextTime(time: ChosenTime, event: TimeEvent): ChosenTime {
  switch (event.kind) {
    case "point":
      return time.pinned && event.mouse ? time : changed(time, event.hour, time.pinned);
    case "click":
      return time.pinned && event.onMarker
        ? changed(time, time.hour, false)
        : changed(time, event.hour, true);
    case "slide":
    case "move":
      return changed(time, event.hour, time.pinned);
    case "toggle":
      return changed(time, event.hour, !time.pinned);
    case "release":
      return changed(time, time.hour, false);
    case "outside":
      // A finger has no way to point elsewhere, so its tap outside puts the marker away for good. A
      // mouse user clicks other things while they read a pinned time.
      return event.mouse ? time : changed(time, time.hour, false);
    case "enter":
    case "leave":
    case "focus":
    case "blur":
      return time;
  }
}

/** What keeps the overlay drawn when no time is pinned (MEDI-819). */
export interface Overlay {
  /** A mouse is over a chart, or dragging from one. */
  over: boolean;
  /** The keyboard's focus is in the charts. */
  focus: boolean;
  /** A finger's drag, the slider or a day in the address left it there until the reader moves on. */
  kept: boolean;
}

export const NO_OVERLAY: Overlay = { over: false, focus: false, kept: false };

export const overlayShown = (overlay: Overlay, pinned: boolean): boolean =>
  pinned || overlay.over || overlay.focus || overlay.kept;

export function nextOverlay(overlay: Overlay, event: TimeEvent): Overlay {
  const set = (over: boolean, focus: boolean, kept: boolean): Overlay =>
    over === overlay.over && focus === overlay.focus && kept === overlay.kept
      ? overlay
      : { over, focus, kept };
  const { over, focus, kept } = overlay;
  switch (event.kind) {
    case "point":
      return event.mouse ? set(true, focus, false) : set(over, focus, true);
    case "click":
      // It pins, which draws it, or releases the pin, which puts it away unless a mouse is there.
      return set(over, focus, false);
    case "slide":
      return set(over, focus, true);
    case "enter":
      return set(true, focus, kept);
    case "focus":
      return set(over, true, kept);
    case "blur":
      return set(over, false, false);
    case "leave":
    case "outside":
      return set(false, focus, false);
    case "release":
      return set(over, focus, false);
    case "move":
    case "toggle":
      return overlay;
  }
}

/** The season chart's date (MEDI-476). It has no pin: once its marker goes, it reads the newest date. */
export interface ChosenDate {
  /** Days from October 1 where the marker stands, or null for the newest date. */
  day: number | null;
  overlay: Overlay;
}

/**
 * A hidden marker keeps its place, so it fades where it was. Shown again, it starts at the newest, or
 * under a mouse that came onto the chart.
 */
export function nextDate(date: ChosenDate, event: TimeEvent): ChosenDate {
  const overlay = nextOverlay(date.overlay, event);
  const back = overlayShown(overlay, false) && !overlayShown(date.overlay, false);
  // A mouse that comes onto the chart while the marker shows doesn't move it until it moves.
  const picked = "hour" in event && (event.kind !== "enter" || back) ? event.hour : undefined;
  const day = picked ?? (back ? null : date.day);
  return overlay === date.overlay && day === date.day ? date : { day, overlay };
}

/** How far from the marker's centre a press still counts as on it, in px: a finger is less exact. */
const MOUSE_REACH = 7;
const FINGER_REACH = 12;

/** Whether a press `x` px from the chart's left is on the marker at `hour`. */
export function onMarker(
  x: number,
  hour: number,
  width: number,
  hours: number,
  mouse: boolean,
): boolean {
  const reach = mouse ? MOUSE_REACH : FINGER_REACH;
  return hourAt(x, width, hours) === hour || Math.abs(x - xAt(hour, width, hours)) <= reach;
}
