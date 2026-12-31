"use client";
// The add-place sheet once the area is saved (MEDI-665): it says so, and offers the nearby ski
// areas, passes and peaks, each with an Add that saves it at once. Done opens the first area's
// forecast page. The places are extras: until they load, or when they don't, there is no word of
// them. The rules and sentences are in add-place.ts.
import { unstable_rethrow } from "next/navigation";
import { useState, useTransition, type RefObject } from "react";
import type { NearbyPlace } from "../forecast/nearby";
import { PlacesCredit } from "../forecast/places-credit";
import {
  NAME_NOT_SAVED,
  NEARBY_UNCONFIRMED,
  placeAbout,
  type AddNearbyAnswer,
  type AddPlaceAnswer,
  type NearbyInput,
} from "./add-place";

/** The words in Add's place once there is nothing more to press. A refusal keeps Add. */
const SETTLED = {
  added: "Added",
  already: "Already saved",
  unconfirmed: "Not confirmed",
} as const;

function Check({ className }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      <path d="M4 12.5l5.5 5.5L20 6.5" fill="none" stroke="currentColor" strokeWidth="3" />
    </svg>
  );
}

export function SavedPlace({
  saved,
  places,
  add,
  headingId,
  heading,
  onDone,
}: {
  saved: Extract<AddPlaceAnswer, { status: "saved" }>;
  /** The nearby places to offer; none while they load. */
  places: readonly NearbyPlace[];
  add: (input: NearbyInput) => Promise<AddNearbyAnswer>;
  headingId: string;
  heading: RefObject<HTMLHeadingElement | null>;
  onDone: () => void;
}) {
  const [answers, setAnswers] = useState<ReadonlyMap<string, AddNearbyAnswer>>(new Map());
  const [pressed, setPressed] = useState<NearbyPlace | null>(null);
  const [adding, startAdding] = useTransition();
  const added = [...answers.values()].filter((answer) => answer.status === "added").length;

  /** One at a time: the API refuses one of two saves made at once for one user. */
  function press(place: NearbyPlace) {
    if (adding) return;
    const show = (answer: AddNearbyAnswer | null) =>
      setAnswers((all) => {
        const next = new Map(all);
        if (answer) next.set(keyOf(place), answer);
        else next.delete(keyOf(place));
        return next;
      });
    setPressed(place);
    show(null);
    startAdding(async () => {
      const { name, kind, latitude, longitude } = place;
      let answer: AddNearbyAnswer;
      try {
        answer = await add({ name, kind, latitude, longitude });
      } catch (error) {
        // Going to sign in arrives as an error Next.js handles.
        unstable_rethrow(error);
        answer = { status: "unconfirmed" };
      }
      startAdding(() => show(answer));
    });
  }

  const last = pressed ? answers.get(keyOf(pressed)) : undefined;
  return (
    <div className="place-sheet-saved">
      <div className="place-sheet-body">
        <h2 id={headingId} ref={heading} tabIndex={-1}>
          <Check className="place-sheet-check" />
          {saved.name} is saved
        </h2>
        <p>It&apos;s on your Areas page and in tomorrow&apos;s morning email.</p>
        {saved.unsavedName === null ? null : (
          <p className="error" role="alert">
            <strong>{saved.unsavedName}:</strong> {NAME_NOT_SAVED}
          </p>
        )}
        {places.length === 0 ? null : (
          <section className="place-sheet-extras" aria-labelledby={`${headingId}-extras`}>
            <h3 id={`${headingId}-extras`}>Add nearby places too?</h3>
            <ul>
              {places.map((place) => (
                <Row
                  key={keyOf(place)}
                  place={place}
                  answer={answers.get(keyOf(place))}
                  adding={adding && pressed !== null && keyOf(pressed) === keyOf(place)}
                  waits={adding}
                  onAdd={() => press(place)}
                />
              ))}
            </ul>
            <PlacesCredit />
          </section>
        )}
      </div>
      <div className="place-sheet-actions">
        <button type="button" onClick={onDone}>
          {added === 0 ? "Done" : `Done, ${added + 1} areas saved`}
        </button>
        <p className="visually-hidden" role="status">
          {adding && pressed ? `Adding ${pressed.name}.` : null}
          {!adding && pressed && last?.status === "added"
            ? `Added ${pressed.name}. ${last.savedAs ?? ""}`.trim()
            : null}
          {!adding && pressed && last?.status === "already"
            ? `${pressed.name} was already saved.`
            : null}
        </p>
      </div>
    </div>
  );
}

const keyOf = (place: NearbyPlace) => `${place.latitude},${place.longitude},${place.name}`;

function Row({
  place,
  answer,
  adding,
  waits,
  onAdd,
}: {
  place: NearbyPlace;
  answer: AddNearbyAnswer | undefined;
  adding: boolean;
  /** Any place is being added, this one or another. */
  waits: boolean;
  onAdd: () => void;
}) {
  const settled = answer && answer.status !== "failed" ? SETTLED[answer.status] : null;
  const error =
    answer?.status === "failed"
      ? answer.message
      : answer?.status === "unconfirmed"
        ? NEARBY_UNCONFIRMED
        : null;
  return (
    <li>
      <div>
        <strong>{place.name}</strong>
        <p className="note">{placeAbout(place)}</p>
        {answer?.status === "added" && answer.savedAs ? (
          <p className="note">{answer.savedAs}</p>
        ) : null}
      </div>
      {/* Marked disabled rather than disabled or taken away, so the keyboard keeps its place. */}
      <button
        type="button"
        className={settled ? "button-quiet place-sheet-settled" : "button-quiet"}
        aria-disabled={waits || settled !== null || undefined}
        onClick={settled ? undefined : onAdd}
      >
        {answer?.status === "added" || answer?.status === "already" ? <Check /> : null}
        {settled ?? (adding ? "Adding…" : "Add")}
        <span className="visually-hidden"> {place.name}</span>
      </button>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
    </li>
  );
}
