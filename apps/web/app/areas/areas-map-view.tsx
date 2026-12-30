"use client";
// The Areas page map (MEDI-323): each avalanche zone filled with today's danger colour at half
// strength, the saved areas as pins, and a five-level key under it. Each pin carries its area's name
// and 7-day snow range; choosing one marks its table row, and choosing a row marks its pin and
// centres the map (MEDI-322, area-choice.tsx). A click or tap away from a pin drops a temporary pin
// and opens a card with the place name and elevation (one lookup through a server action), the zone
// and danger (from the zones already loaded), and Open forecast and Save.
// Dragging pans and the buttons zoom; neither asks for anything. The browser never calls the API
// (ADR-0032). Rules and projection live in areas-map.ts.
import "maplibre-gl/dist/maplibre-gl.css";
import {
  useActionState,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent,
} from "react";
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { spokenLengths } from "../../lib/units";
import { forecastPath } from "../sign-in/session";
import { useAreaChoice } from "./area-choice";
import {
  CREATE_MESSAGES,
  SAVE_IDLE,
  areaCoordinates,
  placeAreaName,
  type SaveAreaState,
} from "./areas";
import {
  DANGER_LEVELS,
  LABEL,
  MAP_ID,
  ZONES_UNAVAILABLE,
  dangerLabel,
  elevationText,
  initialView,
  isClick,
  labelLines,
  lookupFailureText,
  onWorld,
  pan,
  placeLabels,
  pointAt,
  project,
  unitsPerPixel,
  unproject,
  viewBox,
  zonePath,
  zoneLine,
  zoom,
  type MapView,
  type PlaceLookupResult,
  type ZonesResult,
} from "./areas-map";
import { keepBaseMap } from "./base-map";
import { pinSnowText } from "./compare";
import { useLoadedGlances, type Glances } from "./loaded-glances";
import { BASE_MAP_UNAVAILABLE, TERRAIN_ATTRIBUTION_URL, type StylePin } from "./map-style";

/** A saved area on the map. */
export interface MapPin extends Coordinates {
  id: string;
  name: string;
}

type Lookup = (latitude: number, longitude: number) => Promise<PlaceLookupResult>;
type SaveAction = (state: SaveAreaState, form: FormData) => Promise<SaveAreaState>;

/** A plain-map pin's radius in pixels; the chosen area's is larger, as on the base map. */
const PIN_RADIUS = 6;
const CHOSEN_RADIUS = 8;
/** The frame's size before the browser has measured it: globals.css's size above 1000 px. */
const FIRST_FRAME = { width: 420, height: 420 };
/** World units to 3 decimals: well under a pixel at the closest zoom. */
const at3 = (n: number) => Number(n.toFixed(3));

/** The key under the map: every level with its number and word, and "No rating". */
export function DangerKey() {
  return (
    <ul className="map-key" aria-label="Avalanche danger key">
      {DANGER_LEVELS.map((level) => (
        <li key={level}>
          <span className={`glance-swatch danger-swatch-${level}`} aria-hidden="true" />
          {dangerLabel(level)}
        </li>
      ))}
      <li className="quiet">
        <span className="glance-swatch map-key-unrated" aria-hidden="true" />
        No rating
      </li>
    </ul>
  );
}

/** Under the map: the key and the sources' credit, or why the zones aren't shaded. */
export function ZonesNote({ zones }: { zones: ZonesResult }) {
  if (!zones.ok) {
    return (
      <p className="map-note" role="status">
        {"failure" in zones ? tooManyRequestsText(zones.retryAfterSeconds) : ZONES_UNAVAILABLE}
      </p>
    );
  }
  const credited = zones.sources.filter((s) => s.status !== "failed");
  return (
    <>
      <DangerKey />
      {credited.length > 0 ? (
        <p className="map-note quiet">
          Today&apos;s avalanche danger from{" "}
          {credited.map((s, i) => (
            <span key={s.url}>
              {i > 0 ? " and " : null}
              <a href={s.url}>{s.name}</a>
            </span>
          ))}
          .
          {zones.sources.some((s) => s.status === "stale")
            ? " Some zones are from an older copy."
            : null}
        </p>
      ) : null}
    </>
  );
}

/** The card's Save: the existing add-area action, named after the place. */
function SaveButton({ action, fields }: { action: SaveAction; fields: Record<string, string> }) {
  const [state, formAction, pending] = useActionState(action, SAVE_IDLE);
  const done = state.status === "saved" || state.status === "unconfirmed";
  return (
    <form action={formAction} className="map-save" aria-busy={pending || undefined}>
      {Object.entries(fields).map(([name, value]) => (
        <input key={name} type="hidden" name={name} value={value} />
      ))}
      {done ? null : (
        <button type="submit" disabled={pending}>
          {pending ? "Saving…" : "Save"}
        </button>
      )}
      <p className="quiet" role="status">
        {state.status === "saved" && !pending ? `Saved as ${state.name}.` : null}
      </p>
      {state.status === "failed" && !pending ? (
        <p className="error" role="alert">
          {state.message}
        </p>
      ) : null}
      {state.status === "unconfirmed" && !pending ? (
        <p className="error" role="alert">
          {CREATE_MESSAGES.unavailable}
        </p>
      ) : null}
    </form>
  );
}

export type CardLookup = { status: "loading" } | { status: "done"; result: PlaceLookupResult };

/** The card for a clicked point: place, elevation, zone and danger, then Open forecast and Save. */
export function PlaceCard({
  point,
  lookup,
  zones,
  save,
  onClose,
}: {
  point: Coordinates;
  lookup: CardLookup;
  zones: ZonesResult;
  save: SaveAction;
  onClose?: () => void;
}) {
  const place = lookup.status === "done" && lookup.result.ok ? lookup.result.place : null;
  const failure = lookup.status === "done" && !lookup.result.ok ? lookup.result : null;
  const zone = zoneLine(zones, point);
  const text = { latitude: String(point.latitude), longitude: String(point.longitude) };
  const elevation = place ? elevationText(place) : null;
  return (
    <section className="map-card" aria-label="Selected place" aria-live="polite">
      <p className="map-card-name">
        {lookup.status === "loading"
          ? "Looking up this place…"
          : place?.name || areaCoordinates(point)}
      </p>
      {elevation ? <p className="quiet">{elevation}</p> : null}
      {failure ? <p>{lookupFailureText(failure)}</p> : null}
      {zone.zone ? <p>Zone: {zone.zone}</p> : null}
      {zone.danger !== null ? (
        <p>
          <span className={`glance-swatch danger-swatch-${zone.danger}`} aria-hidden="true" />
          Danger today: {dangerLabel(zone.danger)}
        </p>
      ) : zone.note ? (
        <p className="quiet">{zone.zone ? `Danger today: ${zone.note}` : zone.note}</p>
      ) : null}
      <div className="map-card-actions">
        {failure?.failure === "not_covered" ? null : (
          <>
            <a className="map-open" href={forecastPath(text)}>
              Open forecast
            </a>
            {lookup.status === "done" ? (
              <SaveButton
                action={save}
                fields={{ name: placeAreaName(place?.name ?? "", point), ...text }}
              />
            ) : null}
          </>
        )}
        {onClose ? (
          <button type="button" className="button-quiet" onClick={onClose}>
            Close
          </button>
        ) : null}
      </div>
    </section>
  );
}

/** A saved area on the plain map: a button that marks its table row, with its label when it has room. */
function PlainPin({
  pin,
  scale,
  labelTop,
  onChoose,
}: {
  pin: StylePin;
  /** World units per pixel, so pins and labels keep their size as the map zooms. */
  scale: number;
  /** How far the label's top is from the pin, in pixels; undefined when it has no room. */
  labelTop: number | undefined;
  onChoose: () => void;
}) {
  const at = project(pin);
  const about = pin.snow ? `${pin.name}, ${pin.snow} of snow in 7 days` : pin.name;
  return (
    <g
      className={pin.chosen ? "map-area map-area-chosen" : "map-area"}
      role="button"
      tabIndex={0}
      aria-pressed={pin.chosen === true}
      aria-label={`${spokenLengths(about)}: mark its row`}
      onClick={onChoose}
      onKeyDown={(event) => {
        if (event.key !== "Enter" && event.key !== " ") return;
        event.preventDefault();
        onChoose();
      }}
    >
      <title>{about}</title>
      <circle
        className="map-pin"
        cx={at3(at.x)}
        cy={at3(at.y)}
        r={at3((pin.chosen ? CHOSEN_RADIUS : PIN_RADIUS) * scale)}
      />
      {labelTop !== undefined ? (
        <text fontSize={at3(LABEL.size * scale)} strokeWidth={at3(3 * scale)}>
          {labelLines(pin.name, pin.snow ?? "").map((line, i) => (
            <tspan
              key={i}
              x={at3(at.x)}
              y={at3(at.y + (labelTop + LABEL.size + i * LABEL.line) * scale)}
            >
              {line}
            </tspan>
          ))}
        </text>
      ) : null}
    </g>
  );
}

type Drag = { id: number; from: { x: number; y: number }; view: MapView; moved: boolean };

/** The map, its zoom buttons, the card for a clicked point, and the key. */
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
  const [view, setView] = useState<MapView>(() => initialView(pins));
  const [picked, setPicked] = useState<{ point: Coordinates; seq: number } | null>(null);
  const [card, setCard] = useState<CardLookup>({ status: "loading" });
  const drag = useRef<Drag | null>(null);
  const seq = useRef(0);
  // The base map (MEDI-516) draws over the plain map once it has loaded. Until then, and whenever
  // it can't load, the plain map below is the map.
  const [base, setBase] = useState<"pending" | "ready" | "failed">("pending");
  const baseContainer = useRef<HTMLDivElement | null>(null);
  const pickRef = useRef<(point: Coordinates) => void>(() => {});
  const frameBox = useRef<HTMLDivElement | null>(null);
  const [frame, setFrame] = useState(FIRST_FRAME);
  const { choice, choose } = useAreaChoice();
  const loaded = useLoadedGlances(glances);
  const areaPins = useMemo<StylePin[]>(
    () =>
      pins.map((pin) => ({
        ...pin,
        snow: pinSnowText(loaded[pin.id]),
        chosen: pin.id === choice?.id,
      })),
    [pins, loaded, choice],
  );
  const chosen = areaPins.find((pin) => pin.chosen);
  const paths = useMemo(
    () =>
      zones.ok
        ? zones.zones.map((z) => ({
            key: z.id + z.center,
            d: zonePath(z),
            danger: z.danger,
            title: `${z.zone}, ${z.center}: ${z.danger === null ? "No rating" : dangerLabel(z.danger)}`,
          }))
        : [],
    [zones],
  );

  /** Drops the temporary pin and makes this click's one lookup. A later click wins. */
  function pick(point: Coordinates) {
    const mine = ++seq.current;
    setPicked({ point, seq: mine });
    setCard({ status: "loading" });
    lookup(point.latitude, point.longitude)
      .catch((): PlaceLookupResult => ({ ok: false, failure: "unavailable" }))
      .then((result) => {
        if (seq.current === mine) setCard({ status: "done", result });
      });
  }

  function close() {
    seq.current++;
    setPicked(null);
  }

  pickRef.current = pick;
  // One base map for the life of this component: started once, then handed each new set of zones
  // and pins (the page reloads its list after a save) and the picked point.
  const [keeper] = useState(() => keepBaseMap({ onState: (state) => setBase(state) }));
  useEffect(() => {
    keeper.setAreas(zones.ok ? zones.zones : [], areaPins);
  }, [keeper, areaPins, zones]);
  // A chosen row moves both maps; a chosen pin is already in view. Only a new choice moves them,
  // so a list that reloads after a save leaves the map where it is.
  useEffect(() => {
    if (choice?.by !== "table") return;
    const pin = pins.find((p) => p.id === choice.id);
    if (!pin) return;
    keeper.centre(pin);
    setView((before) => ({ ...before, ...project(pin) }));
  }, [keeper, choice]);
  useEffect(() => {
    keeper.setPicked(picked ? picked.point : null);
  }, [keeper, picked]);
  useEffect(() => {
    const container = baseContainer.current;
    if (!container) return;
    keeper.attach(container, {
      onPick: (point) => pickRef.current(point),
      onPin: (id) => choose({ id, by: "map" }),
    });
    return () => keeper.detach();
  }, [keeper, choose]);
  useEffect(() => {
    const box = frameBox.current;
    if (!box) return;
    const watcher = new ResizeObserver(() =>
      setFrame({ width: box.clientWidth, height: box.clientHeight }),
    );
    watcher.observe(box);
    return () => watcher.disconnect();
  }, []);

  function onPointerDown(event: PointerEvent<SVGSVGElement>) {
    // A pin is a button: pressing it marks its row, never a lookup.
    if ((event.target as Element).closest(".map-area") || event.button !== 0) return;
    event.currentTarget.setPointerCapture?.(event.pointerId);
    drag.current = {
      id: event.pointerId,
      from: { x: event.clientX, y: event.clientY },
      view,
      moved: false,
    };
  }

  function onPointerMove(event: PointerEvent<SVGSVGElement>) {
    const d = drag.current;
    if (!d || d.id !== event.pointerId) return;
    const to = { x: event.clientX, y: event.clientY };
    if (!d.moved && isClick(d.from, to)) return;
    d.moved = true;
    const scale = unitsPerPixel(d.view, event.currentTarget.getBoundingClientRect());
    setView(pan(d.view, -(to.x - d.from.x) * scale, -(to.y - d.from.y) * scale));
  }

  function onPointerUp(event: PointerEvent<SVGSVGElement>) {
    const d = drag.current;
    drag.current = null;
    if (!d || d.id !== event.pointerId || d.moved) return;
    const at = pointAt(view, event.currentTarget.getBoundingClientRect(), {
      x: event.clientX,
      y: event.clientY,
    });
    // Off the edge of the world there is no place: no pin, no card, no lookup.
    if (!onWorld(at)) return;
    pick(unproject(at));
  }

  function onKeyDown(event: KeyboardEvent<SVGSVGElement>) {
    // Keys on a focused pin are its own: Enter marks its row, never a lookup.
    if (event.target !== event.currentTarget) return;
    const step = view.width * 0.1;
    const moves: Record<string, () => MapView> = {
      ArrowLeft: () => pan(view, -step, 0),
      ArrowRight: () => pan(view, step, 0),
      ArrowUp: () => pan(view, 0, -step),
      ArrowDown: () => pan(view, 0, step),
      "+": () => zoom(view, 2),
      "=": () => zoom(view, 2),
      "-": () => zoom(view, 0.5),
    };
    const move = moves[event.key];
    if (move) {
      event.preventDefault();
      setView(move());
    } else if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      pick(unproject(view));
    } else if (event.key === "Escape") {
      close();
    }
  }

  const scale = unitsPerPixel(view, frame);
  const here = picked ? project(picked.point) : null;
  // The chosen area's label is placed first and always shows.
  const labelTops = placeLabels(
    (chosen ? [chosen, ...areaPins.filter((pin) => pin !== chosen)] : areaPins).map((pin) => {
      const at = project(pin);
      return {
        id: pin.id,
        x: at.x / scale,
        y: at.y / scale,
        lines: labelLines(pin.name, pin.snow ?? ""),
        chosen: pin.chosen === true,
      };
    }),
  );
  return (
    <section id={MAP_ID} className="areas-map" aria-labelledby="areas-map-heading">
      <h2 id="areas-map-heading" className="visually-hidden">
        Map
      </h2>
      <div ref={frameBox} className="map-frame" data-base={base}>
        <div
          className="base-map"
          aria-hidden={base === "ready" ? undefined : true}
          inert={base !== "ready"}
        >
          {/* The map library styles its own container, so it gets one of its own. */}
          <div
            ref={baseContainer}
            role="application"
            aria-label="Map of your areas and avalanche zones, with towns, roads and terrain"
            aria-describedby="areas-map-help"
          />
        </div>
        <svg
          viewBox={viewBox(view)}
          role="application"
          aria-label="Map of your areas and avalanche zones"
          aria-describedby="areas-map-help"
          tabIndex={0}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={() => (drag.current = null)}
          onKeyDown={onKeyDown}
        >
          <g className="map-zones">
            {paths.map((p) => (
              <path
                key={p.key}
                d={p.d}
                className={
                  p.danger === null ? "map-zone map-zone-unrated" : `map-zone danger-${p.danger}`
                }
              >
                <title>{p.title}</title>
              </path>
            ))}
          </g>
          {areaPins.map((pin) => (
            <PlainPin
              key={pin.id}
              pin={pin}
              scale={scale}
              labelTop={labelTops.get(pin.id)}
              onChoose={() => choose({ id: pin.id, by: "map" })}
            />
          ))}
          {here ? (
            <circle
              className="map-pin map-pin-new"
              cx={at3(here.x)}
              cy={at3(here.y)}
              r={at3(PIN_RADIUS * scale)}
            />
          ) : null}
        </svg>
        <div className="map-zoom">
          <button
            type="button"
            className="button-quiet"
            aria-label="Zoom in"
            onClick={() => {
              if (!keeper.zoom("in")) setView(zoom(view, 2));
            }}
          >
            +
          </button>
          <button
            type="button"
            className="button-quiet"
            aria-label="Zoom out"
            onClick={() => {
              if (!keeper.zoom("out")) setView(zoom(view, 0.5));
            }}
          >
            −
          </button>
        </div>
      </div>
      <p id="areas-map-help" className="map-note quiet">
        {pins.length > 0
          ? "Select a pin to mark its row in the table, or a row to find its pin. Select any other place to see its avalanche zone and danger. Drag to move the map."
          : "Select a place on the map to see its avalanche zone and danger. Drag to move the map."}
      </p>
      <p className="visually-hidden" role="status">
        {chosen ? `${chosen.name} is marked on the map and in the table.` : null}
      </p>
      {base === "failed" ? (
        <p className="map-note" role="status">
          {BASE_MAP_UNAVAILABLE}
        </p>
      ) : null}
      {base === "ready" ? (
        <p className="map-note quiet">
          Base map from <a href="https://openfreemap.org">OpenFreeMap</a>,{" "}
          <a href="https://www.openmaptiles.org/">© OpenMapTiles</a>, data from{" "}
          <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>. Terrain from{" "}
          <a href={TERRAIN_ATTRIBUTION_URL}>Terrain Tiles</a>.
        </p>
      ) : null}
      {picked ? (
        <PlaceCard
          key={picked.seq}
          point={picked.point}
          lookup={card}
          zones={zones}
          save={save}
          onClose={close}
        />
      ) : null}
      <ZonesNote zones={zones} />
    </section>
  );
}
