"use client";

// The snow field while its probabilities stream in (MEDI-91). It stays one field the whole time, so
// a stake moved in the first seconds stays where it is and its status line announces the change.
// A Suspense boundary around the field would draw a second one and reset both.
import type { ComponentProps } from "react";
import { SnowField, type ProbabilityPanel } from "./charts";
import { useStreamedPanel } from "./streamed-panel";

export function StreamedSnowField({
  panel,
  ...field
}: Omit<ComponentProps<typeof SnowField>, "probabilities"> & {
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel>;
}) {
  const probabilities = useStreamedPanel(panel, field.hourly.times.join(), { status: "loading" });
  return <SnowField {...field} probabilities={probabilities} />;
}
