// The AI summary section under the forecast's summary sentence (MEDI-186): plain text above a 1 px
// rule, no card and no warning colours (design.md). Only a saved area has one: the section waits
// for the saved areas the page asked for at the start and makes no summary request for any other
// point. The sentence built in code above it stays as it is, so a missing summary hides nothing.
import { Suspense, type ReactNode } from "react";
import type { Coordinates } from "../../lib/coordinates";
import { savedAt, type AreasResult } from "../areas/areas";
import type { SummaryResult } from "../areas/summary";
import {
  SUGGESTION_LABEL,
  SUMMARY_SENTENCES,
  summaryShown,
  type SuggestionLine,
  type SummaryShown,
} from "./ai-summary-view";
import type { AvalancheResult } from "./avalanche-forecast";

function Frame({ children }: { children: ReactNode }) {
  return (
    <section className="ai-summary" aria-labelledby="ai-summary-heading">
      <h2 id="ai-summary-heading">AI summary</h2>
      {children}
    </section>
  );
}

function Suggestions({ heading, lines }: { heading: string; lines: SuggestionLine[] }) {
  if (lines.length === 0) return null;
  return (
    <div className="ai-suggestions">
      <h3>{heading}</h3>
      <ul>
        {lines.map((s, i) => (
          <li key={i}>
            {s.title ? (
              <>
                <strong>{s.title}</strong>: {s.place ? `${s.place}. ` : null}
                {s.reason}
              </>
            ) : (
              <>
                <strong>{s.place}</strong>: {s.reason}
              </>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

export function AiSummary({ shown }: { shown: SummaryShown }) {
  switch (shown.kind) {
    case "none":
      return null;
    case "message":
      return (
        <Frame>
          <p className="note" role={shown.alert ? "alert" : undefined}>
            {shown.sentence}
          </p>
        </Frame>
      );
    case "summary":
      return (
        <Frame>
          <p>{shown.text}</p>
          {shown.madeAt || shown.lastNote ? (
            <p className="note quiet">
              {shown.lastNote ? `${shown.lastNote} ` : null}
              {shown.madeAt ? `Made ${shown.madeAt}.` : null}
            </p>
          ) : null}
          <Suggestions heading="Ride" lines={shown.ride} />
          <Suggestions heading="Avoid" lines={shown.avoid} />
          {shown.suggestionsNote ? <p className="note">{shown.suggestionsNote}</p> : null}
          {shown.watch.length ? <p className="note">Watch: {shown.watch.join("; ")}.</p> : null}
          {shown.gaps.length ? (
            <p className="note">Gaps in the data: {shown.gaps.join("; ")}.</p>
          ) : null}
          <p className="note quiet">
            {SUGGESTION_LABEL}{" "}
            {shown.label.url ? (
              <a href={shown.label.url} rel="noreferrer">
                Read the full forecast from {shown.label.center}
              </a>
            ) : (
              <>Read the full forecast from {shown.label.center}</>
            )}
            .
          </p>
        </Frame>
      );
  }
}

type SlotProps = {
  /** The saved areas, asked for at the start of the page. */
  areas: Promise<AreasResult>;
  point: Coordinates;
  /** The page's avalanche forecast, or null when it doesn't ask for one. */
  avalanche: Promise<AvalancheResult | null> | null;
  /** Asks the API for one area's summary; called only for a saved area. */
  load: (areaId: string) => Promise<SummaryResult>;
  now: Date;
  zone: string;
};

async function LiveAiSummary({
  areaId,
  avalanche,
  load,
  now,
  zone,
}: Omit<SlotProps, "areas" | "point"> & { areaId: string }) {
  const [result, forecast] = await Promise.all([
    load(areaId).catch((): SummaryResult => ({ ok: false })),
    avalanche ?? Promise.resolve(null),
  ]);
  return <AiSummary shown={summaryShown(result, forecast, now, zone)} />;
}

/** The section for a saved area, or nothing for any other point. Exported for tests. */
export async function SavedAreaSummary({ areas, point, ...rest }: SlotProps) {
  const saved = await areas;
  const area = saved.ok ? savedAt(saved.areas, point) : undefined;
  if (!area) return null;
  return (
    <Suspense
      fallback={
        <Frame>
          <p className="note quiet" role="status">
            {SUMMARY_SENTENCES.loading}
          </p>
        </Frame>
      }
    >
      <LiveAiSummary areaId={area.id} {...rest} />
    </Suspense>
  );
}

/**
 * Nothing shows until the saved areas arrive; for a saved area, a loading line shows until the
 * summary does. Neither holds up the rest of the page.
 */
export function AiSummarySlot(props: SlotProps) {
  return (
    <Suspense fallback={null}>
      <SavedAreaSummary {...props} />
    </Suspense>
  );
}
