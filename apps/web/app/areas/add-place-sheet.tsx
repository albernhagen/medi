"use client";
// The sheet every Save opens (MEDI-349): the place, then nearby ski areas, passes and peaks, then
// elevations. Each step asks for its data when it opens, through a server action (the browser never
// calls the API, ADR-0032); one that doesn't load says so and can be skipped. Save goes to the new
// area's forecast page. The rules, lists and sentences are in add-place.ts.
import { unstable_rethrow } from "next/navigation";
import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  useTransition,
  type FormEvent,
  type ReactNode,
} from "react";
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { NO_PLACES, PLACE_MILES, type NearbyPlacesResult } from "../forecast/nearby";
import { useOpenForm } from "../reload/open-forms";
import { DASHBOARD_PATH } from "../sign-in/session";
import {
  addPlaceAction,
  lookupPlaceAction,
  placesAroundAction,
  sharedPlacesAction,
} from "./actions";
import {
  defaultPlaceId,
  ELEVATION_FAILED,
  ELEVATIONS_NOTE,
  firstElevations,
  NEARBY_FAILED,
  nearbyChoices,
  placeLine,
  SHARED_FAILED,
  type AddPlaceAnswer,
  type AddPlaceInput,
  type SharedPlacesResult,
} from "./add-place";
import { checkName, CREATE_MESSAGES, NAME_MAX, NAME_MESSAGE } from "./areas";
import type { PlaceLookupResult } from "./areas-map";
import { MAX_ELEVATION_OFFSET_FEET, MAX_ELEVATIONS, type ElevationRow } from "./elevations";
import { ElevationRows } from "./elevations-editor";
import type { SaveAreaFields } from "./save-area-form";

/** What the sheet asks the web server; tests pass their own. */
export interface AddPlaceActions {
  shared: (latitude: number, longitude: number) => Promise<SharedPlacesResult>;
  around: (latitude: number, longitude: number) => Promise<NearbyPlacesResult>;
  lookup: (latitude: number, longitude: number) => Promise<PlaceLookupResult>;
  add: (input: AddPlaceInput) => Promise<AddPlaceAnswer>;
}

const SERVER: AddPlaceActions = {
  shared: sharedPlacesAction,
  around: placesAroundAction,
  lookup: lookupPlaceAction,
  add: addPlaceAction,
};

type Step = 1 | 2 | 3;
const TITLES: Record<Step, string> = { 1: "The place", 2: "Nearby places", 3: "Elevations" };

/** The first step's second choice; no shared place's id has a space. */
const NEW = "a new place";

const pointKey = (at: Coordinates) => `${at.latitude},${at.longitude}`;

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

function Loading({ children }: { children: ReactNode }) {
  return (
    <p className="quiet" role="status">
      {children}
    </p>
  );
}

/** A step whose data didn't load: the wait past the rate limit, then what the user can still do. */
function Failed({ result, text }: { result: { ok: false } | RateLimited; text: string }) {
  const limited = "failure" in result ? `${tooManyRequestsText(result.retryAfterSeconds)} ` : "";
  return <p role="alert">{limited + text}</p>;
}

export function AddPlaceSheet({
  fields,
  picked = false,
  onClose,
  actions = SERVER,
}: {
  fields: SaveAreaFields;
  /** The user picked the place by `fields.name`, so a shared place of another name isn't preselected. */
  picked?: boolean;
  onClose: () => void;
  actions?: AddPlaceActions;
}) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement | null>(null);
  const heading = useRef<HTMLHeadingElement | null>(null);
  const [step, setStep] = useState<Step>(1);
  const [chosen, setChosen] = useState<string | null>(null);
  const [name, setName] = useState(fields.name);
  const [nameError, setNameError] = useState(false);
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());
  const [edited, setEdited] = useState<{ key: string; rows: ElevationRow[] } | null>(null);
  /** The place the elevations step was opened for: rows nobody has seen are never saved. */
  const [sawElevationsOf, setSawElevationsOf] = useState<string | null>(null);
  const [answer, setAnswer] = useState<AddPlaceAnswer | null>(null);
  const [saving, startSaving] = useTransition();
  useOpenForm(true);

  const point = { latitude: Number(fields.latitude), longitude: Number(fields.longitude) };
  const shared = useAnswer<SharedPlacesResult>(
    true,
    pointKey(point),
    () => actions.shared(point.latitude, point.longitude),
    { ok: false },
  );
  const places = shared?.ok ? shared.places : [];
  const first = defaultPlaceId(places, picked ? fields.name : null) ?? NEW;
  const choice = chosen ?? first;
  const place = places.find((p) => p.id === choice);
  const at: Coordinates = place ?? point;
  const around = useAnswer<NearbyPlacesResult>(
    step >= 2,
    pointKey(at),
    () => actions.around(at.latitude, at.longitude),
    { ok: false },
  );
  const nearby = around?.ok ? nearbyChoices(around.places) : [];
  const found = useAnswer<PlaceLookupResult>(
    step === 3 && !place,
    pointKey(point),
    () => actions.lookup(point.latitude, point.longitude),
    { ok: false, failure: "unavailable" },
  );
  const ownFeet = place ? place.elevationFeet : found?.ok ? found.place.elevationFeet : null;
  const rowsKey = `${choice} ${ownFeet}`;
  const rows =
    edited?.key === rowsKey
      ? edited.rows
      : ownFeet === null
        ? null
        : firstElevations(ownFeet, place?.kind ?? "other");

  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();
    // Closing it puts focus back on the Save button that opened it.
    return () => element?.close();
  }, []);
  const finished = answer?.status === "partly" || answer?.status === "unconfirmed";
  useEffect(() => heading.current?.focus(), [step, finished]);

  /** After a save, or one that may have happened, the page's own Save must not be pressed again. */
  const close = () => {
    if (saving) return;
    if (answer?.status === "partly") window.location.assign(answer.href);
    else if (answer?.status === "unconfirmed") window.location.assign(DASHBOARD_PATH);
    else onClose();
  };
  const goTo = (next: Step) => {
    setAnswer(null);
    setStep(next);
    if (next === 3) setSawElevationsOf(choice);
  };
  const back = () => (step === 1 ? close() : goTo(step === 3 ? 2 : 1));

  function next() {
    if (step === 1) {
      if (choice === NEW && !checkName(name)) return setNameError(true);
      // The choice stands from here on, also when a slow answer comes in later.
      setChosen(choice);
    }
    goTo(step === 1 ? 2 : 3);
  }

  function skip() {
    if (step === 1) {
      setName(fields.name);
      setNameError(false);
      setChosen(first);
      goTo(2);
    } else if (step === 2) {
      setTicked(new Set());
      goTo(3);
    } else {
      save(false);
    }
  }

  function save(withElevations = sawElevationsOf === choice) {
    if (saving) return;
    setAnswer(null);
    const input: AddPlaceInput = {
      name: place?.name ?? name,
      latitude: at.latitude,
      longitude: at.longitude,
      placeId: place?.id ?? null,
      elevations: withElevations && rows && ownFeet !== null ? { rows, ownFeet } : null,
      nearby: nearby
        .filter((p) => ticked.has(pointKey(p)))
        .map(({ name, kind, latitude, longitude }) => ({ name, kind, latitude, longitude })),
    };
    startSaving(async () => {
      try {
        const result = await actions.add(input);
        startSaving(() => setAnswer(result));
      } catch (error) {
        // Going to the new area's forecast, or to sign in, arrives as an error Next.js handles.
        unstable_rethrow(error);
        startSaving(() => setAnswer({ status: "unconfirmed" }));
      }
    });
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    if (step === 3) save();
    else if (step === 2 || shared) next();
  }

  const newPlace = (
    <div className="place-sheet-field">
      <label htmlFor={`${id}-name`}>Name</label>
      <input
        id={`${id}-name`}
        value={name}
        onChange={(event) => {
          setName(event.target.value);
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
        Only you see this name. Others who use Medi see the place under its name on the map.
      </p>
    </div>
  );

  const steps: Record<Step, () => ReactNode> = {
    1: () => {
      if (!shared) return <Loading>Checking for places already saved near here.</Loading>;
      if (places.length === 0) {
        return (
          <>
            {shared.ok ? null : <Failed result={shared} text={SHARED_FAILED} />}
            {newPlace}
          </>
        );
      }
      return (
        <>
          <fieldset className="place-sheet-choices">
            <legend>Already on Medi</legend>
            {places.map((p) => (
              <label key={p.id}>
                <input
                  type="radio"
                  name={`${id}-place`}
                  checked={choice === p.id}
                  onChange={() => setChosen(p.id)}
                />
                <span>
                  Use this place
                  <span className="place-sheet-line">{placeLine(p)}</span>
                </span>
              </label>
            ))}
            <label>
              <input
                type="radio"
                name={`${id}-place`}
                checked={choice === NEW}
                onChange={() => setChosen(NEW)}
              />
              <span>Save as a new area</span>
            </label>
          </fieldset>
          {choice === NEW ? newPlace : null}
        </>
      );
    },
    2: () => {
      if (!around) {
        return (
          <Loading>
            Looking for ski areas, passes and peaks within {PLACE_MILES} miles. This can take a few
            seconds.
          </Loading>
        );
      }
      if (!around.ok) return <Failed result={around} text={NEARBY_FAILED} />;
      if (nearby.length === 0) return <p>{NO_PLACES}</p>;
      return (
        <>
          <fieldset className="place-sheet-choices">
            <legend>Tick any to save them as areas too</legend>
            {nearby.map((p) => (
              <label key={pointKey(p)}>
                <input
                  type="checkbox"
                  checked={ticked.has(pointKey(p))}
                  onChange={() =>
                    setTicked((before) => {
                      const after = new Set(before);
                      if (!after.delete(pointKey(p))) after.add(pointKey(p));
                      return after;
                    })
                  }
                />
                <span className="place-sheet-line">{placeLine(p)}</span>
              </label>
            ))}
          </fieldset>
          <p className="note quiet">
            One within 1 mile of a place already on Medi is saved as that place. Places from{" "}
            <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>, found with{" "}
            <a href="https://photon.komoot.io/">Photon</a>.
          </p>
        </>
      );
    },
    3: () => {
      if (!place && !found) return <Loading>Looking up this place&apos;s elevation.</Loading>;
      if (!rows || ownFeet === null) {
        const limited = found && !found.ok && found.failure === "rate_limited" ? found : null;
        return <Failed result={limited ?? { ok: false }} text={ELEVATION_FAILED} />;
      }
      const change = (after: ElevationRow[]) => setEdited({ key: rowsKey, rows: after });
      return (
        <>
          <p className="note quiet">
            Up to {MAX_ELEVATIONS}, each within {MAX_ELEVATION_OFFSET_FEET.toLocaleString("en-US")}{" "}
            ft of the place&apos;s own, which comes first.
          </p>
          <ElevationRows
            id={id}
            rows={rows}
            ownFeet={ownFeet}
            busy={saving}
            invalid={false}
            onChange={change}
          />
          {rows.length < MAX_ELEVATIONS ? (
            <button
              type="button"
              className="button-quiet"
              disabled={saving}
              onClick={() => change([...rows, { label: "", feet: "" }])}
            >
              Add an elevation
            </button>
          ) : null}
          <p className="note quiet">{ELEVATIONS_NOTE}</p>
        </>
      );
    },
  };

  const body = finished ? (
    <div role="alert" className="place-sheet-result">
      {answer.status === "partly" ? (
        <>
          <p>Saved {answer.name}. Not every nearby place was saved.</p>
          {answer.unsaved.map((u) => (
            <p key={u.name}>
              <strong>{u.name}:</strong> {u.message}
            </p>
          ))}
        </>
      ) : (
        <p>{CREATE_MESSAGES.unavailable}</p>
      )}
    </div>
  ) : (
    steps[step]()
  );

  return (
    <dialog
      ref={dialog}
      className="place-sheet"
      aria-labelledby={`${id}-step ${id}-heading`}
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
      <form onSubmit={submit} noValidate aria-busy={saving || undefined}>
        <div className="place-sheet-body">
          <div>
            <p id={`${id}-step`} className="note quiet">
              {finished ? "Save an area" : `Save an area, step ${step} of 3`}
            </p>
            <h2 id={`${id}-heading`} ref={heading} tabIndex={-1}>
              {finished ? "Check what was saved" : TITLES[step]}
            </h2>
          </div>
          {body}
          {answer?.status === "failed" ? (
            <p className="error" role="alert">
              {answer.message}
            </p>
          ) : null}
        </div>
        <div className="place-sheet-actions">
          {finished ? (
            <a
              className="map-open"
              href={answer.status === "partly" ? answer.href : DASHBOARD_PATH}
            >
              {answer.status === "partly" ? "Open its forecast" : "Open your Areas page"}
            </a>
          ) : (
            <>
              <button type="button" className="button-quiet" disabled={saving} onClick={back}>
                Back
              </button>
              <button type="button" className="button-quiet" disabled={saving} onClick={skip}>
                {step === 3 ? "Skip and save" : "Skip"}
              </button>
              {step === 3 ? null : (
                <button
                  type="submit"
                  className={step === 2 ? "button-quiet" : undefined}
                  disabled={saving || (step === 1 && !shared)}
                >
                  Next
                </button>
              )}
              {step === 1 ? null : (
                <button
                  type={step === 3 ? "submit" : "button"}
                  disabled={saving}
                  onClick={step === 3 ? undefined : () => save()}
                >
                  {saving ? "Saving…" : "Save"}
                </button>
              )}
            </>
          )}
          <p className="visually-hidden" role="status">
            {saving ? "Saving. Each new area can take a few seconds." : null}
          </p>
        </div>
      </form>
    </dialog>
  );
}
