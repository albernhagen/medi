import { describe, expect, it } from "vitest";
import {
  NO_OVERLAY,
  nextDate,
  nextOverlay,
  nextTime,
  onMarker,
  overlayShown,
  type ChosenDate,
  type ChosenTime,
  type TimeEvent,
} from "./pinned-time";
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

  it("GivenAMousePointer_WhenItLeavesOrClicksOutside_ThenTheTimeAndThePinStay", () => {
    for (const time of [free(hour), pinned(hour)]) {
      for (const event of [
        { kind: "leave" },
        { kind: "outside", mouse: true },
        { kind: "focus" },
        { kind: "blur" },
      ] as const) {
        expect(nextTime(time, event)).toBe(time);
      }
    }
  });

  it("GivenAFinger_WhenItTapsOutside_ThenThePinIsReleasedAndTheTimeStays", () => {
    expect(nextTime(pinned(hour), { kind: "outside", mouse: false })).toEqual(free(hour));
    const time = free(hour);
    expect(nextTime(time, { kind: "outside", mouse: false })).toBe(time);
  });

  it("GivenAPin_WhenAFingerDragsOrTheSliderOrADayCardMoves_ThenThePinMoves", () => {
    expect(nextTime(pinned(other), { kind: "slide", hour })).toEqual(pinned(hour));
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

describe("when the marker's overlay is drawn (MEDI-819)", () => {
  const mouse = { kind: "point", hour: 30, mouse: true } as const;
  const drag = { kind: "point", hour: 30, mouse: false } as const;
  const click = { kind: "click", hour: 30, onMarker: false } as const;
  const onIt = { kind: "click", hour: 30, onMarker: true } as const;
  const slide = { kind: "slide", hour: 30 } as const;
  const [leave, focus, blur, release] = (["leave", "focus", "blur", "release"] as const).map(
    (kind) => ({ kind }) as TimeEvent,
  ) as [TimeEvent, TimeEvent, TimeEvent, TimeEvent];
  const press = { kind: "outside", mouse: true } as const;
  const tap = { kind: "outside", mouse: false } as const;
  const toggle = { kind: "toggle", hour: 30 } as const;
  const enter = { kind: "enter" } as const;

  /** Whether it is drawn after the events, with the pin they leave. `kept`: a day is in the address. */
  const drawn = (events: TimeEvent[], kept = false) => {
    let time = free(20);
    let overlay = { ...NO_OVERLAY, kept };
    for (const event of events) {
      time = nextTime(time, event);
      overlay = nextOverlay(overlay, event);
    }
    return overlayShown(overlay, time.pinned);
  };

  it.each<[string, TimeEvent[], boolean]>([
    ["nothing has happened", [], false],
    ["a mouse is on a chart", [mouse], true],
    ["a mouse has left", [mouse, leave], false],
    ["a mouse came back", [mouse, leave, mouse], true],
    ["a page scrolled another chart under a still mouse", [mouse, leave, enter], true],
    ["a mouse came on and left again", [enter, leave], false],
    ["a mouse left a pinned time", [mouse, click, leave], true],
    ["a mouse clicked elsewhere with a pinned time", [mouse, click, leave, press], true],
    ["a pin was released away from the charts", [mouse, click, leave, release], false],
    ["Escape released the pin with the mouse on a chart", [mouse, click, release], true],
    ["a mouse clicked the pinned marker", [mouse, click, mouse, onIt], true],
    ["a finger dragged and lifted", [drag], true],
    ["a finger tapped", [click], true],
    ["a finger tapped outside after a drag", [drag, tap], false],
    ["a finger tapped outside after a tap", [click, tap], false],
    ["a finger released the pin after dragging it", [click, drag, release], false],
    ["a finger tapped the pinned marker", [click, drag, onIt], false],
    ["the keyboard is in the charts", [focus], true],
    ["the keyboard moved the time", [focus, slide], true],
    ["the keyboard has left", [focus, slide, blur], false],
    ["the keyboard has left a pinned time", [focus, toggle, blur], true],
    ["the keyboard is there and a mouse passed over", [focus, mouse, leave], true],
    ["the slider was dragged", [slide], true],
    ["the slider was dragged, then a click elsewhere", [slide, press], false],
    ["the slider was dragged, then a mouse passed over", [slide, mouse, leave], false],
    ["the page's data was loaded again", [{ kind: "move", hour: 6 }], false],
  ])("Given_%s_ThenItIsDrawnOrNot", (_, events, expected) => {
    expect(drawn(events)).toBe(expected);
  });

  it("GivenADayInTheAddress_ThenItIsDrawnUntilTheFirstMoveAway", () => {
    expect(drawn([], true)).toBe(true);
    expect(drawn([{ kind: "move", hour: 6 }], true)).toBe(true);
    for (const away of [[mouse, leave], [leave], [tap], [press], [focus, blur]]) {
      expect(drawn(away, true)).toBe(false);
    }
  });

  it("GivenNothingToChange_ThenItIsTheSameObjectSoNothingIsDrawnAgain", () => {
    const over = nextOverlay(NO_OVERLAY, mouse);
    expect(nextOverlay(over, { ...mouse, hour: 31 })).toBe(over);
    for (const event of [leave, blur, press, tap, release]) {
      expect(nextOverlay(NO_OVERLAY, event)).toBe(NO_OVERLAY);
    }
  });

  it("GivenAStillMouse_WhenAChartScrollsUnderIt_ThenTheHourStays", () => {
    for (const time of [free(20), pinned(20)]) {
      expect(nextTime(time, enter)).toBe(time);
    }
  });

  it("GivenTheSeasonChart_WhenItScrollsUnderAStillMouse_ThenTheMarkerShowsThereOnlyIfHidden", () => {
    const start: ChosenDate = { day: null, overlay: NO_OVERLAY };
    const under = { kind: "enter", hour: 40 } as const;
    const gone = [mouse, leave].reduce(nextDate, start);
    expect(nextDate(gone, under)).toEqual({ day: 40, overlay: { ...NO_OVERLAY, over: true } });
    // The keyboard's marker is showing: it stays on its date until the mouse moves.
    const shown = [focus, slide].reduce(nextDate, start);
    expect(nextDate(shown, under).day).toBe(30);
  });

  it("GivenTheSeasonChart_WhenItsMarkerGoes_ThenItFadesInPlaceAndTheNextOneStartsAtTheNewestDate", () => {
    const start: ChosenDate = { day: null, overlay: NO_OVERLAY };
    const after = (...events: TimeEvent[]) => events.reduce(nextDate, start);
    expect(after(mouse)).toEqual({ day: 30, overlay: { ...NO_OVERLAY, over: true } });
    expect(after(mouse, leave)).toEqual({ day: 30, overlay: NO_OVERLAY });
    expect(after(mouse, leave, focus).day).toBeNull();
    expect(after(focus, slide, mouse, leave).day).toBe(30);
    expect(after(drag, tap)).toEqual({ day: 30, overlay: NO_OVERLAY });
    expect(nextDate(start, press)).toBe(start);
  });
});
