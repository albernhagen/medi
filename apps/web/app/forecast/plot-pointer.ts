"use client";

import { useEffect, useRef, type PointerEvent } from "react";
import { isSideways } from "./stake";

type Move = (e: PointerEvent<HTMLDivElement>) => void;

/** How far a press may move and still be a click or a tap, in px. */
const STILL = 6;

/**
 * The pointer handlers that move a chart's marker: the snow stake (charts.tsx), the season chart's
 * date and the welcome page's sample. A mouse moves it by hovering or dragging. A finger that lands
 * on a chart may only want to scroll the page, so touch moves it once it goes sideways, or on a tap.
 * The browser cancels the pointer when it takes over a scroll.
 *
 * With `onClick` (the hourly charts, MEDI-622) a click with the main button or a tap goes there
 * instead: a press that ends where it began and never left that spot. `onLeave` is called when a mouse
 * leaves the chart, which a browser says only once a drag that left it ends. A lifted finger leaves
 * too, but nothing moved on, so that doesn't count. `onEnter` is called when a mouse comes onto the
 * chart. A page scrolled under a still mouse says only that and the leave, with no move.
 *
 * Without `fingerDrags` a finger's sideways drag moves nothing here: it scrolls the charts
 * (chart-scroller.tsx, MEDI-916), and the time is picked by a tap.
 */
export function usePlotPointer(
  moveTo: Move,
  onClick?: Move,
  onLeave?: () => void,
  onEnter?: Move,
  fingerDrags = true,
) {
  const press = useRef<{ x: number; y: number; dragging: boolean; moved: boolean } | null>(null);
  return {
    onPointerDown: (e: PointerEvent<HTMLDivElement>) => {
      const mouse = e.pointerType === "mouse";
      press.current = { x: e.clientX, y: e.clientY, dragging: mouse, moved: false };
      if (!mouse) return;
      e.currentTarget.setPointerCapture?.(e.pointerId);
      moveTo(e);
    },
    onPointerMove: (e: PointerEvent<HTMLDivElement>) => {
      const start = press.current;
      if (start && Math.hypot(e.clientX - start.x, e.clientY - start.y) >= STILL) {
        start.moved = true;
      }
      const sideways = start && isSideways(e.clientX - start.x, e.clientY - start.y);
      if (fingerDrags && sideways && !start.dragging) {
        start.dragging = true;
        e.currentTarget.setPointerCapture?.(e.pointerId);
      }
      if (e.pointerType === "mouse" || start?.dragging) moveTo(e);
    },
    onPointerUp: (e: PointerEvent<HTMLDivElement>) => {
      const start = press.current;
      press.current = null;
      if (!start || Math.hypot(e.clientX - start.x, e.clientY - start.y) >= STILL) return;
      if (onClick) {
        if (!start.moved && e.button === 0) onClick(e);
      } else if (!start.dragging) moveTo(e);
    },
    onPointerCancel: () => {
      press.current = null;
    },
    onPointerEnter: (e: PointerEvent<HTMLDivElement>) => {
      if (e.pointerType === "mouse") onEnter?.(e);
    },
    onPointerLeave: (e: PointerEvent<HTMLDivElement>) => {
      if (e.pointerType === "mouse") onLeave?.();
    },
  };
}

/**
 * Calls `onOutside` when a click or a tap that began outside every element matching `inside` ends. A
 * finger that scrolls the page is no tap: the browser cancels its pointer, so it never ends.
 */
export function useOutsidePress(inside: string, onOutside: (mouse: boolean) => void) {
  const latest = useRef(onOutside);
  useEffect(() => {
    latest.current = onOutside;
  });
  useEffect(() => {
    let outside = false;
    const onDown = (e: globalThis.PointerEvent) => {
      outside = (e.target as Element).closest(inside) === null;
    };
    const onUp = (e: globalThis.PointerEvent) => {
      if (outside) latest.current(e.pointerType === "mouse");
      outside = false;
    };
    window.addEventListener("pointerdown", onDown);
    window.addEventListener("pointerup", onUp);
    return () => {
      window.removeEventListener("pointerdown", onDown);
      window.removeEventListener("pointerup", onUp);
    };
  }, [inside]);
}
