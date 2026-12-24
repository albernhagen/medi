import { describe, expect, it } from "vitest";
import {
  bandPath,
  compassWord,
  linearScale,
  linePath,
  markStep,
  niceDomain,
  niceStep,
  spreadLabels,
} from "./chart-geometry";

describe("chart geometry", () => {
  it("GivenADomainAndRange_WhenScaling_ThenMapsLinearly", () => {
    const y = linearScale([0, 10], [100, 0]);
    expect(y(0)).toBe(100);
    expect(y(5)).toBe(50);
    expect(y.domain).toEqual([0, 10]);
    expect(linearScale([3, 3], [0, 10])(3)).toBe(0);
  });

  it("GivenARange_WhenPickingTicks_ThenUsesRoundSteps", () => {
    expect(niceStep(10, 3)).toBe(5);
    expect(niceStep(0.6, 3)).toBe(0.2);
    expect(niceStep(0, 3)).toBe(1);
    expect(niceStep(70, 3)).toBe(50);
    expect(niceDomain(12, 47, 3)).toEqual({ domain: [0, 60], ticks: [0, 20, 40, 60] });
    expect(niceDomain(0, 0.06, 2).ticks).toEqual([0, 0.05, 0.1]);
  });

  it("GivenMissingValues_WhenDrawingALine_ThenLeavesAGap", () => {
    expect(
      linePath([
        [0, 1],
        [1, 2],
        [2, null],
        [3, 4],
      ]),
    ).toBe("M0,1L1,2M3,4");
  });

  it("GivenMissingValues_WhenDrawingABand_ThenDrawsOneShapePerRun", () => {
    const path = bandPath([0, 1, 2, 3], [5, 5, null, 6], [1, 2, null, 3]);
    expect(path).toBe("M0,1L1,2L1,5L0,5ZM3,3L3,6Z");
    expect(bandPath([], [], [])).toBe("");
  });

  it("GivenOverlappingLabels_WhenSpread_ThenKeepsOrderAndTheGap", () => {
    const ys = spreadLabels([50, 52, 51], 16, 0, 200);
    expect(ys[0]).toBe(50);
    expect(ys[2]).toBe(66);
    expect(ys[1]).toBe(82);
  });

  it("GivenLabelsPushedPastTheBottom_WhenSpread_ThenSlidesThemBackUp", () => {
    const ys = spreadLabels([95, 96, 97], 16, 0, 100);
    expect(ys).toEqual([68, 84, 100]);
    expect(spreadLabels([], 16, 0, 100)).toEqual([]);
  });

  it("GivenANarrowChart_WhenPlacingArrows_ThenUsesFewerInStepsOfThreeHours", () => {
    expect(markStep(10, 16, 3)).toBe(3);
    expect(markStep(1.7, 16, 3)).toBe(12);
    expect(markStep(0, 16, 3)).toBe(3);
  });

  it("GivenDegrees_WhenNamed_ThenGivesTheCompassWord", () => {
    expect(compassWord(0)).toBe("north");
    expect(compassWord(225)).toBe("southwest");
    expect(compassWord(350)).toBe("north");
    expect(compassWord(-90)).toBe("west");
  });
});
