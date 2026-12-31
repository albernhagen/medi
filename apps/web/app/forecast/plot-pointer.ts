"use client";

import { useRef, type PointerEvent } from "react";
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
 * instead: a press that ends where it began and never left that spot.
 */
export function usePlotPointer(moveTo: Move, onClick?: Move) {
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
      if (start && !start.dragging && isSideways(e.clientX - start.x, e.clientY - start.y)) {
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
  };
}
