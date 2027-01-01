import type { PointerEvent } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { usePlotPointer } from "./plot-pointer";

/**
 * The hook's handlers, every x they moved the marker to, and with `clicks` every x they sent on as
 * a click.
 */
function handlers(clicks = false, fingerDrags = true) {
  const moved: number[] = [];
  const clicked: number[] = [];
  const left: string[] = [];
  const entered: number[] = [];
  let found: ReturnType<typeof usePlotPointer> | undefined;
  function Probe() {
    found = usePlotPointer(
      (e) => moved.push(e.clientX),
      clicks ? (e) => clicked.push(e.clientX) : undefined,
      () => left.push("left"),
      (e) => entered.push(e.clientX),
      fingerDrags,
    );
    return null;
  }
  renderToStaticMarkup(<Probe />);
  return { on: found!, moved, clicked, left, entered };
}
const at = (clientX: number, clientY = 0, pointerType = "touch", button = 0) =>
  ({
    clientX,
    clientY,
    pointerType,
    button,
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

  it("GivenChartsThatScroll_WhenAFingerDragsSideways_ThenNothingMovesAndATapStillCounts", () => {
    const { on, moved, clicked } = handlers(true, false);
    on.onPointerDown(at(40));
    on.onPointerMove(at(60));
    on.onPointerUp(at(60));
    expect([moved, clicked]).toEqual([[], []]);
    on.onPointerDown(at(40));
    on.onPointerUp(at(41));
    expect([moved, clicked]).toEqual([[], [41]]);
    on.onPointerDown(at(40, 0, "mouse"));
    on.onPointerMove(at(60, 0, "mouse"));
    expect(moved).toEqual([40, 60]);
  });

  it("GivenAPointer_WhenItLeavesTheChart_ThenOnlyAMouseCounts", () => {
    const { on, left } = handlers();
    on.onPointerLeave(at(40));
    expect(left).toEqual([]);
    on.onPointerLeave(at(40, 0, "mouse"));
    expect(left).toEqual(["left"]);
  });

  it("GivenAPointer_WhenItComesOntoTheChartWithoutMoving_ThenOnlyAMouseCounts", () => {
    const { on, moved, entered } = handlers();
    on.onPointerEnter(at(40));
    expect(entered).toEqual([]);
    on.onPointerEnter(at(40, 0, "mouse"));
    expect(entered).toEqual([40]);
    expect(moved).toEqual([]);
  });

  it("GivenAMouse_WhenItPressesAndDrags_ThenTheMarkerFollowsFromThePress", () => {
    const { on, moved } = handlers();
    on.onPointerDown(at(30, 0, "mouse"));
    on.onPointerMove(at(50, 0, "mouse"));
    on.onPointerUp(at(50, 0, "mouse"));
    expect(moved).toEqual([30, 50]);
  });
});

describe("usePlotPointer with a click handler (MEDI-622)", () => {
  it("GivenAMouse_WhenItClicks_ThenThePressMovesAndTheEndClicks", () => {
    const { on, moved, clicked } = handlers(true);
    on.onPointerDown(at(30, 0, "mouse"));
    on.onPointerMove(at(32, 1, "mouse"));
    expect(clicked).toEqual([]);
    on.onPointerUp(at(32, 1, "mouse"));
    expect(moved).toEqual([30, 32]);
    expect(clicked).toEqual([32]);
  });

  it("GivenAnotherButton_WhenItClicks_ThenThereIsNoClick", () => {
    for (const button of [1, 2]) {
      const { on, clicked } = handlers(true);
      on.onPointerDown(at(30, 0, "mouse", button));
      on.onPointerUp(at(30, 0, "mouse", button));
      expect(clicked).toEqual([]);
    }
  });

  it("GivenADrag_WhenItEndsAwayOrBackWhereItBegan_ThenThereIsNoClick", () => {
    for (const type of ["mouse", "touch"]) {
      for (const end of [80, 30]) {
        const { on, moved, clicked } = handlers(true);
        on.onPointerDown(at(30, 0, type));
        on.onPointerMove(at(80, 0, type));
        on.onPointerMove(at(end, 0, type));
        on.onPointerUp(at(end, 0, type));
        expect(clicked).toEqual([]);
        expect(moved.at(-1)).toBe(end);
      }
    }
  });

  it("GivenAFinger_WhenItTaps_ThenItOnlyClicks", () => {
    const { on, moved, clicked } = handlers(true);
    on.onPointerDown(at(40));
    on.onPointerUp(at(42));
    expect(moved).toEqual([]);
    expect(clicked).toEqual([42]);
  });

  it("GivenAFinger_WhenItScrollsThePage_ThenNothingMovesOrClicks", () => {
    const { on, moved, clicked } = handlers(true);
    on.onPointerDown(at(40));
    on.onPointerMove(at(42, 30));
    on.onPointerCancel();
    on.onPointerDown(at(40));
    on.onPointerMove(at(42, 30));
    on.onPointerMove(at(41, 2));
    on.onPointerUp(at(41, 2));
    expect(moved).toEqual([]);
    expect(clicked).toEqual([]);
  });
});
