"use client";
// The Areas page map (MEDI-323): the shared zone map (zone-map.tsx) with the saved areas as pins.
// Each pin carries its area's name and 7-day snow range; choosing one marks its table row, and
// choosing a row marks its pin and centres the map (MEDI-322, area-choice.tsx).
import { useMemo } from "react";
import type { Coordinates } from "../../lib/coordinates";
import { useAreaChoice } from "./area-choice";
import { MAP_ID, type ZonesResult } from "./areas-map";
import { pinSnowText } from "./compare";
import { useLoadedGlances, type Glances } from "./loaded-glances";
import type { ZoneMapPin } from "./map-style";
import { ZoneMap, type Lookup, type SaveAction } from "./zone-map";

/** A saved area on the map. */
export interface MapPin extends Coordinates {
  id: string;
  name: string;
}

export function AreasMap({
  pins,
  zones,
  glances = {},
  lookup,
  save,
}: {
  pins: readonly MapPin[];
  zones: ZonesResult;
  /** The table's own glances by area id: each pin's snow range shows once its row's has loaded. */
  glances?: Glances;
  lookup: Lookup;
  save: SaveAction;
}) {
  const { choice, choose } = useAreaChoice();
  const loaded = useLoadedGlances(glances);
  const areaPins = useMemo<ZoneMapPin[]>(
    () =>
      pins.map((pin) => {
        const snow = pinSnowText(loaded[pin.id]);
        return {
          ...pin,
          snow,
          chosen: pin.id === choice?.id,
          about: snow ? `${pin.name}, ${snow} of snow in 7 days` : pin.name,
          does: "mark its row",
        };
      }),
    [pins, loaded, choice],
  );
  const chosen = areaPins.find((pin) => pin.chosen);
  // A chosen row moves the map; a chosen pin is already in view. Only a new choice moves it, so a
  // list that reloads after a save leaves the map where it is.
  const centreOn = useMemo<Coordinates | null>(() => {
    const pin = choice?.by === "table" ? pins.find((p) => p.id === choice.id) : undefined;
    return pin ? { latitude: pin.latitude, longitude: pin.longitude } : null;
  }, [choice]);
  return (
    <ZoneMap
      id={MAP_ID}
      heading={
        <h2 id={`${MAP_ID}-heading`} className="visually-hidden">
          Map
        </h2>
      }
      shows="your areas and avalanche zones"
      help={
        pins.length > 0
          ? "Select a pin to mark its row in the table, or a row to find its pin. Select any other place to see its avalanche zone and danger. Drag to move the map."
          : "Select a place on the map to see its avalanche zone and danger. Drag to move the map."
      }
      status={chosen ? `${chosen.name} is marked on the map and in the table.` : null}
      pins={areaPins}
      zones={zones}
      centreOn={centreOn}
      onPin={(id) => choose({ id, by: "map" })}
      lookup={lookup}
      save={save}
    />
  );
}
