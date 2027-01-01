# Pin a time on the hourly charts

On the forecast page, a click or a tap on an hourly chart keeps the charts at that time, so the reader can look at the values beside them without changing them (MEDI-622). Before, the marker (the snow stake) followed the mouse, and the values changed as soon as the reader moved to read them.

## Product

- **With a mouse:** moving over a chart previews a time. A click pins it: the marker and every reading stay, on every chart, whatever the mouse does next. A click on another time moves the pin. Only the main button counts, and a press that turns into a drag doesn't pin.
- **With a finger:** a tap pins the time at that point. On a phone with days off screen, a sideways drag [scrolls the charts](hourly-time-axis.md) and changes neither the time nor the pin (MEDI-916). With every day on screen, as at 14 days or above 700 px, it moves the pin, or the marker when there is no pin, and never pins by itself. Scrolling the page up or down moves nothing. A tap that stops a gliding chart pins nothing.
- **With the keyboard:** the "Snow stake hour" slider. The arrow keys move the time by an hour, pinned or not. Enter pins it or releases it.
- **To release:** Escape, a click or tap on the pinned marker, or the Release button. The time stays where it was until the pointer next moves over a chart. A click counts as on the marker up to 7 px from its middle, a tap up to 12 px.
- **While pinned:** "Pinned" and Release show by the date and time, and the marker's line is solid. It is dashed while it follows the pointer. The black and white pole on the snow total looks the same either way.
- **The page holds still.** The room for "Pinned" and Release is always there. On a phone that makes the date's line 44 px tall; on a wider screen it is a 44 px line under the date.
- **The slider** moves the pin with it. A pin scrolled off the screen stays, and the slider goes on from the nearest hour shown.
- **When the marker is drawn (MEDI-819).** Its line, the pole, the dots and the value card are drawn only while the reader is on a time; otherwise every chart is clean. They fade in and out over 150 ms, or at once with reduced motion. The time itself stays: the slider, the date and time, the readings and the marked day on Overview always show it.
  - With a mouse: while it is over a chart or dragging from one. Pinned, they stay wherever the mouse goes.
  - With a finger: after a tap, or a sideways drag that moves the marker, until Release, a tap on the pinned marker or a tap outside the charts, which also releases the pin. The readings beside a chart count as outside; a chart's header, the row with the slider, and the chance cells while a swipe can move them don't. Scrolling the page changes nothing.
  - With the keyboard: while its focus is anywhere from the slider to the last chart.
  - Dragging the slider shows them until a press elsewhere, or until a mouse has passed over a chart.
  - On load they are hidden. With a `day` in the address that the forecast has, they show on that day until the first move away.
- **What clears a pin:** a finger's tap outside the charts, another range of days, another elevation, or a reload after which the hour is no longer in the forecast. A reload that still has the hour keeps the pin. It isn't saved: a new visit starts with none.
- **Escape closes what is open first:** a model's About card, a snow type's line, a place's card on the map (while the focus is on the map or in the card), the sheet that Save opens, or any other control that closes with it. The pin stays until Escape is pressed again.
- **Screen readers** hear "Time pinned" when it is, and the slider's description says what Enter does. When Release goes away with the keyboard on it, the focus moves to the slider.

The season snowpack chart and the welcome page's sample chart have no pin. They move by hover, drag and tap. The season chart's marker is drawn by the same rule, and once it goes the readings are the newest date's ([season chart](season-snowpack-chart.md)). The sample's marker always shows.

## Architecture

- `apps/web/app/forecast/pinned-time.ts` (no React) holds the rule: `nextTime` takes the time, pinned or not, and what happened (the pointer moved, a click, the slider, Enter, a release) and answers the next one. `onMarker` says whether a press is on the marker. `nextOverlay` takes the same events and keeps the three things that have the marker drawn without a pin: a mouse on a chart, the keyboard's focus, or a time left there by a finger, the slider or the address. `overlayShown` adds the pin. `nextDate` is the season chart's version.
- `apps/web/app/forecast/plot-pointer.ts`: `usePlotPointer` takes an optional second handler for clicks and taps. Only the hourly charts pass it; without it a tap moves the marker, as the other two charts need. A third handler hears a mouse leave, and a fourth hears it come onto a chart, so a chart scrolled under a still mouse draws the marker. With `fingerDrags` off, a finger's drag moves nothing here, because it scrolls the charts (`chart-scroller.tsx`). `useOutsidePress` hears a click or a tap outside the charts.
- `apps/web/app/forecast/charts.tsx`: `SnowField` keeps the time and its pin in one state. It listens for Escape on the window, so a control that closes with the key must call `preventDefault` on it, as the About card does. An open `<dialog>` needs nothing: the charts leave the key alone while there is one. The marker is always in the page; `data-stake` on `.field-hours` says "shown" or "hidden", and the styles fade it.
- `apps/web/app/globals.css`: `.stake-when`, `.stake-pin` and `.plot .stake-line.pinned`.
- Tests: `pinned-time.test.ts` (the rule, at the first, a middle and the last hour), `plot-pointer.test.tsx` (what counts as a click, and the charts with no pin) and `pinned-chart-time.test.tsx` (the charts with a mouse, a finger and the keyboard, on a stand-in for the browser). In the [browser tests](browser-tests.md), `stake-overlay.spec.ts` checks when the marker is drawn, with a mouse at 1280 px and a finger at 390 px. Nothing checks that pinning leaves the page's height alone, so check that by hand.
