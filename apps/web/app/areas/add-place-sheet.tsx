"use client";
// The sheet every Save opens (MEDI-349), one screen since MEDI-664: the name, which place's forecast
// to follow when that is a real choice, and the elevations. It asks for its data as it opens, through
// server actions (the browser never calls the API, ADR-0032), and Save area never needs the answers:
// a part whose data isn't there is left out. Once saved, it says so and offers the nearby places
// (saved-place.tsx, MEDI-665); leaving it opens the new area's forecast page. The rules and
// sentences are in add-place.ts.
import { unstable_rethrow } from "next/navigation";
import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  useTransition,
  type FormEvent,
} from "react";
import type { Coordinates } from "../../lib/coordinates";
import type { NearbyPlacesResult } from "../forecast/nearby";
import { useOpenForm } from "../reload/open-forms";
import { DASHBOARD_PATH } from "../sign-in/session";
import {
  addNearbyAction,
  addPlaceAction,
  lookupPlaceAction,
  placesAroundAction,
  sharedPlacesAction,
} from "./actions";
import {
  firstElevations,
  forecastForChoices,
  nearbyChoices,
  placeToSave,
  type AddNearbyAnswer,
  type AddPlaceAnswer,
  type AddPlaceInput,
  type NearbyInput,
  type SharedPlace,
  type SharedPlacesResult,
} from "./add-place";
import { checkName, CREATE_MESSAGES, NAME_MAX, NAME_MESSAGE, shortPlaceName } from "./areas";
import type { PlaceLookupResult } from "./areas-map";
import { feetText, SUGGESTED_CLIMB_FEET } from "./elevations";
import type { SaveAreaFields } from "./save-area-form";
import { SavedPlace } from "./saved-place";

/** What the sheet asks the web server; tests pass their own. */
export interface AddPlaceActions {
  shared: (latitude: number, longitude: number) => Promise<SharedPlacesResult>;
  lookup: (latitude: number, longitude: number) => Promise<PlaceLookupResult>;
  add: (input: AddPlaceInput) => Promise<AddPlaceAnswer>;
  around: (latitude: number, longitude: number) => Promise<NearbyPlacesResult>;
  addNearby: (input: NearbyInput) => Promise<AddNearbyAnswer>;
}

const SERVER: AddPlaceActions = {
  shared: sharedPlacesAction,
  lookup: lookupPlaceAction,
  add: addPlaceAction,
  around: placesAroundAction,
  // Looked up at the press, not on import: a page test that never adds one needn't stand in for it.
  addNearby: (input) => addNearbyAction(input),
};

/** The answer for `key`, asked for once `wanted`; null until it is in. A call that threw failed. */
function useAnswer<T>(wanted: boolean, key: string, ask: () => Promise<T>, failed: T): T | null {
  const [got, setGot] = useState<{ key: string; answer: T } | null>(null);
  const has = got?.key === key;
  useEffect(() => {
    if (!wanted || has) return;
    let current = true;
    ask()
      .catch(() => failed)
      .then((answer) => {
        if (current) setGot({ key, answer });
      });
    return () => {
      current = false;
    };
    // `ask` and `failed` are new on every render and only change with the key.
  }, [wanted, has, key]);
  return has ? got.answer : null;
}

export function AddPlaceSheet({
  fields,
  picked = false,
  official,
  onClose,
  actions = SERVER,
}: {
  fields: SaveAreaFields;
  /** The user picked the place by `fields.name`, so the sheet doesn't ask which place they mean. */
  picked?: boolean;
  /** The official place itself, when the user picked it from the list: nothing is looked up (MEDI-845). */
  official?: SharedPlace;
  onClose: () => void;
  actions?: AddPlaceActions;
}) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement | null>(null);
  const heading = useRef<HTMLHeadingElement | null>(null);
  const nameInput = useRef<HTMLInputElement | null>(null);
  /** What the user typed as the name; until then the field follows the place. */
  const [typed, setTyped] = useState<string | null>(null);
  const [nameError, setNameError] = useState(false);
  const [usePin, setUsePin] = useState(false);
  const [higher, setHigher] = useState(true);
  /** The look-ups as they were at the press on Save area, so a late one can't change the screen. */
  const [held, setHeld] = useState<{
    shared: SharedPlacesResult | null;
    found: PlaceLookupResult | null;
  } | null>(null);
  const [answer, setAnswer] = useState<AddPlaceAnswer | null>(null);
  const [saving, startSaving] = useTransition();
  useOpenForm(true);

  const point = { latitude: Number(fields.latitude), longitude: Number(fields.longitude) };
  const key = `${point.latitude},${point.longitude}`;
  const looked = useAnswer<SharedPlacesResult>(
    official === undefined,
    key,
    () => actions.shared(point.latitude, point.longitude),
    { ok: false },
  );
  const sharedNow: SharedPlacesResult | null = official ? { ok: true, places: [official] } : looked;
  const shared = held ? held.shared : sharedNow;
  const { place: first, ask } = placeToSave(
    shared?.ok ? shared.places : [],
    picked ? fields.name : null,
  );
  const place = ask && usePin ? null : first;
  // A shared place's elevation came with it; only the pin's own is looked up.
  const pinShown = shared !== null && (first === null || ask);
  const foundNow = useAnswer<PlaceLookupResult>(
    pinShown,
    key,
    () => actions.lookup(point.latitude, point.longitude),
    { ok: false, failure: "unavailable" },
  );
  const found = held ? held.found : foundNow;
  const loading = shared === null || (pinShown && found === null);
  // Asked for after the save: server actions run one at a time, so before it they would hold it up.
  const saved = answer?.status === "saved" ? answer : null;
  const near = saved ?? point;
  const around = useAnswer<NearbyPlacesResult>(
    saved !== null,
    `${near.latitude},${near.longitude}`,
    () => actions.around(near.latitude, near.longitude),
    { ok: false },
  );

  // Only a looked-up name is shortened, never one the user typed or picked (MEDI-723).
  const name = typed ?? (picked ? fields.name : shortPlaceName(place?.name ?? fields.name));
  const pinFeet = found?.ok ? found.place.elevationFeet : null;
  const ownFeet = place ? place.elevationFeet : pinFeet;
  const rows = ownFeet === null ? null : firstElevations(ownFeet, place?.kind ?? "other");
  const up = rows?.[1];

  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();
    // Closing it puts focus back on the Save button that opened it.
    return () => element?.close();
  }, []);
  const unconfirmed = answer?.status === "unconfirmed";
  const finished = saved !== null || unconfirmed;
  useEffect(() => heading.current?.focus(), [finished]);

  /** After a save, or one that may have happened, the page's own Save must not be pressed again. */
  const close = () => {
    if (saving) return;
    if (saved) window.location.assign(saved.href);
    else if (unconfirmed) window.location.assign(DASHBOARD_PATH);
    else onClose();
  };

  function save(event: FormEvent) {
    event.preventDefault();
    if (saving) return;
    if (!checkName(name)) {
      setNameError(true);
      // Brings the field back into view when the sheet is scrolled down.
      nameInput.current?.focus();
      return;
    }
    setAnswer(null);
    setHeld({ shared, found });
    const at: Coordinates = place ?? point;
    const input: AddPlaceInput = {
      name,
      latitude: at.latitude,
      longitude: at.longitude,
      placeId: place?.id ?? null,
      elevations: higher && up && ownFeet !== null ? { rows, ownFeet } : null,
    };
    const show = (result: AddPlaceAnswer) =>
      startSaving(() => {
        setAnswer(result);
        // A saved area leaves the look-ups as they were, so none is made after it.
        if (result.status !== "saved") setHeld(null);
      });
    startSaving(async () => {
      try {
        show(await actions.add(input));
      } catch (error) {
        // Going to sign in arrives as an error Next.js handles.
        unstable_rethrow(error);
        show({ status: "unconfirmed" });
      }
    });
  }

  const nameField = (
    <div className="place-sheet-field">
      <label htmlFor={`${id}-name`}>Name</label>
      <input
        id={`${id}-name`}
        ref={nameInput}
        value={name}
        onChange={(event) => {
          setTyped(event.target.value);
          setNameError(false);
        }}
        maxLength={NAME_MAX}
        autoComplete="off"
        aria-invalid={nameError ? true : undefined}
        aria-describedby={`${id}-name-note`}
      />
      {nameError ? (
        <p className="error" role="alert">
          {NAME_MESSAGE}
        </p>
      ) : null}
      <p id={`${id}-name-note`} className="note quiet">
        Only you see this name.
      </p>
    </div>
  );

  const words = ask && first ? forecastForChoices(first, pinFeet) : null;
  const forecastFor = words ? (
    <fieldset className="place-sheet-choices">
      <legend>Forecast for</legend>
      {([words.place, words.pin] as const).map((choice, i) => (
        <label key={i}>
          <input
            type="radio"
            name={`${id}-place`}
            checked={usePin === (i === 1)}
            onChange={() => setUsePin(i === 1)}
          />
          <span>
            {choice.title}
            <span className="place-sheet-line note quiet">{choice.note}</span>
          </span>
        </label>
      ))}
    </fieldset>
  ) : null;

  const elevations =
    ownFeet === null ? null : (
      <fieldset className="place-sheet-choices">
        <legend>Elevations to forecast</legend>
        <p className="place-sheet-own">{feetText(ownFeet)}, the place&apos;s own elevation</p>
        {up ? (
          <label>
            <input type="checkbox" checked={higher} onChange={() => setHigher(!higher)} />
            <span className="place-sheet-line">
              Also {feetText(Number(up.feet))}, {feetText(SUGGESTED_CLIMB_FEET)} higher
            </span>
          </label>
        ) : null}
        <p className="note quiet">Change these any time on the area&apos;s page.</p>
      </fieldset>
    );

  const body = unconfirmed ? (
    <div role="alert" className="place-sheet-result">
      <p>{CREATE_MESSAGES.unavailable}</p>
    </div>
  ) : (
    <>
      {nameField}
      {forecastFor}
      {elevations}
      <p className={loading ? "note quiet" : "visually-hidden"} role="status">
        {loading ? "Looking up this place's elevation. You can save without waiting." : null}
      </p>
    </>
  );

  return (
    <dialog
      ref={dialog}
      className="place-sheet"
      aria-labelledby={`${id}-heading`}
      // It can open inside the map's card, which reads its changes out; the sheet reads its own.
      aria-live="off"
      onCancel={(event) => {
        event.preventDefault();
        close();
      }}
      // A browser may close it without asking, on a second Escape. While it saves, it comes back.
      onClose={(event) => {
        if (event.currentTarget.open) return;
        if (saving) event.currentTarget.showModal();
        else close();
      }}
    >
      {saved ? (
        <SavedPlace
          saved={saved}
          places={around?.ok ? nearbyChoices(around.places) : []}
          add={actions.addNearby}
          headingId={`${id}-heading`}
          heading={heading}
          onDone={close}
        />
      ) : (
        <form onSubmit={save} noValidate aria-busy={saving || undefined}>
          <div className="place-sheet-body">
            <h2 id={`${id}-heading`} ref={heading} tabIndex={-1}>
              {unconfirmed ? "Check what was saved" : "Save this area"}
            </h2>
            {body}
          </div>
          <div className="place-sheet-actions">
            {answer?.status === "failed" ? (
              <p className="error" role="alert">
                {answer.message}
              </p>
            ) : null}
            {unconfirmed ? (
              <a className="map-open" href={DASHBOARD_PATH}>
                Open your Areas page
              </a>
            ) : (
              <>
                <button type="button" className="button-quiet" disabled={saving} onClick={close}>
                  Cancel
                </button>
                <button type="submit" disabled={saving}>
                  {saving ? "Saving…" : "Save area"}
                </button>
              </>
            )}
            <p className="visually-hidden" role="status">
              {saving ? "Saving. A new area can take a few seconds." : null}
            </p>
          </div>
        </form>
      )}
    </dialog>
  );
}
