// Overview's "Right now" readings (MEDI-299, MEDI-707, docs/features/right-now.md): temperature, wind,
// sky and the snow on the ground. The weather's render with the forecast; the snow streams in on its
// own after them, and is left out when there is no station or the lookup failed.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { snowReading, type Reading, type StationReadingResult } from "./right-now";
import type { SnowSeasonResult } from "./season-snowpack";

function ReadingView({ reading }: { reading: Reading }) {
  return (
    <div className="now-reading">
      <p className="note quiet">{reading.label}</p>
      <p className="large-reading">
        <Measure text={reading.value} />
      </p>
      {reading.note ? (
        <p className="note quiet">
          <Measure text={reading.note} />
        </p>
      ) : null}
    </div>
  );
}

interface SnowProps {
  station: Promise<StationReadingResult | null>;
  season: Promise<SnowSeasonResult | null> | null;
  /** The time the page was made and the point's time zone: an old reading is left out. */
  now: Date;
  zone: string;
}

/** The snow reading once the API has answered, or nothing. */
export async function SnowReading({ station, season, now, zone }: SnowProps) {
  // Both loaders reject only with the redirect to sign-in, which must reach Next.js.
  const [answer, normal] = await Promise.all([station, season]);
  if (!answer?.ok || answer.station === null) return null;
  const percent = normal?.ok ? normal.season.summary.percentOfNormal : null;
  const reading = snowReading(answer.station, percent, now, zone);
  return reading ? <ReadingView reading={reading} /> : null;
}

/** The snow reading, streamed in with nothing shown while it waits. */
export function SnowReadingSlot(props: SnowProps) {
  return (
    <Suspense fallback={null}>
      <SnowReading {...props} />
    </Suspense>
  );
}

/** The readings in a row, two by two on phones. CSS hides the row when it has none. */
export function RightNow({ readings, snow }: { readings: Reading[]; snow?: ReactNode }) {
  return (
    <div className="forecast-wrap">
      <div className="readings" role="group" aria-label="Right now">
        {readings.map((reading) => (
          <ReadingView key={reading.label} reading={reading} />
        ))}
        {snow}
      </div>
    </div>
  );
}
