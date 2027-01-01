"use client";

// The snow field while its probabilities stream in (MEDI-91), and the other elevations' lines
// (MEDI-653). It stays one field the whole time, so a stake moved in the first seconds stays where it
// is and its status line announces the change. A Suspense boundary around the field would draw a
// second one and reset both. "Try again" asks for the probabilities alone (MEDI-654), so the rest of
// the field stays as it was.
import { useRef, useState, type ComponentProps } from "react";
import { SnowField } from "./charts";
import type { ElevationLine } from "./elevation-lines";
import type { ProbabilityResult } from "./probabilities";
import { probabilityPanel, type ProbabilityPanel } from "./probability-panel";
import { useStreamed } from "./streamed-panel";

const LOADING: ProbabilityPanel = { status: "loading" };
const RETRYING: ProbabilityPanel = { status: "retrying" };
const NO_LINES: readonly ElevationLine[] = [];
const NONE = Promise.resolve(NO_LINES);

/**
 * The panel to show, and what a press on "Try again" does: it asks once, and a press while that runs
 * asks for nothing. What came back belongs to the panel the page sent (`sent`), so a page loaded again
 * or moved to another elevation shows its own, and an answer that comes after that is dropped.
 */
function useRetry(
  sent: ProbabilityPanel,
  ask: (() => Promise<ProbabilityPanel>) | undefined,
): [ProbabilityPanel, (() => void) | undefined] {
  const [retried, setRetried] = useState({ sent, panel: sent });
  const asking = useRef<ProbabilityPanel | null>(null);
  const press = async () => {
    if (!ask || asking.current === sent) return;
    asking.current = sent;
    setRetried({ sent, panel: RETRYING });
    const panel = await ask();
    if (asking.current !== sent) return;
    asking.current = null;
    setRetried({ sent, panel });
  };
  return [retried.sent === sent ? retried.panel : sent, ask && (() => void press())];
}

export function StreamedSnowField({
  panel,
  retry,
  zone,
  otherElevations = NONE,
  ...field
}: Omit<ComponentProps<typeof SnowField>, "probabilities" | "onRetry" | "otherElevations"> & {
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel>;
  /** Asks the server for the probabilities again. Without it there is no "Try again". */
  retry?: (() => Promise<ProbabilityResult | null>) | undefined;
  /** The point's time zone, for the time of an answer that came from a retry. */
  zone?: string | undefined;
  /** Never rejects: the server turns a failure into no lines. */
  otherElevations?: Promise<readonly ElevationLine[]> | undefined;
}) {
  const { times } = field.hourly;
  const key = `${field.elevation} ft ${times.join()}`;
  const ask =
    retry &&
    (() =>
      retry().then(
        (result) => probabilityPanel(result, times, field.forecastAt, zone),
        () => probabilityPanel(null, times),
      ));
  const [probabilities, onRetry] = useRetry(useStreamed(panel, key, LOADING), ask);
  const lines = useStreamed(otherElevations, key, NO_LINES);
  return (
    <SnowField {...field} probabilities={probabilities} onRetry={onRetry} otherElevations={lines} />
  );
}
