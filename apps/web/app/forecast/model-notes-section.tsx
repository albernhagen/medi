// The notes a person keeps on how the models have done at their saved area (MEDI-429), under the forecast
// accuracy. Streamed in on its own: a failure shows here only. The list and the form are
// model-notes-view.tsx.
import { Suspense } from "react";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { dayIn, type ModelNotesResult } from "./model-notes";
import { addModelNoteAction, deleteModelNoteAction } from "./model-notes-actions";
import { ModelNotesFrame, ModelNotesView } from "./model-notes-view";
import "./model-notes.css";

interface SlotProps {
  areaId: string;
  result: Promise<ModelNotesResult>;
  now: Date;
}

/** The section once the API has answered. */
export async function LiveModelNotes({ areaId, result, now }: SlotProps) {
  // loadModelNotes rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (!answer.ok) {
    return (
      <ModelNotesFrame>
        <p role="alert">
          {"failure" in answer
            ? tooManyRequestsText(answer.retryAfterSeconds)
            : "Your notes didn't load. Try again in a few minutes."}
        </p>
      </ModelNotesFrame>
    );
  }
  return (
    <ModelNotesView
      key={areaId}
      answer={answer.notes}
      today={dayIn(answer.notes.timeZone, now)}
      add={addModelNoteAction.bind(null, areaId)}
      remove={deleteModelNoteAction.bind(null, areaId)}
    />
  );
}

export function ModelNotesSlot(props: SlotProps) {
  return (
    <Suspense
      fallback={
        <ModelNotesFrame>
          <p className="note quiet" role="status">
            Loading your notes.
          </p>
        </ModelNotesFrame>
      }
    >
      <LiveModelNotes {...props} />
    </Suspense>
  );
}
