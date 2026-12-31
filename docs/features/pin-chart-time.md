# Pin a time on the hourly charts

On the forecast page, a click or a tap on an hourly chart keeps the charts at that time, so the reader can look at the values beside them without changing them (MEDI-622). Before, the marker (the snow stake) followed the mouse, and the values changed as soon as the reader moved to read them.

## Product

- **With a mouse:** moving over a chart previews a time. A click pins it: the marker and every reading stay, on every chart, whatever the mouse does next. A click on another time moves the pin. Only the main button counts, and a press that turns into a drag doesn't pin.
- **With a finger:** a tap pins the time at that point. A sideways drag moves the pin, or the marker when there is no pin, and never pins by itself. Scrolling the page up or down moves nothing.
- **With the keyboard:** the "Snow stake hour" slider. The arrow keys move the time by an hour, pinned or not. Enter pins it or releases it.
- **To release:** Escape, a click or tap on the pinned marker, or the Release button. The time stays where it was until the pointer next moves over a chart. A click counts as on the marker up to 7 px from its middle, a tap up to 12 px.
- **While pinned:** "Pinned" and Release show by the date and time, and the marker's line is solid. It is dashed while it follows the pointer. The black and white pole on the snow total looks the same either way.
- **The page holds still.** The room for "Pinned" and Release is always there. On a phone that makes the date's line 44 px tall; on a wider screen it is a 44 px line under the date.
- **The slider and the day cards** move the pin with them. So does a day card for a day past the range shown, which also shows more days.
- **What clears a pin:** another range of days, another elevation, or a reload after which the hour is no longer in the forecast. A reload that still has the hour keeps the pin. It isn't saved: a new visit starts with none.
- **Escape closes what is open first:** a model's About card, a snow type's line, a place's card on the map (while the focus is on the map or in the card), the sheet that Save opens, or any other control that closes with it. The pin stays until Escape is pressed again.
- **Screen readers** hear "Time pinned" when it is, and the slider's description says what Enter does. When Release goes away with the keyboard on it, the focus moves to the slider.

The season snowpack chart and the welcome page's sample chart have no pin. They move by hover, drag and tap as before.

## Architecture

- `apps/web/app/forecast/pinned-time.ts` (no React) holds the rule: `nextTime` takes the time, pinned or not, and what happened (the pointer moved, a click, the slider, Enter, a release) and answers the next one. `onMarker` says whether a press is on the marker.
- `apps/web/app/forecast/plot-pointer.ts`: `usePlotPointer` takes an optional second handler for clicks and taps. Only the hourly charts pass it; without it a tap moves the marker, as the other two charts need.
- `apps/web/app/forecast/charts.tsx`: `SnowField` keeps the time and its pin in one state. It listens for Escape on the window, so a control that closes with the key must call `preventDefault` on it, as the About card does. An open `<dialog>` needs nothing: the charts leave the key alone while there is one.
- `apps/web/app/globals.css`: `.stake-when`, `.stake-pin` and `.plot .stake-line.pinned`.
- Tests: `pinned-time.test.ts` (the rule, at the first, a middle and the last hour), `plot-pointer.test.tsx` (what counts as a click, and the charts with no pin) and `pinned-chart-time.test.tsx` (the charts with a mouse, a finger and the keyboard, on a stand-in for the browser). The [browser tests](browser-tests.md) open the forecast page at 360 and 1280 px and save a screenshot, but none pins a time, so check the pinned look and the page's height by hand at both sizes.
