// "History" in the area page's History view (MEDI-701): how the danger and the listed problems changed over
// the last 7 days, 30 days or the season. Server component: it streams in from its own API call, so the page
// shows while it loads and a failure shows here only. history-view.tsx draws it.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import type { LookupInput } from "../../lib/coordinates";
import { historyAction } from "./actions";
import { historyShown, type HistoryRange, type HistoryResult } from "./history";
import { History, HistoryLoading } from "./history-view";

const HEADING_ID = "history-heading";

interface SlotProps {
  result: Promise<HistoryResult>;
  /** The range in the address, which `result` is for. */
  range: HistoryRange;
  /** The address's point, to come back to after a sign-in. */
  input: LookupInput;
  /** The point's time zone, for which day is today. */
  zone: string;
  /** "Red Mountain Pass, 11,018 ft". */
  place: string;
}

function HistoryFrame({ place, children }: { place: string; children: ReactNode }) {
  return (
    <section id="history" className="history" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID}>History</h2>
      <p className="note quiet">
        <Measure text={place} />
      </p>
      {children}
    </section>
  );
}

async function LiveHistory({ result, range, input, zone }: Omit<SlotProps, "place">) {
  return (
    <History
      first={historyShown(range, await result)}
      load={historyAction.bind(null, input, zone)}
    />
  );
}

/** The section, with a loading line until the API answers. */
export function HistorySlot({ place, ...live }: SlotProps) {
  return (
    <HistoryFrame place={place}>
      <Suspense fallback={<HistoryLoading range={live.range} />}>
        <LiveHistory {...live} />
      </Suspense>
    </HistoryFrame>
  );
}
