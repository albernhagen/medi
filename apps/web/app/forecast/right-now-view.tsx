// The "Right now" line under the forecast heading (MEDI-299, docs/features/right-now.md). The
// weather part renders with the forecast; the station sentence streams in on its own after it, and
// is left out when there is no station or the lookup failed, so it never delays the line.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { stationSentence, type StationReadingResult } from "./right-now";

/** The station sentence once the API has answered, or nothing. */
export async function StationSentence({
  result,
  now,
  zone,
}: {
  result: Promise<StationReadingResult | null>;
  /** The time the page was made and the point's time zone: an old reading is left out. */
  now: Date;
  zone: string;
}) {
  // loadNearbyStations rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (answer === null || !answer.ok || answer.station === null) return null;
  const text = stationSentence(answer.station, now, zone);
  return text ? (
    <>
      {" "}
      <Measure text={text} />
    </>
  ) : null;
}

/** The station sentence, streamed in with nothing shown while it waits. */
export function StationSentenceSlot({
  result,
  now,
  zone,
}: {
  result: Promise<StationReadingResult | null>;
  now: Date;
  zone: string;
}) {
  return (
    <Suspense fallback={null}>
      <StationSentence result={result} now={now} zone={zone} />
    </Suspense>
  );
}

/** The line, or nothing when no value is known for the current hour. */
export function RightNow({ text, station }: { text: string | null; station?: ReactNode }) {
  if (text === null) return null;
  return (
    <div className="forecast-wrap forecast-now">
      <p className="right-now">
        {text}
        {station}
      </p>
    </div>
  );
}
