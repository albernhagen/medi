import { describe, expect, it } from "vitest";
import { nextTime, onMarker, type ChosenTime } from "./pinned-time";
import { hourAt, xAt } from "./stake";

const HOURS = 72;
const LAST = HOURS - 1;
const free = (hour: number): ChosenTime => ({ hour, pinned: false });
const pinned = (hour: number): ChosenTime => ({ hour, pinned: true });

// The first, a middle and the last hour.
describe.each([0, 36, LAST])("the chosen time at hour %i", (hour) => {
  const other = hour === 36 ? 40 : 36;

  it("GivenNoPin_WhenThePointerMoves_ThenTheTimeFollowsIt", () => {
    for (const mouse of [true, false]) {
      expect(nextTime(free(other), { kind: "point", hour, mouse })).toEqual(free(hour));
    }
  });

  it("GivenNoPin_WhenTheChartIsClicked_ThenThatTimeIsPinned", () => {
    // A mouse is always on the marker, which follows it: that must pin, not release.
    for (const on of [true, false]) {
      expect(nextTime(free(hour), { kind: "click", hour, onMarker: on })).toEqual(pinned(hour));
    }
  });

  it("GivenAPin_WhenAMouseMoves_ThenNothingChanges", () => {
    const time = pinned(hour);
    expect(nextTime(time, { kind: "point", hour: other, mouse: true })).toBe(time);
  });

  it("GivenAPin_WhenAFingerDragsOrTheSliderOrADayCardMoves_ThenThePinMoves", () => {
    expect(nextTime(pinned(other), { kind: "point", hour, mouse: false })).toEqual(pinned(hour));
    expect(nextTime(pinned(other), { kind: "move", hour })).toEqual(pinned(hour));
    expect(nextTime(free(other), { kind: "move", hour })).toEqual(free(hour));
  });

  it("GivenAPin_WhenClicked_ThenItMovesToAnotherTimeAndIsReleasedOnItsMarker", () => {
    const elsewhere = { kind: "click", hour: other, onMarker: false } as const;
    expect(nextTime(pinned(hour), elsewhere)).toEqual(pinned(other));
    const marker = { kind: "click", hour: other, onMarker: true } as const;
    expect(nextTime(pinned(hour), marker)).toEqual(free(hour));
  });

  it("GivenEnterOrARelease_WhenPressed_ThenTheTimeStaysAndOnlyThePinChanges", () => {
    expect(nextTime(free(hour), { kind: "toggle", hour })).toEqual(pinned(hour));
    expect(nextTime(pinned(hour), { kind: "toggle", hour })).toEqual(free(hour));
    expect(nextTime(pinned(hour), { kind: "release" })).toEqual(free(hour));
    // Nothing to release: the same object, so nothing is drawn again.
    const time = free(hour);
    expect(nextTime(time, { kind: "release" })).toBe(time);
  });
});

describe("a press on the marker", () => {
  it("GivenAMouse_WhenItIsOverTheDrawnMarker_ThenItIsOnItAndPastItIsNot", () => {
    for (const hour of [0, 36, LAST]) {
      const x = xAt(hour, 936, HOURS);
      expect(onMarker(x + 6, hour, 936, HOURS, true)).toBe(true);
      expect(onMarker(x - 8, hour, 936, HOURS, true)).toBe(hour === 0);
      expect(onMarker(x + 14, hour, 936, HOURS, true)).toBe(hour === LAST);
    }
  });

  it("GivenAFinger_WhenItIsNearTheMarker_ThenItHasMoreRoomThanAMouse", () => {
    const x = xAt(100, 328, 336);
    expect(onMarker(x + 11, 100, 328, 336, false)).toBe(true);
    expect(onMarker(x + 11, 100, 328, 336, true)).toBe(false);
    expect(onMarker(x + 13, 100, 328, 336, false)).toBe(false);
  });

  it("GivenFewHours_WhenAPressFarFromTheMarkerIsStillItsHour_ThenItIsOnIt", () => {
    // 24 hours over 936 px: 39 px an hour, so 15 px away is the same time.
    expect(hourAt(xAt(10, 936, 24) + 15, 936, 24)).toBe(10);
    expect(onMarker(xAt(10, 936, 24) + 15, 10, 936, 24, true)).toBe(true);
  });
});
