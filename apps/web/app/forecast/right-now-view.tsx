// The "Right now" line under the forecast heading (MEDI-299, docs/features/right-now.md). The
// weather part renders with the forecast; the station sentence streams in on its own after it, and
// is left out when there is no station or the lookup failed, so it never delays the line.
import { Suspense, type ReactNode } from "react";
import { stationSentence, type StationReadingResult } from "./right-now";

/** The station sentence once the API has answered, or nothing. */
export async function StationSentence({
  result,
}: {
  result: Promise<StationReadingResult | null>;
}) {
  // loadStationReading rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (answer === null || !answer.ok || answer.station === null) return null;
  const text = stationSentence(answer.station);
  return text ? <> {text}</> : null;
}

/** The station sentence, streamed in with nothing shown while it waits. */
export function StationSentenceSlot({ result }: { result: Promise<StationReadingResult | null> }) {
  return (
    <Suspense fallback={null}>
      <StationSentence result={result} />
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
