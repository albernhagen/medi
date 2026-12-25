"use client";

// The snow field while its probabilities stream in (MEDI-91). It stays one field the whole time, so
// a stake moved in the first seconds stays where it is and its status line announces the change.
// A Suspense boundary around the field would draw a second one and reset both.
import { useEffect, useState, type ComponentProps } from "react";
import { SnowField, type ProbabilityPanel } from "./charts";

export function StreamedSnowField({
  panel,
  ...field
}: Omit<ComponentProps<typeof SnowField>, "probabilities"> & {
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel>;
}) {
  const [probabilities, setProbabilities] = useState<ProbabilityPanel>({ status: "loading" });
  useEffect(() => {
    let current = true;
    void panel.then((ready) => {
      if (current) setProbabilities(ready);
    });
    return () => {
      current = false;
    };
  }, [panel]);
  return <SnowField {...field} probabilities={probabilities} />;
}
