// A saved area's AI summary (MEDI-186, MEDI-707), in two views: its paragraph under Next storm on
// Overview, and its suggestions under the danger in the Avalanche view. Plain text, no card and no
// warning colours (design.md). Each part waits for the saved areas the page asked for at the start and
// makes no summary request for any other point. The storm's sentence, built in code, stays as it is, so
// a missing summary hides nothing.
import { Suspense, type ReactNode } from "react";
import { expiryMarks, UntilExpiry } from "../../components/until-expiry";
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
import { FreshnessLine } from "./freshness-line";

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

/** When it was made, and why it is an older one. */
function MadeAt({ shown }: { shown: Extract<SummaryShown, { kind: "summary" }> }) {
  return (
    <>
      {shown.lastNote}
      {shown.madeAt ? (
        <>
          {" "}
          <FreshnessLine what="Made" at={shown.madeAt} />.
        </>
      ) : null}
    </>
  );
}

/** The fixed label with the center's forecast, then when the summary was made: in both views. */
function Label({ shown }: { shown: Extract<SummaryShown, { kind: "summary" }> }) {
  const { center, url } = shown.label;
  const text = `Read the full forecast from ${center}`;
  return (
    <>
      {SUGGESTION_LABEL}{" "}
      {url ? (
        <a className="standalone-link" href={url} rel="noreferrer">
          {text}
        </a>
      ) : (
        text
      )}
      .{shown.lastNote ? " " : null}
      <MadeAt shown={shown} />
    </>
  );
}

/** Overview's quiet paragraph, or nothing without a summary: the Avalanche view says why. */
export function AiParagraph({ shown }: { shown: SummaryShown }) {
  if (shown.kind !== "summary") return null;
  return (
    <p className="quiet ai-paragraph" {...(shown.validUntil ? expiryMarks(shown.validUntil) : {})}>
      <strong>AI summary</strong> {shown.text}{" "}
      <span className="note">
        <Label shown={shown} />
      </span>
    </p>
  );
}

/** The Avalanche view's section: where to ride, avoid and watch, or why there is no summary. */
export function AiSuggestions({ shown }: { shown: SummaryShown }) {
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
    case "summary": {
      if (
        !shown.suggestionsNote &&
        [shown.ride, shown.avoid, shown.watch, shown.gaps].every((list) => list.length === 0)
      ) {
        return null;
      }
      const lines = (
        <>
          <Suggestions heading="Ride" lines={shown.ride} />
          <Suggestions heading="Avoid" lines={shown.avoid} />
          {shown.suggestionsNote ? <p className="note">{shown.suggestionsNote}</p> : null}
          {shown.watch.length ? <p className="note">Watch: {shown.watch.join("; ")}.</p> : null}
          {shown.gaps.length ? (
            <p className="note">Gaps in the data: {shown.gaps.join("; ")}.</p>
          ) : null}
          <p className="note quiet">
            <Label shown={shown} />
          </p>
        </>
      );
      return (
        <Frame>
          {shown.validUntil ? (
            <UntilExpiry until={shown.validUntil} after={SUMMARY_SENTENCES.expired}>
              {lines}
            </UntilExpiry>
          ) : (
            lines
          )}
        </Frame>
      );
    }
  }
}

type SlotProps = {
  /** Which part of the summary: the paragraph on Overview, or the Avalanche view's suggestions. */
  part: "paragraph" | "suggestions";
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
  part,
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
  const shown = summaryShown(result, forecast, now, zone);
  return part === "paragraph" ? <AiParagraph shown={shown} /> : <AiSuggestions shown={shown} />;
}

/** The part for a saved area, or nothing for any other point. Exported for tests. */
export async function SavedAreaSummary({ areas, point, ...rest }: SlotProps) {
  const saved = await areas;
  const area = saved.ok ? savedAt(saved.areas, point) : undefined;
  if (!area) return null;
  const loading = (
    <p className="note quiet" role="status">
      {SUMMARY_SENTENCES.loading}
    </p>
  );
  return (
    <Suspense fallback={rest.part === "paragraph" ? loading : <Frame>{loading}</Frame>}>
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
