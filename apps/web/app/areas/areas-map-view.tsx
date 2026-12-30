"use client";
// The Areas page map (MEDI-323): each avalanche zone filled with today's danger colour at half
// strength, the saved areas as pins, and a five-level key under it. A click or tap away from a pin
// drops a temporary pin and opens a card with the place name and elevation (one lookup through a
// server action), the zone and danger (from the zones already loaded), and Open forecast and Save.
// Dragging pans and the buttons zoom; neither asks for a lookup. The browser never calls the API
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
import { forecastPath } from "../sign-in/session";
import {
  CREATE_MESSAGES,
  SAVE_IDLE,
  areaCoordinates,
  placeAreaName,
  type SaveAreaState,
} from "./areas";
import {
  ASPECT,
  DANGER_LEVELS,
  ZONES_UNAVAILABLE,
  dangerLabel,
  elevationText,
  initialView,
  isClick,
  lookupFailureText,
  onWorld,
  pan,
  project,
  unproject,
  viewBox,
  zonePath,
  zoneLine,
  zoom,
  type MapView,
  type PlaceLookupResult,
  type ZonesResult,
} from "./areas-map";
import { startBaseMap, type BaseMapHandle } from "./base-map";
import { BASE_MAP_UNAVAILABLE, TERRAIN_ATTRIBUTION_URL } from "./map-style";

/** A saved area on the map, with the link to its forecast. */
export interface MapPin extends Coordinates {
  id: string;
  name: string;
  href: string;
}

type Lookup = (latitude: number, longitude: number) => Promise<PlaceLookupResult>;
type SaveAction = (state: SaveAreaState, form: FormData) => Promise<SaveAreaState>;

/** A pin's radius as a share of the view's width, so pins keep their size as the map zooms. */
const PIN = 0.011;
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

type Drag = { id: number; from: { x: number; y: number }; view: MapView; moved: boolean };

/** The map, its zoom buttons, the card for a clicked point, and the key. */
export function AreasMap({
  pins,
  zones,
  lookup,
  save,
}: {
  pins: readonly MapPin[];
  zones: ZonesResult;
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
  const baseMap = useRef<BaseMapHandle | null>(null);
  const pickRef = useRef<(point: Coordinates) => void>(() => {});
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
  const areasRef = useRef({ zones, pins });
  areasRef.current = { zones, pins };
  useEffect(() => {
    const container = baseContainer.current;
    if (!container) return;
    let live = true;
    startBaseMap({
      container,
      zones: areasRef.current.zones.ok ? areasRef.current.zones.zones : [],
      pins: areasRef.current.pins,
      onPick: (point) => pickRef.current(point),
    }).then(
      (handle) => {
        if (!live) return handle.remove();
        baseMap.current = handle;
        setBase("ready");
      },
      () => {
        if (live) setBase("failed");
      },
    );
    return () => {
      live = false;
      baseMap.current?.remove();
      baseMap.current = null;
    };
  }, []);

  // The page reloads its list after a save, which hands in new pins and zones. The map stays where
  // the reader left it and only its zones and pins change.
  useEffect(() => {
    baseMap.current?.setAreas(zones.ok ? zones.zones : [], pins);
  }, [pins, zones, base]);

  useEffect(() => {
    baseMap.current?.setPicked(picked ? picked.point : null);
  }, [picked, base]);

  function onPointerDown(event: PointerEvent<SVGSVGElement>) {
    // A pin is a link: pressing it opens its forecast, never a lookup.
    if ((event.target as Element).closest("a") || event.button !== 0) return;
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
    const rect = event.currentTarget.getBoundingClientRect();
    const scale = d.view.width / (rect.width || 1);
    setView(pan(d.view, -(to.x - d.from.x) * scale, -(to.y - d.from.y) * scale));
  }

  function onPointerUp(event: PointerEvent<SVGSVGElement>) {
    const d = drag.current;
    drag.current = null;
    if (!d || d.id !== event.pointerId || d.moved) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const left = view.x - view.width / 2;
    const top = view.y - (view.width * ASPECT) / 2;
    const at = {
      x: left + ((event.clientX - rect.left) / (rect.width || 1)) * view.width,
      y: top + ((event.clientY - rect.top) / (rect.height || 1)) * view.width * ASPECT,
    };
    // Off the edge of the world there is no place: no pin, no card, no lookup.
    if (!onWorld(at)) return;
    pick(unproject(at));
  }

  function onKeyDown(event: KeyboardEvent<SVGSVGElement>) {
    // Keys on a focused pin are the link's own: Enter opens its forecast, never a lookup.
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

  const r = view.width * PIN;
  const here = picked ? project(picked.point) : null;
  return (
    <section className="areas-map" aria-labelledby="areas-map-heading">
      <h2 id="areas-map-heading" className="visually-hidden">
        Map
      </h2>
      <div className="map-frame" data-base={base}>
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
          {pins.map((pin) => {
            const at = project(pin);
            return (
              <a key={pin.id} href={pin.href} aria-label={`${pin.name}: open its forecast`}>
                <circle className="map-pin" cx={at3(at.x)} cy={at3(at.y)} r={at3(r)} />
                <title>{pin.name}</title>
              </a>
            );
          })}
          {here ? (
            <circle className="map-pin map-pin-new" cx={at3(here.x)} cy={at3(here.y)} r={at3(r)} />
          ) : null}
        </svg>
        <div className="map-zoom">
          <button
            type="button"
            className="button-quiet"
            aria-label="Zoom in"
            onClick={() => (baseMap.current ? baseMap.current.zoomIn() : setView(zoom(view, 2)))}
          >
            +
          </button>
          <button
            type="button"
            className="button-quiet"
            aria-label="Zoom out"
            onClick={() => (baseMap.current ? baseMap.current.zoomOut() : setView(zoom(view, 0.5)))}
          >
            −
          </button>
        </div>
      </div>
      <p id="areas-map-help" className="map-note quiet">
        Select a place on the map to see its avalanche zone and danger. Drag to move the map.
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
