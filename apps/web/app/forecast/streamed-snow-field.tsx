"use client";

// The snow field while its probabilities stream in (MEDI-91), and the other elevations' lines
// (MEDI-653). It stays one field the whole time, so a stake moved in the first seconds stays where it
// is and its status line announces the change. A Suspense boundary around the field would draw a
// second one and reset both. "Try again" (MEDI-654) asks for the probabilities alone, so the rest of
// the field stays as it is.
import { useRef, useState, type ComponentProps } from "react";
import { SnowField, type ProbabilityPanel } from "./charts";
import type { ElevationLine } from "./elevation-lines";
import type { ProbabilityResult } from "./probabilities";
import { probabilityPanel } from "./probability-panel";
import { useStreamed } from "./streamed-panel";

const LOADING: ProbabilityPanel = { status: "loading" };
const RETRYING: ProbabilityPanel = { status: "loading", retrying: true };
const NO_LINES: readonly ElevationLine[] = [];
const NONE = Promise.resolve(NO_LINES);

export function StreamedSnowField({
  panel,
  retryRange,
  zone = "UTC",
  otherElevations = NONE,
  ...field
}: Omit<ComponentProps<typeof SnowField>, "probabilities" | "otherElevations" | "onRetryRange"> & {
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel>;
  /** Asks for the probabilities again. Without it a failure has no "Try again" button. */
  retryRange?: (() => Promise<ProbabilityResult | null>) | undefined;
  /** The point's time zone, for the time of a retry's answer. */
  zone?: string;
  /** Never rejects: the server turns a failure into no lines. */
  otherElevations?: Promise<readonly ElevationLine[]> | undefined;
}) {
  const key = `${field.elevation} ft ${field.hourly.times.join()}`;
  const streamed = useStreamed(panel, key, LOADING);
  const lines = useStreamed(otherElevations, key, NO_LINES);
  // What the reader's own retry shows, in place of the page's answer it was pressed on. A newer
  // answer from the page, for other hours or another elevation too, wins over it.
  const [retry, setRetry] = useState<{ of: ProbabilityPanel; shows: ProbabilityPanel } | null>(
    null,
  );
  const running = useRef<ProbabilityPanel | null>(null);
  const onRetryRange =
    retryRange &&
    (() => {
      // One request a press, and none while one is on its way.
      if (running.current === streamed) return;
      running.current = streamed;
      setRetry({ of: streamed, shows: RETRYING });
      const { times } = field.hourly;
      void retryRange()
        .then((result) => probabilityPanel(result, times, field.forecastAt, zone))
        .catch(() => probabilityPanel(null, times))
        .then((shows) => {
          if (running.current === streamed) running.current = null;
          setRetry((now) => (now?.of === streamed ? { of: streamed, shows } : now));
        });
    });
  return (
    <SnowField
      {...field}
      probabilities={retry?.of === streamed ? retry.shows : streamed}
      onRetryRange={onRetryRange}
      otherElevations={lines}
    />
  );
}
