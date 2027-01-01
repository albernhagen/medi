"use client";
// The area page's Maps view in the browser (MEDI-811, docs/features/area-maps.md): the choice of background
// and what shows on it, NOAA's snow and the stations on the shared map (areas/zone-map.tsx), the key, the
// cards and where it all comes from. It asks Medi's own routes for NOAA's snow at the area's point and for
// the stations once each time the page's data loads, and for NOAA's snow at each place pressed. The reported
// avalanches (MEDI-812) are the Areas map's layer (areas/avalanche-layer-view.tsx), which asks where the map
// stops, and again there when the page's data loads. The field reports (MEDI-813) come in its answer. The rules
// and sentences are in maps.ts.
import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import { useUnits } from "../../components/account-units";
import { Cell, Measure } from "../../components/measure";
import type { Coordinates } from "../../lib/coordinates";
import { snowPointFromBrowser, stationsFromBrowser } from "../../lib/maps-client";
import type { UnitSystem } from "../../lib/units";
import { savedAt, type ApiArea } from "../areas/areas";
import { viewAcross, type ZonesResult } from "../areas/areas-map";
import { NEAR_RANGES } from "../areas/avalanche-layer";
import { AvalancheList, ReportedTo, useAvalanches } from "../areas/avalanche-layer-view";
import { ReportList } from "../areas/field-reports-view";
import { SNOW_MAP_MIN_ZOOM } from "../areas/map-style";
import type { SaveAction } from "../areas/save-button";
import { PlaceCard, ZoneMap, ZonesNote, type Lookup, type MapLayer } from "../areas/zone-map";
import { forecastPath, signInPath } from "../sign-in/session";
import { forecastHref } from "./area-view";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import {
  AREA_PIN,
  BACKGROUND_LABELS,
  BACKGROUNDS,
  choiceParams,
  estimateText,
  failedText,
  hasNoSnowData,
  keySteps,
  keyUnit,
  MAP_MILES,
  mapPins,
  mapRange,
  measuredBesideText,
  noColourText,
  noSnowDataText,
  SNOW_FAILED,
  SNOW_GAPS,
  SNOW_LOADING,
  SNOW_NEEDS_BASE_MAP,
  stationFacts,
  stationOfPin,
  STATIONS_FAILED,
  stationsNote,
  SWITCHES,
  tilesAddress,
  type Background,
  type MapChoices,
  type MapStation,
  type MapStationsResult,
  type SnowLayer,
  type SnowPointResult,
} from "./maps";
import { nearbyStationName, PLACES_FAILED, type NearbyPlacesResult } from "./nearby";
import { PlacesCredit } from "./places-credit";
import type { SourceLink } from "./sources";

const browserFetch = (input: string, init?: RequestInit) => fetch(input, init);

/** Puts the choices in the address, with no request and no new entry in the history. */
function rememberChoices(choices: MapChoices): void {
  const { search, hash } = window.location;
  try {
    window.history.replaceState(null, "", forecastHref(search, choiceParams(choices)) + hash);
  } catch {
    // Safari refuses too many changes in a short time: the choice just isn't in the address.
  }
}

/**
 * One of Medi's answers about a point, asked for again when `again` changes; the last one stays until the
 * next is in. Null while the first is on its way. A session that ended goes to sign in.
 */
function usePointAnswer<T extends { ok: boolean }>(
  ask: (point: Coordinates, signal: AbortSignal) => Promise<T | { ok: false } | "signed_out">,
  point: Coordinates,
  again: string,
): T | { ok: false } | null {
  const [answer, setAnswer] = useState<T | { ok: false } | null>(null);
  const { latitude, longitude } = point;
  useEffect(() => {
    const stop = new AbortController();
    void ask({ latitude, longitude }, stop.signal).then((result) => {
      if (stop.signal.aborted) return;
      if (result !== "signed_out") return setAnswer(result);
      const text = { latitude: String(latitude), longitude: String(longitude) };
      window.location.assign(signInPath(forecastPath(text)));
    });
    return () => stop.abort();
  }, [ask, latitude, longitude, again]);
  return answer;
}

const askSnow = (point: Coordinates, signal: AbortSignal) =>
  snowPointFromBrowser(browserFetch, point, signal);
const askStations = (point: Coordinates, signal: AbortSignal) =>
  stationsFromBrowser(browserFetch, point, signal);

/** NOAA's snow in a place's card. */
function Estimate({ result, system }: { result: SnowPointResult | null; system: UnitSystem }) {
  if (!result) return <p className="quiet">Loading NOAA&apos;s snow here.</p>;
  if (!result.ok) return <p>{failedText(result, "NOAA's snow here didn't load.")}</p>;
  return (
    <p>
      <Measure text={estimateText(result.point, system)} />
    </p>
  );
}

/** The same for a pressed place, which asks when its card opens. */
function EstimateAt({ point, system }: { point: Coordinates; system: UnitSystem }) {
  return <Estimate result={usePointAnswer<SnowPointResult>(askSnow, point, "")} system={system} />;
}

function StationCard({
  station,
  system,
  onClose,
}: {
  station: MapStation;
  system: UnitSystem;
  onClose: () => void;
}) {
  const card = useRef<HTMLElement | null>(null);
  useEffect(() => {
    // In braces: newer browsers answer with a promise, which React would take for the effect's clean-up.
    card.current?.scrollIntoView({ block: "nearest" });
    // Opened from the list below it, the card takes the focus, so the next Tab is on its link.
    if (document.activeElement?.closest(".maps-stations")) card.current?.focus();
  }, [station.id]);
  return (
    <section
      ref={card}
      tabIndex={-1}
      className="map-card station-card"
      aria-label="Selected station"
      aria-live="polite"
    >
      <p className="map-card-name">{nearbyStationName(station)}</p>
      <dl>
        {stationFacts(station, system).map(({ name, value }) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>
              <Cell text={value} />
            </dd>
          </div>
        ))}
      </dl>
      <div className="map-card-actions">
        <a className="map-open" href={station.url} rel="noreferrer">
          Station page
        </a>
        <button type="button" className="button-quiet" onClick={onClose}>
          Close
        </button>
      </div>
    </section>
  );
}

function Controls({
  choices,
  background,
  snowOff,
  choose,
}: {
  choices: MapChoices;
  /** The one on the map, which isn't the chosen one while the snow is off. */
  background: Background;
  snowOff: string | null;
  choose: (choices: MapChoices) => void;
}) {
  const id = useId();
  return (
    <div className="maps-controls">
      <fieldset>
        <legend>Background</legend>
        <div className="maps-backgrounds">
          {BACKGROUNDS.map((one) => (
            <label key={one}>
              <input
                type="radio"
                name={`${id}-background`}
                checked={one === background}
                disabled={snowOff !== null && one !== "danger"}
                aria-describedby={snowOff !== null && one !== "danger" ? `${id}-off` : undefined}
                onChange={() => choose({ ...choices, background: one })}
              />
              <span>{BACKGROUND_LABELS[one]}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <fieldset>
        <legend>Show</legend>
        <div className="maps-switches">
          {SWITCHES.map(({ name, label }) => (
            <label key={name}>
              <input
                type="checkbox"
                checked={choices.shown[name]}
                onChange={(event) =>
                  choose({
                    ...choices,
                    shown: { ...choices.shown, [name]: event.target.checked },
                  })
                }
              />
              {label}
            </label>
          ))}
          {choices.shown.avalanches || choices.shown.reports ? (
            <select
              className="avalanche-select maps-range"
              aria-label="Time range"
              value={choices.range}
              onChange={(event) => choose({ ...choices, range: mapRange(event.target.value) })}
            >
              {NEAR_RANGES.map(([value, words]) => (
                <option key={value} value={value}>
                  {words}
                </option>
              ))}
            </select>
          ) : null}
        </div>
      </fieldset>
      <p id={`${id}-off`} className="map-note maps-off" role="status">
        {snowOff}
      </p>
    </div>
  );
}

/** The snow's colours as one row, each with the number it starts at, as the map draws them. */
function SnowKey({ layer, system }: { layer: SnowLayer; system: UnitSystem }) {
  const unit = keyUnit(layer, system);
  return (
    <div className="snow-key">
      <p className="map-note" aria-hidden="true">
        {BACKGROUND_LABELS[layer]}, {unit}. Each colour starts at the number under it.
      </p>
      <ul aria-label={`${BACKGROUND_LABELS[layer]} key, in ${unit}`}>
        {keySteps(layer, system).map(({ colour, from, words }) => (
          <li key={colour}>
            <span className="snow-key-colour" aria-hidden="true">
              <span style={{ background: colour }} />
            </span>
            <span aria-hidden="true">{from}</span>
            <span className="visually-hidden">{words}</span>
          </li>
        ))}
      </ul>
      <p className="map-note quiet">{noColourText(layer, system)}</p>
    </div>
  );
}

/** Every square as a button: on the map they are drawn, so this is the way in from a keyboard. */
function StationList({
  stations,
  system,
  onOpen,
}: {
  stations: readonly MapStation[];
  system: UnitSystem;
  onOpen: (id: string) => void;
}) {
  return (
    <details className="maps-stations">
      <summary>List of these stations ({stations.length})</summary>
      <ul>
        {stations.map((station) => (
          <li key={station.id}>
            <button type="button" onClick={() => onOpen(station.id)}>
              {nearbyStationName(station)}
              <span className="quiet">
                {" "}
                <Cell text={stationFacts(station, system)[0]!.value} />
              </span>
            </button>
          </li>
        ))}
      </ul>
    </details>
  );
}

export function MapsView({
  point,
  name,
  elevationFeet,
  zone,
  zones,
  areas,
  otherMaps,
  reports,
  areasMapHref,
  first,
  loadedAt,
  lookup,
  loadPlaces,
  save,
}: {
  point: Coordinates;
  /** The name the page is headed with. */
  name: string;
  elevationFeet: number | null;
  /** The area's time zone, for the analysis's time. */
  zone: string;
  zones: ZonesResult;
  areas: readonly ApiArea[];
  otherMaps: readonly SourceLink[];
  /** Where else the avalanches and field reports are listed, for those Medi doesn't have. */
  reports: { text: string; url: string };
  /** The Areas map on this point with its Avalanches on: the filters and older seasons are there. */
  areasMapHref: string;
  /** The choices in the address when the page loaded. */
  first: MapChoices;
  /** When the server made the page: a new one means its data was loaded again (MEDI-647). */
  loadedAt: string;
  lookup: Lookup;
  loadPlaces: () => Promise<NearbyPlacesResult>;
  save: SaveAction;
}) {
  const system = useUnits();
  const [choices, setChoices] = useState(first);
  const [tries, setTries] = useState(0);
  const [noBaseMap, setNoBaseMap] = useState(false);
  /** The pictures one of which didn't load. */
  const [broken, setBroken] = useState<object | null>(null);
  const [stationId, setStationId] = useState<string | null>(null);
  const [places, setPlaces] = useState<NearbyPlacesResult | null>(null);
  const avalanches = useAvalanches({
    on: choices.shown.avalanches,
    reports: choices.shown.reports,
    area: { ...point, name },
    range: choices.range,
    signInTo: forecastPath({
      latitude: String(point.latitude),
      longitude: String(point.longitude),
    }),
    // The dots stand on the snow's colours.
    ringed: true,
    loadedAt,
  });
  const here = usePointAnswer<SnowPointResult>(askSnow, point, `${loadedAt} ${tries}`);
  const around = usePointAnswer<MapStationsResult>(askStations, point, `${loadedAt} ${tries}`);

  const choose = (next: MapChoices) => {
    setChoices(next);
    rememberChoices(next);
    if (!next.shown.stations) setStationId(null);
    if (next.shown.avalanches !== choices.shown.avalanches) avalanches.forget();
  };
  const { shown } = choices;
  const wantsPlaces = shown.places && !places?.ok;
  useEffect(() => {
    if (!wantsPlaces) return;
    let current = true;
    setPlaces(null);
    loadPlaces()
      .catch((): NearbyPlacesResult => ({ ok: false }))
      .then((result) => {
        if (current) setPlaces(result);
      });
    return () => {
      current = false;
    };
    // A failed answer is asked for again when the switch is turned off and on, or with Try again.
  }, [shown.places, tries]);

  const analysis = here?.ok ? here.point : null;
  const noData = analysis !== null && hasNoSnowData(analysis);
  const snowOff = noData ? noSnowDataText(point) : noBaseMap ? SNOW_NEEDS_BASE_MAP : null;
  const background = snowOff ? "danger" : choices.background;
  const layer = background === "danger" ? null : background;
  const validAt = analysis && layer ? analysis[`${layer}ValidAt`] : null;
  // Drawn once NOAA has answered for the area's point: until then a map with no colour would look like
  // bare ground. A new object draws the pictures again, so a picture that failed is asked for again.
  const snow = useMemo(
    () =>
      layer && validAt ? { tiles: tilesAddress(window.location.origin, layer, validAt) } : null,
    [layer, validAt, tries],
  );
  const gaps = snow !== null && broken === snow;

  const stations = useMemo(
    () => (shown.stations && around?.ok ? around.stations : []),
    [shown.stations, around],
  );
  const near = useMemo(() => (shown.places && places?.ok ? places.places : []), [shown, places]);
  const station = stations.find((one) => one.id === stationId) ?? null;
  const pins = useMemo(
    () =>
      mapPins({
        point,
        name,
        stations,
        places: near,
        areas,
        chosenStation: station?.id ?? null,
        system,
      }),
    [point, name, stations, near, areas, station, system],
  );
  const [view] = useState(() => viewAcross(point, MAP_MILES));
  // One card at a time: a station's and an avalanche's or field report's each close the other.
  const openStation = useCallback(
    (id: string) => {
      avalanches.dismiss();
      setStationId(id);
    },
    [avalanches.dismiss],
  );
  const openAvalanche = useCallback(
    (id: string) => {
      setStationId(null);
      avalanches.open(id);
    },
    [avalanches.open],
  );

  const beside = around?.ok ? measuredBesideText(around.stations, system) : null;
  const stationsSay =
    around === null
      ? "Loading the snow stations."
      : around.ok
        ? stationsNote(around, system)
        : failedText(around, STATIONS_FAILED);
  const placesSay =
    places === null
      ? "Loading the nearby places."
      : places.ok
        ? null
        : failedText(places, PLACES_FAILED);
  const failed =
    (here !== null && !here.ok) ||
    gaps ||
    (shown.stations && around !== null && !around.ok) ||
    (shown.places && places !== null && !places.ok);
  const snowSays = !here
    ? SNOW_LOADING
    : !here.ok
      ? failedText(here, SNOW_FAILED)
      : gaps
        ? SNOW_GAPS
        : null;

  const mapLayer: MapLayer = {
    controls: (
      <Controls choices={choices} background={background} snowOff={snowOff} choose={choose} />
    ),
    hideZones: background !== "danger",
    snow,
    onSnowFailed: () => setBroken(snow),
    onNoBaseMap: () => {
      setNoBaseMap(true);
      avalanches.onNoBaseMap();
    },
    marks: avalanches.marks,
    onArea: avalanches.onArea,
    onAvalanche: openAvalanche,
    key: layer ? <SnowKey layer={layer} system={system} /> : <ZonesNote zones={zones} />,
    card:
      avalanches.card ??
      (station ? (
        <StationCard station={station} system={system} onClose={() => setStationId(null)} />
      ) : null),
    aboutPlace: (at) => <EstimateAt point={at} system={system} />,
    close: () => {
      setStationId(null);
      avalanches.dismiss();
    },
    escape: () => {
      if (avalanches.chosen) avalanches.closeCard();
      else if (station) setStationId(null);
      else return false;
      return true;
    },
    panel: (
      <div className="maps-under">
        {layer && snowSays ? (
          <p className="map-note" role="status">
            {snowSays}
          </p>
        ) : null}
        {layer && analysis && validAt ? (
          <p className="map-note quiet">
            <FreshnessLine
              what="Estimated by NOAA's daily snow analysis on a 1 km grid, for"
              at={dated("snowAnalysis", validAt, zone)}
            />
            . Often lower than nearby stations. From{" "}
            <a href={analysis.source.url}>{analysis.source.name}</a>.
          </p>
        ) : null}
        {shown.stations && stationsSay ? (
          <p className="map-note" role="status">
            {stationsSay}
          </p>
        ) : null}
        {shown.places && placesSay ? (
          <p className="map-note" role="status">
            {placesSay}
          </p>
        ) : null}
        {failed ? (
          <button type="button" className="button-quiet" onClick={() => setTries(tries + 1)}>
            Try again
          </button>
        ) : null}
        {stations.length > 0 ? (
          <StationList stations={stations} system={system} onOpen={openStation} />
        ) : null}
        {shown.stations && around?.ok
          ? around.attributions.map((text) => (
              <p key={text} className="map-note quiet">
                {text}
              </p>
            ))
          : null}
        {near.length > 0 ? <PlacesCredit /> : null}
        {shown.avalanches ? (
          <section className="avalanche-panel" aria-label="Reported avalanches">
            {avalanches.summary}
            {avalanches.shown && avalanches.shown.avalanches.length > 0 ? (
              <AvalancheList avalanches={avalanches.shown.avalanches} onOpen={openAvalanche} />
            ) : null}
            <a className="standalone-link" href={areasMapHref}>
              All seasons and filters
            </a>
          </section>
        ) : null}
        {shown.reports ? (
          <section className="avalanche-panel" aria-label="Field reports">
            {avalanches.reportsSummary}
            {avalanches.reports.length > 0 ? (
              <ReportList reports={avalanches.reports} onOpen={openAvalanche} />
            ) : null}
          </section>
        ) : null}
        {shown.avalanches || shown.reports ? (
          <div className="avalanche-panel">
            {avalanches.shown ? <ReportedTo map={avalanches.shown} /> : null}
            <p className="map-note">
              Medi may not have every report. The center&apos;s own list:{" "}
              <a href={reports.url} rel="noreferrer">
                {reports.text}
              </a>
              .
            </p>
          </div>
        ) : null}
      </div>
    ),
    pattern: (
      <div className="maps-others">
        <h3>Other maps</h3>
        <ul>
          {otherMaps.map(({ text, url }) => (
            <li key={url}>
              <a className="standalone-link" href={url} rel="noreferrer">
                {text}
              </a>
            </li>
          ))}
        </ul>
      </div>
    ),
  };

  return (
    <ZoneMap
      id="nearby-map"
      heading={
        <h3 id="nearby-map-heading" className="visually-hidden">
          Map
        </h3>
      }
      shows={`${name} with its snow, snow stations${
        shown.avalanches ? ", reported avalanches" : ""
      }${shown.reports ? ", field reports" : ""} and avalanche zones`}
      // The plain map has no two-finger move: its buttons are a phone's way to change it.
      help={`The dot with the blue ring is this area. Select a square for that snow station's measurements, ${
        shown.avalanches ? "a ringed dot for a reported avalanche, " : ""
      }${shown.reports ? "a diamond for a field report, " : ""}or any other place for its snow and avalanche danger. On a phone, ${
        noBaseMap ? "use the + and − buttons to zoom the map" : "use two fingers to move the map"
      }.`}
      pins={pins}
      zones={zones}
      first={view}
      minZoom={SNOW_MAP_MIN_ZOOM}
      pageScrolls
      oneCard
      onPin={(id) => {
        if (id !== AREA_PIN) setStationId(stationOfPin(id));
      }}
      pinCard={
        <PlaceCard
          point={point}
          lookup={{ status: "done", result: { ok: true, place: { name, elevationFeet } } }}
          zones={zones}
          save={save}
          savedAs={savedAt(areas, point)?.name ?? null}
          more={
            <>
              <Estimate result={here} system={system} />
              {beside ? (
                <p>
                  <Measure text={beside} />
                </p>
              ) : null}
            </>
          }
        />
      }
      savedAs={(at) => savedAt(areas, at)?.name ?? null}
      lookup={lookup}
      save={save}
      layer={mapLayer}
    />
  );
}
