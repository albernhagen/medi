import { describe, expect, it } from "vitest";
import {
  bringIntoView,
  clampFirst,
  cutWords,
  firstShowing,
  glideLeft,
  keyedHour,
  nearestShown,
  restAfter,
  trackShift,
} from "./chart-scroll";

/** Three days on screen out of fourteen. */
const at = (first: number) => ({ first, hours: 72, total: 336 });

describe("the hours on screen", () => {
  it("GivenAPlacePastEitherEnd_WhenClamped_ThenTheScreenStaysFull", () => {
    expect(clampFirst(-5, at(0))).toBe(0);
    expect(clampFirst(100, at(0))).toBe(100);
    expect(clampFirst(300, at(0))).toBe(264);
    expect(clampFirst(10, { hours: 336, total: 336 })).toBe(0);
  });

  it("GivenDaysBeyondAnEdge_WhenCut_ThenOnlyThatEdgeIsNamed", () => {
    expect(cutWords(at(0))).toBe("end");
    expect(cutWords(at(100))).toBe("start end");
    expect(cutWords(at(264))).toBe("start");
    expect(cutWords({ first: 0, hours: 336, total: 336 })).toBe("");
    // A glide's last pixels.
    expect(cutWords(at(0.3))).toBe("end");
  });

  it("GivenAChosenHour_WhenBroughtIn_ThenOnlyOneAtAnEdgeOrPastItMovesTheCharts", () => {
    expect(bringIntoView(30, at(0))).toBe(0);
    expect(bringIntoView(0, at(0))).toBe(0);
    expect(bringIntoView(71, at(0))).toBe(24);
    expect(bringIntoView(200, at(0))).toBe(153);
    expect(bringIntoView(335, at(264))).toBe(264);
    expect(bringIntoView(100, at(100))).toBe(76);
    expect(bringIntoView(10, at(100))).toBe(0);
  });

  it("GivenADay_WhenShown_ThenItIsInTheMiddleOrAsNearAsTheEndsAllow", () => {
    const times = Array.from({ length: 14 }, (_, d) =>
      Array.from(
        { length: 24 },
        (_, h) => `2026-12-${String(d + 10)}T${String(h).padStart(2, "0")}:00`,
      ),
    ).flat();
    expect(firstShowing(times, "2026-12-16", at(0))).toBe(5 * 24);
    expect(firstShowing(times, "2026-12-10", at(0))).toBe(0);
    expect(firstShowing(times, "2026-12-23", at(0))).toBe(264);
    expect(firstShowing(times, "2027-01-30", at(0))).toBe(0);
    expect(firstShowing(times, null, at(0))).toBe(0);
  });
});

describe("the slider's keys", () => {
  it("GivenTheThumb_WhenAKeyIsPressed_ThenItGoesPastTheHoursOnScreenButNotPastTheForecast", () => {
    expect(keyedHour("ArrowRight", 71, at(0))).toBe(72);
    expect(keyedHour("ArrowUp", 10, at(0))).toBe(11);
    expect(keyedHour("ArrowLeft", 100, at(100))).toBe(99);
    expect(keyedHour("ArrowDown", 0, at(0))).toBe(0);
    expect(keyedHour("ArrowRight", 335, at(264))).toBe(335);
    expect(keyedHour("PageUp", 70, at(0))).toBe(77);
    expect(keyedHour("PageDown", 110, at(100))).toBe(103);
    expect(keyedHour("Home", 110, at(100))).toBe(0);
    expect(keyedHour("End", 110, at(100))).toBe(335);
    expect(keyedHour("Enter", 110, at(100))).toBeNull();
  });

  it("GivenATimeOffTheScreen_WhenAKeyIsPressed_ThenItStartsFromTheNearestHourShown", () => {
    expect(nearestShown(20, at(100))).toBe(100);
    expect(nearestShown(300, at(100))).toBe(171);
    expect(keyedHour("ArrowRight", 20, at(100))).toBe(101);
    expect(keyedHour("ArrowLeft", 300, at(100))).toBe(170);
  });
});

describe("the glide after a swipe", () => {
  it("GivenAFingersSpeed_WhenItLifts_ThenTheChartsRestOnAWholeHourFurtherThatWay", () => {
    expect(restAfter(0, 5, at(100.4))).toBe(100);
    expect(restAfter(-1, 5, at(100))).toBe(165);
    expect(restAfter(1, 5, at(100))).toBe(35);
    expect(restAfter(1, 5, at(10))).toBe(0);
    // However hard the throw, about three screens.
    expect(restAfter(-50, 5, at(0))).toBe(195);
  });

  it("GivenTimePasses_WhenGliding_ThenLessAndLessOfTheWayIsLeft", () => {
    expect(glideLeft(-5)).toBe(1);
    expect(glideLeft(325)).toBeCloseTo(0.37, 2);
    expect(glideLeft(5000)).toBeLessThan(0.001);
  });

  it("GivenHoursOffScreen_WhenDrawn_ThenTheTrackShiftsByThatShareOfItself", () => {
    expect(trackShift(0, 336)).toBe("translateX(0%)");
    expect(trackShift(84, 336)).toBe("translateX(-25%)");
  });
});
