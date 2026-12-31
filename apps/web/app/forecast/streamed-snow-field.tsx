"use client";

// The snow field while its probabilities stream in (MEDI-91), and the other elevations' lines
// (MEDI-653). It stays one field the whole time, so a stake moved in the first seconds stays where it
// is and its status line announces the change. A Suspense boundary around the field would draw a
// second one and reset both.
import type { ComponentProps } from "react";
import { SnowField, type ProbabilityPanel } from "./charts";
import type { ElevationLine } from "./elevation-lines";
import { useStreamed } from "./streamed-panel";

const LOADING: ProbabilityPanel = { status: "loading" };
const NO_LINES: readonly ElevationLine[] = [];
const NONE = Promise.resolve(NO_LINES);

export function StreamedSnowField({
  panel,
  otherElevations = NONE,
  ...field
}: Omit<ComponentProps<typeof SnowField>, "probabilities" | "otherElevations"> & {
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel>;
  /** Never rejects: the server turns a failure into no lines. */
  otherElevations?: Promise<readonly ElevationLine[]> | undefined;
}) {
  const key = `${field.elevation} ft ${field.hourly.times.join()}`;
  const probabilities = useStreamed(panel, key, LOADING);
  const lines = useStreamed(otherElevations, key, NO_LINES);
  return <SnowField {...field} probabilities={probabilities} otherElevations={lines} />;
}
