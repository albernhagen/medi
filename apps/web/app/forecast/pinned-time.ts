// The rule for the time the hourly charts show, and when it is pinned (MEDI-622). Until it is pinned
// the time follows the pointer; pinned, only a click, a finger's drag, the slider or a day card
// moves it. No React, so every case is unit tested here.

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
  /** The slider or a day card, which carry the pin with them. */
  | { kind: "move"; hour: number }
  /** Enter on the slider, at the hour shown. */
  | { kind: "toggle"; hour: number }
  /** Escape, the Release button, or a choice that clears the pin. */
  | { kind: "release" };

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
    case "move":
      return changed(time, event.hour, time.pinned);
    case "toggle":
      return changed(time, event.hour, !time.pinned);
    case "release":
      return changed(time, time.hour, false);
  }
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
