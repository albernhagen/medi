"use client";

// The snow field while its probabilities stream in (MEDI-91), and the other elevations' lines
// (MEDI-653). It stays one field the whole time, so a stake moved in the first seconds stays where it
// is and its status line announces the change. A Suspense boundary around the field would draw a
// second one and reset both. "Try again" after a failure (MEDI-654) changes the same field too.
import type { ComponentProps } from "react";
import { SnowField } from "./charts";
import type { ElevationLine } from "./elevation-lines";
import { probabilityPanel, type ProbabilityPanel, type ProbabilityResult } from "./probabilities";
import { useRangeRetry } from "./range-retry";
import { useStreamed } from "./streamed-panel";

const LOADING: ProbabilityPanel = { status: "loading" };
const NO_LINES: readonly ElevationLine[] = [];
const NONE = Promise.resolve(NO_LINES);

export function StreamedSnowField({
  panel,
  load,
  zone,
  otherElevations = NONE,
  ...field
}: Omit<ComponentProps<typeof SnowField>, "probabilities" | "retry" | "otherElevations"> & {
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel>;
  /** Asks for the probabilities once more; without it a failure has no "Try again". */
  load?: (() => Promise<ProbabilityResult | null>) | undefined;
  /** The point's time zone, for the time of an answer a retry brings. */
  zone?: string | undefined;
  /** Never rejects: the server turns a failure into no lines. */
  otherElevations?: Promise<readonly ElevationLine[]> | undefined;
}) {
  const { times } = field.hourly;
  const key = `${field.elevation} ft ${times.join()}`;
  const own = useStreamed(panel, key, LOADING);
  const range = useRangeRetry(own, load, (result) =>
    probabilityPanel(result, times, field.forecastAt, zone),
  );
  const lines = useStreamed(otherElevations, key, NO_LINES);
  return (
    <SnowField {...field} probabilities={range.panel} retry={range.retry} otherElevations={lines} />
  );
}
