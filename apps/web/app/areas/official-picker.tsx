"use client";
// The first-area screen's list, filter and map of the official places (MEDI-845). A press on a row or
// a pin opens the add-place sheet on that place, and the link leads to the search and map for any
// other one. The places come with the page, so typing in the filter asks for nothing. The rules and
// sentences are in official-places.ts.
import { memo, Suspense, use, useId, useLayoutEffect, useMemo, useState } from "react";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import { AddPlaceSheet } from "./add-place-sheet";
import type { ZonesResult } from "./areas-map";
import { AreasMapLoading } from "./areas-map-slot";
import type { ZoneMapPin } from "./map-style";
import {
  CUSTOM_PLACE_PATH,
  filters,
  groupPlaces,
  matchingPlaces,
  matchText,
  officialAbout,
  type OfficialPlace,
} from "./official-places";
import "./official-places.css";
import { onPhone } from "./phone-view";
import { ZoneMap } from "./zone-map";

interface PickProps {
  places: readonly OfficialPlace[];
  onPick: (place: OfficialPlace) => void;
}

const statesOf = (places: readonly OfficialPlace[]) => new Set(places.map(({ state }) => state));

/** The filter, then the places by state or province and range. Only the states are collapsed. */
function OfficialList({ places, onPick }: PickProps) {
  const units = useUnits();
  const id = useId();
  const [typed, setTyped] = useState("");
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  /** With no filter, a phone shows the states alone and a wider screen every place. */
  const openAtRest = () => (onPhone() ? new Set<string>() : statesOf(places));
  // Set before the first paint in the browser: the server can't know the screen's width.
  useLayoutEffect(() => setOpen(openAtRest()), []);

  const filtering = filters(typed);
  const shown = filtering ? matchingPlaces(places, typed) : places;
  function filter(next: string) {
    setTyped(next);
    setOpen(filters(next) ? statesOf(matchingPlaces(places, next)) : openAtRest());
  }
  function toggle(state: string) {
    const next = new Set(open);
    if (!next.delete(state)) next.add(state);
    setOpen(next);
  }

  return (
    <div className="official-list">
      <label htmlFor={`${id}-filter`}>Filter by name</label>
      <input
        id={`${id}-filter`}
        type="text"
        value={typed}
        onChange={(event) => filter(event.target.value)}
        autoComplete="off"
        autoCapitalize="off"
        spellCheck={false}
      />
      <p role="status">{filtering ? matchText(shown.length, typed) : null}</p>
      <div className="official-groups">
        {groupPlaces(shown).map(({ state, count, regions }) => (
          <details key={state} open={open.has(state)}>
            <summary
              onClick={(event) => {
                // React holds what is open, so the browser doesn't change it as well.
                event.preventDefault();
                toggle(state);
              }}
            >
              <h3>{state}</h3> <span>{count}</span>
            </summary>
            {regions.map(({ region, places: inRegion }) => (
              <div key={region}>
                <h4>{region}</h4>
                <ul>
                  {inRegion.map((place) => (
                    <li key={place.id}>
                      <button type="button" onClick={() => onPick(place)}>
                        <span className="official-name">{place.name}</span>{" "}
                        <span className="official-about">
                          <Measure text={officialAbout(place, units)} />
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </details>
        ))}
      </div>
    </div>
  );
}

/** The Areas map with a pin for each official place. Memoised: typing in the filter doesn't redraw it. */
const OfficialMap = memo(function OfficialMap({
  places,
  zones,
  onPick,
}: PickProps & { zones: Promise<ZonesResult> }) {
  const units = useUnits();
  const pins = useMemo<ZoneMapPin[]>(
    () =>
      places.map((place) => ({
        id: place.id,
        name: place.name,
        latitude: place.latitude,
        longitude: place.longitude,
        mark: "place",
        about: `${place.name}, ${officialAbout(place, units)}`,
        does: "save this place",
        listed: true,
      })),
    [places, units],
  );
  return (
    <ZoneMap
      id="official-map"
      heading={
        <h3 id="official-map-heading" className="visually-hidden">
          Map
        </h3>
      }
      shows="Medi's list of places and avalanche zones"
      help="Select a pin to save its place. Drag to move the map, and zoom in where pins are close together."
      pins={pins}
      zones={use(zones)}
      lazy
      onPin={(id) => {
        const place = places.find((p) => p.id === id);
        if (place) onPick(place);
      }}
    />
  );
});

export function OfficialPicker({
  places,
  zones,
}: {
  places: readonly OfficialPlace[];
  /** The page's own request for the zones: the list doesn't wait for it. */
  zones: Promise<ZonesResult>;
}) {
  const [picked, setPicked] = useState<OfficialPlace | null>(null);
  return (
    <section className="first-area" aria-labelledby="first-area-heading">
      <h2 id="first-area-heading">Where do you ride?</h2>
      <p>
        Pick a ski area, pass, peak or riding area. Medi saves it and sends its forecast each
        morning.
      </p>
      <div className="official-columns">
        <OfficialList places={places} onPick={setPicked} />
        <Suspense fallback={<AreasMapLoading />}>
          <OfficialMap places={places} zones={zones} onPick={setPicked} />
        </Suspense>
        <p>
          <a className="button-quiet" href={CUSTOM_PLACE_PATH}>
            Somewhere else? Search the whole map or drop a pin
          </a>
        </p>
      </div>
      {picked ? (
        <AddPlaceSheet
          fields={{
            name: picked.name,
            latitude: String(picked.latitude),
            longitude: String(picked.longitude),
          }}
          picked
          official={{ ...picked, distanceMiles: 0 }}
          onClose={() => setPicked(null)}
        />
      ) : null}
    </section>
  );
}
