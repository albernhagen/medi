"use client";
// The Areas page map (MEDI-323): the shared zone map (zone-map.tsx) with the saved areas as pins.
// Each pin carries its area's name and 7-day snow range; choosing one marks its table row, and
// choosing a row marks its pin and centres the map (MEDI-322, area-choice.tsx). A phone doesn't show
// the table with the map, so the marked pin has a card that leads back to its row (MEDI-649). The
// Avalanches layer (avalanche-layer-view.tsx, MEDI-695) is off until a person turns it on. The official
// places the user hasn't saved are open dots that open a place's card (MEDI-847).
import { useEffect, useMemo, useRef, useState } from "react";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import type { Coordinates } from "../../lib/coordinates";
import { useAreaChoice } from "./area-choice";
import { areaForecastPath } from "./areas";
import { initialView, MAP_ID, type ZonesResult } from "./areas-map";
import { useAvalancheLayer } from "./avalanche-layer-view";
import { pinSnowText } from "./compare";
import { useLoadedGlances, type Glances } from "./loaded-glances";
import type { ZoneMapPin } from "./map-style";
import { officialAbout, type OfficialPlace } from "./official-places";
import { onPhone } from "./phone-view";
import type { SaveAction } from "./save-button";
import { ZoneMap, type Lookup } from "./zone-map";

/** A saved area on the map. */
export interface MapPin extends Coordinates {
  id: string;
  name: string;
}

/** One empty list for every render, so the map isn't given its pins again. */
const NO_PLACES: readonly OfficialPlace[] = [];

/** A phone's card for the marked area; areas-phone.css leaves it out on a wider screen. */
function AreaPinCard({ pin }: { pin: ZoneMapPin }) {
  const { choice, choose, show } = useAreaChoice();
  const card = useRef<HTMLElement | null>(null);
  // A press on a pin brings its card into view; it opens under the map.
  useEffect(() => {
    if (choice?.by !== "map" || choice.focus || !onPhone()) return;
    card.current?.scrollIntoView({ block: "nearest" });
  }, [choice]);
  return (
    <section ref={card} className="map-card area-pin-card" aria-label="Marked area">
      <p className="map-card-name">{pin.name}</p>
      {pin.snow ? (
        <p>
          <Measure text={`${pin.snow} of snow in 7 days`} />
        </p>
      ) : null}
      <div className="map-card-actions">
        <a className="map-open" href={areaForecastPath(pin)}>
          Open forecast
        </a>
        <button
          type="button"
          className="button-quiet"
          onClick={() => {
            show("list");
            // By "map", so the row scrolls into view once the list is back.
            choose({ id: pin.id, by: "map", focus: true });
          }}
        >
          Show in list
        </button>
      </div>
    </section>
  );
}

export function AreasMap({
  pins,
  official = NO_PLACES,
  zones,
  glances = {},
  around,
  lookup,
  save,
}: {
  pins: readonly MapPin[];
  /** The official places the user hasn't saved. */
  official?: readonly OfficialPlace[];
  zones: ZonesResult;
  /** The table's own glances by area id: each pin's snow range shows once its row's has loaded. */
  glances?: Glances;
  /**
   * Opens the map on this point and the zones round it with the Avalanches layer on, and a phone on its
   * map: "All seasons and filters" under an area's Maps view (MEDI-695, MEDI-812).
   */
  around?: Coordinates | undefined;
  lookup: Lookup;
  save: SaveAction;
}) {
  const { choice, choose, show } = useAreaChoice();
  const [first] = useState(() => around && initialView([around]));
  useEffect(() => {
    if (first) show("map");
  }, [first, show]);
  const layer = useAvalancheLayer(first !== undefined);
  const loaded = useLoadedGlances(glances);
  const units = useUnits();
  const areaPins = useMemo<ZoneMapPin[]>(
    () =>
      pins.map((pin) => {
        const snow = pinSnowText(loaded[pin.id], units);
        return {
          ...pin,
          snow,
          chosen: pin.id === choice?.id,
          about: snow ? `${pin.name}, ${snow} of snow in 7 days` : pin.name,
          does: "mark its row",
        };
      }),
    [pins, loaded, choice, units],
  );
  const officialPins = useMemo<ZoneMapPin[]>(
    () =>
      official.map((place) => ({
        id: place.id,
        name: place.name,
        latitude: place.latitude,
        longitude: place.longitude,
        mark: "official",
        about: `${place.name}, ${officialAbout(place, units)}`,
        does: "see this place",
        listed: true,
        facts: { name: place.name, elevationFeet: place.elevationFeet },
        official: { ...place, distanceMiles: 0 },
      })),
    [official, units],
  );
  // The saved areas come last, so they are drawn on top.
  const allPins = useMemo(() => [...officialPins, ...areaPins], [officialPins, areaPins]);
  const chosen = areaPins.find((pin) => pin.chosen);
  // A chosen row moves the map; a chosen pin is already in view. Only a new choice moves it, so a
  // list that reloads after a save leaves the map where it is.
  const centreOn = useMemo<Coordinates | null>(() => {
    const pin = choice?.by === "table" ? pins.find((p) => p.id === choice.id) : undefined;
    return pin ? { latitude: pin.latitude, longitude: pin.longitude } : null;
  }, [choice]);
  return (
    <ZoneMap
      // A phone's List view asks for no tiles: the map starts once it is on the screen.
      lazy
      pinCard={chosen ? <AreaPinCard key={chosen.id} pin={chosen} /> : null}
      id={MAP_ID}
      heading={
        <h2 id={`${MAP_ID}-heading`} className="visually-hidden">
          Map
        </h2>
      }
      shows="your areas and avalanche zones"
      help={
        <>
          {pins.length > 0 ? (
            <>
              <span className="map-help-wide">
                Select a pin to mark its row in the table, or a row to find its pin.
              </span>
              <span className="map-help-phone">
                Select a pin to see its area and go to its row in the list.
              </span>{" "}
              Select any other place to see its avalanche zone and danger.
            </>
          ) : (
            "Select a place on the map to see its avalanche zone and danger."
          )}
          {official.length > 0 ? " Small open dots are official places you haven't saved." : null}{" "}
          Drag to move the map.
        </>
      }
      status={chosen ? `${chosen.name} is marked on the map and in the table.` : null}
      pins={allPins}
      zones={zones}
      first={first}
      centreOn={centreOn}
      onPin={(id) => choose({ id, by: "map" })}
      lookup={lookup}
      save={save}
      layer={layer}
    />
  );
}
