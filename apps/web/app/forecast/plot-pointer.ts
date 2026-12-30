"use client";

import { useRef, type PointerEvent } from "react";
import { isSideways } from "./stake";

type Move = (e: PointerEvent<HTMLDivElement>) => void;

/**
 * The pointer handlers that move a chart's marker: the snow stake (charts.tsx) and the season
 * chart's date. A mouse moves it by hovering or dragging. A finger that lands on a chart may only
 * want to scroll the page, so touch moves it once it goes sideways, or on a tap. The browser
 * cancels the pointer when it takes over a scroll.
 */
export function usePlotPointer(moveTo: Move) {
  const press = useRef<{ x: number; y: number; dragging: boolean } | null>(null);
  return {
    onPointerDown: (e: PointerEvent<HTMLDivElement>) => {
      const mouse = e.pointerType === "mouse";
      press.current = { x: e.clientX, y: e.clientY, dragging: mouse };
      if (!mouse) return;
      e.currentTarget.setPointerCapture?.(e.pointerId);
      moveTo(e);
    },
    onPointerMove: (e: PointerEvent<HTMLDivElement>) => {
      const start = press.current;
      if (start && !start.dragging && isSideways(e.clientX - start.x, e.clientY - start.y)) {
        start.dragging = true;
        e.currentTarget.setPointerCapture?.(e.pointerId);
      }
      if (e.pointerType === "mouse" || start?.dragging) moveTo(e);
    },
    onPointerUp: (e: PointerEvent<HTMLDivElement>) => {
      const start = press.current;
      press.current = null;
      const tap = start && Math.hypot(e.clientX - start.x, e.clientY - start.y) < 6;
      if (tap && !start.dragging) moveTo(e);
    },
    onPointerCancel: () => {
      press.current = null;
    },
  };
}
