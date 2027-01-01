// The words beside today's avalanche danger once the center has published a forecast that starts tomorrow
// (MEDI-885): the rating stays until midnight, and the reader is told the forecast it is from has ended.

/** "From the forecast that ended at 4:30 PM". `time` is on the area's own clock. */
export const endedForecastNote = (time: string): string =>
  `From the forecast that ended at ${time}`;

/** What a kept page shows in the rating's place after midnight. */
export const ENDED_RATING_OVER = "Today's rating ended at midnight.";
