import type { PointerEvent } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { usePlotPointer } from "./plot-pointer";

/** The hook's handlers, and every x they moved the marker to. */
function handlers() {
  const moved: number[] = [];
  let found: ReturnType<typeof usePlotPointer> | undefined;
  function Probe() {
    found = usePlotPointer((e) => moved.push(e.clientX));
    return null;
  }
  renderToStaticMarkup(<Probe />);
  return { on: found!, moved };
}
const at = (clientX: number, clientY = 0, pointerType = "touch") =>
  ({
    clientX,
    clientY,
    pointerType,
    pointerId: 1,
    currentTarget: {},
  }) as PointerEvent<HTMLDivElement>;

describe("usePlotPointer", () => {
  it("GivenAMouse_WhenItHovers_ThenTheMarkerFollows", () => {
    const { on, moved } = handlers();
    on.onPointerMove(at(10, 0, "mouse"));
    on.onPointerMove(at(20, 50, "mouse"));
    expect(moved).toEqual([10, 20]);
  });

  it("GivenAFinger_WhenItTaps_ThenTheMarkerMovesOnce", () => {
    const { on, moved } = handlers();
    on.onPointerDown(at(40));
    on.onPointerUp(at(42));
    expect(moved).toEqual([42]);
  });

  it("GivenAFinger_WhenItDragsSideways_ThenTheMarkerFollows", () => {
    const { on, moved } = handlers();
    on.onPointerDown(at(40));
    on.onPointerMove(at(43));
    on.onPointerMove(at(60));
    on.onPointerUp(at(60));
    expect(moved).toEqual([60]);
  });

  it("GivenAFinger_WhenItScrollsThePage_ThenTheMarkerStays", () => {
    const { on, moved } = handlers();
    on.onPointerDown(at(40));
    on.onPointerMove(at(42, 30));
    on.onPointerCancel();
    expect(moved).toEqual([]);
  });
});
