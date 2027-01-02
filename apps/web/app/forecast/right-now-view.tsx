// Overview's "Right now" readings (MEDI-299, MEDI-707, docs/features/right-now.md): temperature, wind,
// sky and the snow on the ground. The weather's render with the forecast; the snow streams in on its
// own after them, and is left out when there is no station or the lookup failed.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import type { UnitSystem } from "../../lib/units";
import { dated, type Dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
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
  /** What the account reads Medi in. */
  units?: UnitSystem;
}

/** The snow reading once the API has answered, or nothing. */
export async function SnowReading({ station, season, now, zone, units }: SnowProps) {
  // Both loaders reject only with the redirect to sign-in, which must reach Next.js.
  const [answer, normal] = await Promise.all([station, season]);
  if (!answer?.ok || answer.station === null) return null;
  const percent = normal?.ok ? normal.season.summary.percentOfNormal : null;
  const reading = snowReading(answer.station, percent, now, zone, units);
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

interface TimeProps {
  /** Null when the page doesn't ask for a station. */
  station: Promise<StationReadingResult | null> | null;
  /** The weather forecast's time; null when it is unknown or no weather reading shows. */
  forecastAt: Dated | null;
  now: Date;
  zone: string;
}

function ForecastTime({ at }: { at: Dated | null }) {
  return at ? (
    <p className="note quiet readings-time">
      <FreshnessLine what="Weather forecast from" at={at} />
    </p>
  ) : null;
}

/** The time once the station has answered: its reading's when the row shows one, else the forecast's. */
export async function LiveReadingsTime({ station, forecastAt, now, zone }: TimeProps) {
  const answer = await station;
  const read = answer?.ok ? answer.station : null;
  const reading = read && snowReading(read, null, now, zone);
  if (!reading || !read.readingAt) return <ForecastTime at={forecastAt} />;
  return (
    <p className="note quiet readings-time">
      {/* The station is always a SNOTEL one: nearestReading passes over British Columbia's. */}
      <FreshnessLine
        what={`${reading.label} from`}
        at={dated("snotelStation", read.readingAt, zone)}
      />
    </p>
  );
}

/**
 * When the "Right now" readings are from (MEDI-756). The station's reading is the only one measured, and
 * the header already has the forecast's time, so with a station the line is about that reading, by name.
 */
export function ReadingsTime(props: TimeProps) {
  return (
    <Suspense fallback={<ForecastTime at={props.forecastAt} />}>
      <LiveReadingsTime {...props} />
    </Suspense>
  );
}

/** The readings in a row, two by two on phones, then their time. CSS hides the row when it has none. */
export function RightNow({
  readings,
  snow,
  time,
}: {
  readings: Reading[];
  snow?: ReactNode;
  time?: ReactNode;
}) {
  return (
    <div className="forecast-wrap">
      <div className="readings" role="group" aria-label="Right now">
        {readings.map((reading) => (
          <ReadingView key={reading.label} reading={reading} />
        ))}
        {snow}
      </div>
      {time}
    </div>
  );
}
