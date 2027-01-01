"use client";
// The map the Areas page (areas-map-view.tsx, and official-picker.tsx with no areas) and the area page's
// Maps view (forecast/maps-view.tsx, MEDI-811) share: each avalanche zone filled with today's danger colour,
// the caller's pins, and a five-level key under it. A press on a pin does what the caller says, or
// opens the place's card when the pin carries its facts. A click or tap away from a pin drops a
// temporary pin and opens a card with the place name and elevation (one lookup through a server
// action), the zone and danger (from the zones already loaded), and Open forecast and Save.
// Dragging pans and the buttons zoom; neither asks for anything. The browser never calls the API
// (ADR-0032). Rules and projection live in areas-map.ts.
import "maplibre-gl/dist/maplibre-gl.css";
import {
  Fragment,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type ReactNode,
} from "react";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { spokenLengths } from "../../lib/units";
import { dateWords } from "../forecast/avalanche-forecast";
import { pointHref } from "../search/places";
import type { SharedPlace } from "./add-place";
import { areaCoordinates, placeAreaName } from "./areas";
import {
  DANGER_LEVELS,
  LABEL,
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
  touchedPin,
  unitsPerPixel,
  unproject,
  viewBounds,
  viewBox,
  zonePath,
  zoneLine,
  zoom,
  type MapPoint,
  type MapView,
  type MapZone,
  type PlaceLookupResult,
  type ZonesResult,
} from "./areas-map";
import type { AreaInView } from "./avalanche-layer";
import type { AvalancheMarks } from "./avalanche-layer-style";
import { keepBaseMap } from "./base-map";
import { onPhone } from "./phone-view";
import { SaveButton, type SaveAction } from "./save-button";
import {
  BASE_MAP_UNAVAILABLE,
  TERRAIN_ATTRIBUTION_URL,
  isOfficial,
  type SnowPictures,
  type ZoneMapPin,
} from "./map-style";

export type Lookup = (latitude: number, longitude: number) => Promise<PlaceLookupResult>;

/** A plain-map pin's radius in pixels; the chosen area's is larger, as on the base map. */
const PIN_RADIUS = 6;
const CHOSEN_RADIUS = 8;
const PLACE_RADIUS = 4;
const OFFICIAL_RADIUS = 3;
/** A station's square, from its middle to its side. */
const STATION_HALF = 6;
/** How near the screen the frame gets before a `lazy` map loads its script. */
const LAZY_MARGIN = "300px";
/** The frame's size before the browser has measured it: globals.css's size above 1000 px. */
const FIRST_FRAME = { width: 420, height: 420 };
/** One empty list for every render, so the base map isn't given its zones again. */
const NO_ZONES: readonly MapZone[] = [];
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
  // In the evening a zone can be filled with tomorrow's rating, so the credit can't say "Today's".
  const later = zones.zones.some((z) => z.ratingDate);
  return (
    <>
      <DangerKey />
      {credited.length > 0 ? (
        <p className="map-note quiet">
          {later ? "Avalanche danger from " : "Today's avalanche danger from "}
          {credited.map((s, i) => (
            <span key={s.url}>
              {i > 0 ? " and " : null}
              <a href={s.url}>{s.name}</a>
            </span>
          ))}
          .{later ? " Some zones show a later day's: select one to see which." : null}
          {zones.sources.some((s) => s.status === "stale")
            ? " Some zones are from an older copy."
            : null}
        </p>
      ) : null}
    </>
  );
}

export type CardLookup = { status: "loading" } | { status: "done"; result: PlaceLookupResult };

/** The card for a clicked point: place, elevation, zone and danger, then Open forecast and Save. */
export function PlaceCard({
  point,
  lookup,
  zones,
  save,
  savedAs = null,
  official,
  more,
  onClose,
}: {
  point: Coordinates;
  lookup: CardLookup;
  zones: ZonesResult;
  save: SaveAction;
  /** The name of the user's area already at the point: it shows in place of Save. */
  savedAs?: string | null;
  /** The official place the card is for, when its dot was pressed: Open forecast and Save keep it. */
  official?: SharedPlace | undefined;
  /** What else the caller knows of the point, after its elevation. */
  more?: ReactNode;
  onClose?: () => void;
}) {
  const place = lookup.status === "done" && lookup.result.ok ? lookup.result.place : null;
  const failure = lookup.status === "done" && !lookup.result.ok ? lookup.result : null;
  const zone = zoneLine(zones, point);
  const text = { latitude: String(point.latitude), longitude: String(point.longitude) };
  const units = useUnits();
  const elevation = place ? elevationText(place, units) : null;
  return (
    <section className="map-card" aria-label="Selected place" aria-live="polite">
      <p className="map-card-name">
        {lookup.status === "loading"
          ? "Looking up this place…"
          : place?.name || areaCoordinates(point)}
      </p>
      {elevation ? (
        <p className="quiet">
          <Measure text={elevation} />
        </p>
      ) : null}
      {failure ? <p>{lookupFailureText(failure)}</p> : null}
      {more}
      {zone.zone ? <p>Zone: {zone.zone}</p> : null}
      {zone.danger !== null ? (
        <p>
          <span className={`glance-swatch danger-swatch-${zone.danger}`} aria-hidden="true" />
          Danger {zone.laterDay ?? "today"}: {dangerLabel(zone.danger)}
        </p>
      ) : zone.note ? (
        <p className="quiet">{zone.zone ? `Danger today: ${zone.note}` : zone.note}</p>
      ) : null}
      <div className="map-card-actions">
        {failure?.failure === "not_covered" ? null : (
          <>
            <a className="map-open" href={pointHref(point, official?.name)}>
              Open forecast
            </a>
            {savedAs !== null ? (
              <p className="quiet">Saved as {savedAs}.</p>
            ) : lookup.status === "done" ? (
              <SaveButton
                action={save}
                fields={{ name: placeAreaName(place?.name ?? "", point), ...text }}
                picked={official !== undefined}
                official={official}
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

/** A pin on the plain map, a button when a press on it does something, with its label when it has room. */
function PlainPin({
  pin,
  scale,
  labelTop,
  onChoose,
}: {
  pin: ZoneMapPin;
  /** World units per pixel, so pins and labels keep their size as the map zooms. */
  scale: number;
  /** How far the label's top is from the pin, in pixels; undefined when it has no room. */
  labelTop: number | undefined;
  /** A click or a tap, with where it landed, or a key without. */
  onChoose: (event?: MouseEvent) => void;
}) {
  const at = project(pin);
  const press = pin.does
    ? {
        role: "button",
        tabIndex: pin.listed ? -1 : 0,
        "aria-pressed": pin.chosen === true,
        "aria-label": `${spokenLengths(pin.about)}: ${pin.does}`,
        onClick: onChoose,
        onKeyDown: (event: KeyboardEvent) => {
          if (event.key !== "Enter" && event.key !== " ") return;
          event.preventDefault();
          onChoose();
        },
      }
    : { role: "img", "aria-label": spokenLengths(pin.about) };
  const half = STATION_HALF * scale;
  const drawn =
    pin.mark === "place"
      ? { radius: PLACE_RADIUS, look: "map-pin map-pin-place" }
      : isOfficial(pin)
        ? { radius: OFFICIAL_RADIUS, look: "map-pin map-pin-place map-pin-official" }
        : { radius: pin.chosen === true ? CHOSEN_RADIUS : PIN_RADIUS, look: "map-pin" };
  return (
    <g className={pin.chosen ? "map-area map-area-chosen" : "map-area"} {...press}>
      <title>{pin.about}</title>
      {pin.mark === "station" ? (
        <rect
          className="map-pin"
          x={at3(at.x - half)}
          y={at3(at.y - half)}
          width={at3(half * 2)}
          height={at3(half * 2)}
        />
      ) : (
        <circle
          className={drawn.look}
          cx={at3(at.x)}
          cy={at3(at.y)}
          r={at3(drawn.radius * scale)}
        />
      )}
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

/**
 * What a caller draws on the map and stands round it: the Areas map's Avalanches layer (MEDI-695,
 * avalanche-layer-view.tsx), or the Maps view's snow, stations and avalanches (MEDI-811, MEDI-812,
 * forecast/maps-view.tsx).
 */
export interface MapLayer {
  /** Its switch and what stands beside it, over the map. */
  controls: ReactNode;
  /** The card for a pressed avalanche, in the place of any other card. */
  card: ReactNode;
  /** The key right under the map, in the place of the zones' own key and credits. */
  key?: ReactNode;
  /** What it found, its key and its filters, right under the map; null while it is off. */
  panel: ReactNode;
  /** The pattern of what is in view, after the map's own key and credits. */
  pattern: ReactNode;
  marks?: AvalancheMarks | null;
  onAvalanche?: (id: string) => void;
  /** Null while the base map moves, and what it shows once it has stopped. */
  onArea?: (area: AreaInView | null) => void;
  /** The snow pictures to draw, or null for none. A new object draws them afresh. */
  snow?: SnowPictures | null;
  /** One of the snow pictures didn't load, so the map has a hole that isn't bare ground. */
  onSnowFailed?: () => void;
  /** The zones aren't drawn; a place's card still says its zone and danger. */
  hideZones?: boolean;
  /** More on the card of a place that was pressed. */
  aboutPlace?: (point: Coordinates) => ReactNode;
  /** The base map can't be drawn, so neither can the layer. */
  onNoBaseMap: () => void;
  /** Closes what the layer has open over the page, for a press that puts something else there. */
  close: () => void;
  /** The Escape key: closes the card, else the filters, and gives the focus back; false when neither was open. */
  escape: () => boolean;
}

type Drag = {
  id: number;
  /** A finger's press, not a mouse's. */
  touch: boolean;
  from: { x: number; y: number };
  view: MapView;
  moved: boolean;
};

/** The map, its zoom buttons, the card for a clicked point, and the key. */
export function ZoneMap({
  id,
  heading,
  shows,
  help,
  status,
  pins,
  zones,
  first,
  centreOn = null,
  lazy = false,
  onPin,
  pinCard,
  oneCard = false,
  pageScrolls = false,
  minZoom,
  savedAs,
  lookup,
  save,
  layer,
}: {
  /** The section's id; its heading and help take theirs from it. */
  id: string;
  /** The section's heading, with the id `<id>-heading`. */
  heading: ReactNode;
  /** What is on the map, for its name: "your areas and avalanche zones". */
  shows: string;
  help: ReactNode;
  /** What a screen reader hears when it changes, such as which area is marked. */
  status?: string | null;
  pins: readonly ZoneMapPin[];
  zones: ZonesResult;
  /** The first view; without it, every pin but the official places, with room round them. */
  first?: MapView | undefined;
  /** Moves the map to put a point in the middle, at the same zoom: once for each new object. */
  centreOn?: Coordinates | null;
  /** Loads the base map's script only once the map nears the screen. */
  lazy?: boolean;
  /** A press on a pin with no `facts`. */
  onPin: (id: string) => void;
  /**
   * The caller's card for its chosen pin, under the map while no place's card is. With it, a press
   * on a caller's pin or a new `centreOn` on a phone closes a place's card, so one card shows
   * (MEDI-649).
   */
  pinCard?: ReactNode;
  /** One card shows at every width, not only on a phone: a press on a pin closes a place's card. */
  oneCard?: boolean;
  /**
   * One finger, or the mouse wheel, scrolls the page past the map; two fingers, or the wheel with Ctrl,
   * move it (MEDI-811). For a map as tall as most of a phone.
   */
  pageScrolls?: boolean;
  /** The farthest the base map zooms out. */
  minZoom?: number;
  /** The name of the user's area at a point, or null, for the card's Save. */
  savedAs?: (point: Coordinates) => string | null;
  /**
   * The lookup and save of a pressed place. Without the two, only the pins can be pressed (MEDI-845).
   */
  lookup?: Lookup;
  save?: SaveAction;
  layer?: MapLayer;
}) {
  const [view, setView] = useState<MapView>(
    () => first ?? initialView(pins.filter((pin) => !isOfficial(pin))),
  );
  const [picked, setPicked] = useState<{
    point: Coordinates;
    seq: number;
    official?: SharedPlace | undefined;
  } | null>(null);
  const [lookedUp, setCard] = useState<CardLookup>({ status: "loading" });
  const drag = useRef<Drag | null>(null);
  const plainMap = useRef<SVGSVGElement | null>(null);
  /** Whether the last press on the plain map was a finger's tap: not a mouse's, and not a pan. */
  const byTap = useRef(false);
  const seq = useRef(0);
  // The base map (MEDI-516) draws over the plain map once it has loaded. Until then, and whenever
  // it can't load, the plain map below is the map.
  const [base, setBase] = useState<"pending" | "ready" | "failed">("pending");
  const baseContainer = useRef<HTMLDivElement | null>(null);
  const pressRef = useRef<{
    pick: (point: Coordinates) => void;
    pin: (id: string) => void;
    layer: MapLayer | undefined;
  }>({
    pick: () => {},
    pin: () => {},
    layer: undefined,
  });
  const frameBox = useRef<HTMLDivElement | null>(null);
  const [frame, setFrame] = useState(FIRST_FRAME);
  const chosen = pins.find((pin) => pin.chosen);
  const paths = useMemo(
    () =>
      zones.ok
        ? zones.zones.map((z) => ({
            key: z.id + z.center,
            d: zonePath(z),
            danger: z.danger,
            title: `${z.zone}, ${z.center}: ${z.danger === null ? "No rating" : dangerLabel(z.danger)}${z.ratingDate ? `, ${dateWords(z.ratingDate)}` : ""}`,
          }))
        : [],
    [zones],
  );

  /** Drops the temporary pin and makes this click's one lookup. A later click wins. */
  function pick(point: Coordinates) {
    if (!lookup) return;
    layer?.close();
    const mine = ++seq.current;
    setPicked({ point, seq: mine });
    setCard({ status: "loading" });
    lookup(point.latitude, point.longitude)
      .catch((): PlaceLookupResult => ({ ok: false, failure: "unavailable" }))
      .then((result) => {
        if (seq.current === mine) setCard({ status: "done", result });
      });
  }

  /** A press on a pin: its own card from the facts it carries, or whatever the caller does. */
  function press(pinId: string) {
    const pin = pins.find((p) => p.id === pinId);
    if (!pin?.does) return;
    layer?.close();
    if (!pin.facts) {
      if (oneCard || (pinCard !== undefined && onPhone())) close();
      return onPin(pin.id);
    }
    const { latitude, longitude, facts, official } = pin;
    setPicked({ point: { latitude, longitude }, seq: ++seq.current, official });
    setCard({ status: "done", result: { ok: true, place: facts } });
  }

  function close() {
    seq.current++;
    setPicked(null);
  }

  pressRef.current = { pick, pin: press, layer };
  // One base map for the life of this component: started once, then handed each new set of zones
  // and pins (the page reloads its list after a save) and the picked point.
  const [keeper] = useState(() =>
    keepBaseMap({
      onState: (state) => {
        setBase(state);
        if (state === "failed") pressRef.current.layer?.onNoBaseMap();
      },
    }),
  );
  const hideZones = layer?.hideZones === true;
  useEffect(() => {
    keeper.setAreas(zones.ok && !hideZones ? zones.zones : NO_ZONES, pins);
  }, [keeper, pins, zones, hideZones]);
  useEffect(() => {
    if (!centreOn) return;
    // A phone shows one card: an area chosen off the map takes a clicked place's card's place.
    if (pinCard !== undefined && onPhone()) {
      close();
      layer?.close();
    }
    keeper.centre(centreOn);
    setView((before) => ({ ...before, ...project(centreOn) }));
  }, [keeper, centreOn]);
  useEffect(() => {
    keeper.setPicked(picked ? picked.point : null);
  }, [keeper, picked]);
  const marks = layer?.marks ?? null;
  useEffect(() => {
    keeper.setAvalanches(marks);
  }, [keeper, marks]);
  const snow = layer?.snow ?? null;
  useEffect(() => {
    keeper.setSnow(snow);
  }, [keeper, snow]);
  useEffect(() => {
    const container = baseContainer.current;
    if (!container) return;
    const start = () =>
      keeper.attach(container, {
        bounds: first ? viewBounds(first) : undefined,
        pageScrolls,
        minZoom,
        onPick: (point) => pressRef.current.pick(point),
        onPin: (pinId) => pressRef.current.pin(pinId),
        onSnowFailed: () => pressRef.current.layer?.onSnowFailed?.(),
        ...(layer?.onArea
          ? {
              onAvalanche: (id: string) => {
                close();
                pressRef.current.layer?.onAvalanche?.(id);
              },
              onArea: (area: AreaInView | null) => pressRef.current.layer?.onArea?.(area),
            }
          : {}),
      });
    if (!lazy || typeof IntersectionObserver === "undefined") {
      start();
      return () => keeper.detach();
    }
    const watcher = new IntersectionObserver(
      (entries) => {
        if (!entries.some((entry) => entry.isIntersecting)) return;
        watcher.disconnect();
        start();
      },
      { rootMargin: LAZY_MARGIN },
    );
    watcher.observe(container);
    return () => {
      watcher.disconnect();
      keeper.detach();
    };
  }, [keeper, lazy]);
  useEffect(() => {
    const box = frameBox.current;
    if (!box) return;
    const watcher = new ResizeObserver(() =>
      setFrame({ width: box.clientWidth, height: box.clientHeight }),
    );
    watcher.observe(box);
    return () => watcher.disconnect();
  }, []);

  /** The pin near a finger's tap on the plain map, on it or not; undefined for a mouse or a key. */
  function nearTap(event?: MouseEvent): ZoneMapPin | undefined {
    if (!event || !byTap.current || !plainMap.current) return undefined;
    const box = plainMap.current.getBoundingClientRect();
    const units = unitsPerPixel(view, box);
    const inPixels = ({ x, y }: MapPoint) => ({ x: x / units, y: y / units });
    return touchedPin(
      pins
        .filter((pin) => pin.does)
        .map((pin) => ({ pin, mark: pin.mark ?? "area", ...inPixels(project(pin)) })),
      inPixels(pointAt(view, box, { x: event.clientX, y: event.clientY })),
    )?.pin;
  }

  function onPointerDown(event: PointerEvent<SVGSVGElement>) {
    byTap.current = event.pointerType === "touch";
    // A pin has its own press, never a lookup.
    if ((event.target as Element).closest(".map-area") || event.button !== 0) return;
    event.currentTarget.setPointerCapture?.(event.pointerId);
    drag.current = {
      id: event.pointerId,
      touch: event.pointerType === "touch",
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
    byTap.current = false;
    // The browser scrolls the page with this finger.
    if (pageScrolls && d.touch) return;
    const scale = unitsPerPixel(d.view, event.currentTarget.getBoundingClientRect());
    setView(pan(d.view, -(to.x - d.from.x) * scale, -(to.y - d.from.y) * scale));
  }

  function onPointerUp(event: PointerEvent<SVGSVGElement>) {
    const d = drag.current;
    drag.current = null;
    if (!d || d.id !== event.pointerId || d.moved) return;
    // onClick presses the pin, once the tap is over: its press can scroll the page, and a click
    // still to come would land on whatever is then under the finger.
    if (nearTap(event)) return;
    const at = pointAt(view, event.currentTarget.getBoundingClientRect(), {
      x: event.clientX,
      y: event.clientY,
    });
    // Off the edge of the world there is no place: no pin, no card, no lookup.
    if (!onWorld(at)) return;
    pick(unproject(at));
  }

  function onClick(event: MouseEvent) {
    const near = nearTap(event);
    if (near) press(near.id);
  }

  function onKeyDown(event: KeyboardEvent<SVGSVGElement>) {
    // Keys on a focused pin are its own, never a lookup.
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
    }
  }

  /** Escape closes the card from anywhere in the section: either map, the zoom buttons, the card. */
  function onEscape(event: KeyboardEvent) {
    if (event.key !== "Escape") return;
    // The card's Save sheet closes with the key itself, and the card stays.
    if ((event.target as Element).closest("dialog")) return;
    if (!layer?.escape()) {
      if (!picked) return;
      close();
    }
    // The key is used, so it doesn't also release the forecast charts' pinned time.
    event.preventDefault();
  }

  const scale = unitsPerPixel(view, frame);
  const here = picked ? project(picked.point) : null;
  // The chosen area's label is placed first and always shows. Official places have none.
  const named = pins.filter((pin) => pin !== chosen && !isOfficial(pin));
  const labelTops = placeLabels(
    (chosen ? [chosen, ...named] : named).map((pin) => {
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
  // One card at a time: a pressed avalanche's, a clicked place's or the caller's. It stands right under
  // the map while the layer is on, and after the map's notes while it is off. The key lets React move it
  // between the two rather than make it again, so a saved place doesn't offer Save again.
  const card = (
    <Fragment key="card">
      {layer?.card ? (
        layer.card
      ) : picked && save ? (
        <PlaceCard
          key={picked.seq}
          point={picked.point}
          lookup={lookedUp}
          zones={zones}
          save={save}
          savedAs={savedAs?.(picked.point) ?? null}
          official={picked.official}
          more={layer?.aboutPlace?.(picked.point)}
          onClose={close}
        />
      ) : (
        pinCard
      )}
    </Fragment>
  );
  return (
    <section id={id} className="areas-map" aria-labelledby={`${id}-heading`} onKeyDown={onEscape}>
      {heading}
      {layer?.controls}
      <div
        ref={frameBox}
        className={pageScrolls ? "map-frame map-frame-scrolls" : "map-frame"}
        data-base={base}
      >
        <div
          className="base-map"
          aria-hidden={base === "ready" ? undefined : true}
          inert={base !== "ready"}
        >
          {/* The map library styles its own container, so it gets one of its own. */}
          <div
            ref={baseContainer}
            role="application"
            aria-label={`Map of ${shows}, with towns, roads and terrain`}
            aria-describedby={`${id}-help`}
          />
        </div>
        <svg
          ref={plainMap}
          viewBox={viewBox(view)}
          role="application"
          aria-label={`Map of ${shows}`}
          aria-describedby={`${id}-help`}
          tabIndex={0}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={() => (drag.current = null)}
          onClick={onClick}
          onKeyDown={onKeyDown}
        >
          <g className="map-zones">
            {(hideZones ? [] : paths).map((p) => (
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
          {pins.map((pin) => (
            <PlainPin
              key={pin.id}
              pin={pin}
              scale={scale}
              labelTop={labelTops.get(pin.id)}
              onChoose={(event) => {
                // A tap near a pin is the map's own (onClick): the nearest pin gets it.
                if (!nearTap(event)) press(pin.id);
              }}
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
      {layer?.key}
      {layer?.panel ? card : null}
      {layer?.panel}
      <p id={`${id}-help`} className="map-note quiet">
        {help}
      </p>
      <p className="visually-hidden" role="status">
        {status}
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
      {layer?.panel ? null : card}
      {layer?.key === undefined ? <ZonesNote zones={zones} /> : null}
      {layer?.pattern}
    </section>
  );
}
