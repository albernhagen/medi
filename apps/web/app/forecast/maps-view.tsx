"use client";
// The area page's Maps view in the browser (MEDI-811): the background buttons, the Show switches and the
// key over the shared map (zone-map.tsx), the cards under it, and what it asks for: NOAA's snow at the
// area's point and at each pressed place, the snow stations once, and the named places once their switch is
// on. What the reader picks goes in the address. The rules and sentences are in maps.ts.
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Cell, Measure } from "../../components/measure";
import { snowFromBrowser, stationsFromBrowser } from "../../lib/maps-client";
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { savedAt, type ApiArea } from "../areas/areas";
import type { ZonesResult } from "../areas/areas-map";
import type { SnowState } from "../areas/base-map";
import type { SaveAction } from "../areas/save-button";
import { DangerKey, ZoneFacts, ZoneMap, type Lookup, type MapLayer } from "../areas/zone-map";
import { forecastPath, signInPath } from "../sign-in/session";
import { forecastHref } from "./area-view";
import "./by-elevation.css";
import { dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import {
  BACKGROUNDS,
  beyondNoaa,
  choiceParams,
  choicesIn,
  firstView,
  hasNoSnowData,
  keyNumbers,
  mapPins,
  MARKS,
  measuredNearby,
  NEEDS_DETAILED_MAP,
  NO_STATIONS,
  noDataText,
  SNOW_MAP_FAILED,
  SNOW_MAP_LOADING,
  SNOW_POINT_FAILED,
  snowLines,
  stationFacts,
  stationLine,
  stationOfPin,
  STATIONS_FAILED,
  STATIONS_MISSING,
  withMark,
  type Background,
  type MapChoices,
  type MapStation,
  type MapStationsResult,
  type Mark,
  type SnowPointResult,
} from "./maps";
import { PLACES_FAILED, nearbyStationName, type NearbyPlacesResult } from "./nearby";

type Failure = { ok: false } | RateLimited;

const failureWords = (result: Failure, text: string) =>
  "failure" in result ? tooManyRequestsText(result.retryAfterSeconds) : text;

/**
 * One answer for `key`, asked for while it is wanted and there is none, and again for a newer `version`,
 * with the old one on screen until then. A session that has ended goes to sign-in and back.
 */
function useAnswer<Result extends { ok: boolean }>(
  key: string | null,
  version: string,
  ask: (signal: AbortSignal) => Promise<Result | "signed_out">,
  back: Coordinates,
): { answer: Result | null; again: () => void } {
  const [kept, setKept] = useState<{ key: string; version: string; answer: Result } | null>(null);
  const current = kept !== null && kept.key === key && kept.version === version;
  useEffect(() => {
    if (key === null || current) return;
    const stop = new AbortController();
    ask(stop.signal).then((answer) => {
      if (stop.signal.aborted) return;
      if (answer !== "signed_out") return setKept({ key, version, answer });
      const [latitude, longitude] = [String(back.latitude), String(back.longitude)];
      window.location.assign(signInPath(forecastPath({ latitude, longitude })));
    });
    return () => stop.abort();
  }, [key, version, current]);
  return { answer: kept?.key === key ? kept.answer : null, again: () => setKept(null) };
}

const keyOf = ({ latitude, longitude }: Coordinates) => `${latitude},${longitude}`;

function useSnowAt(point: Coordinates, version: string, back: Coordinates) {
  return useAnswer<SnowPointResult>(
    beyondNoaa(point) ? null : keyOf(point),
    version,
    (signal) => snowFromBrowser((input, init) => fetch(input, init), point, signal),
    back,
  );
}

/** NOAA's numbers at a point, in a card. */
function SnowWords({ point, answer }: { point: Coordinates; answer: SnowPointResult | null }) {
  if (beyondNoaa(point)) return <p>{noDataText(point)}</p>;
  if (!answer) return <p className="quiet">Loading NOAA&apos;s snow estimate here.</p>;
  if (!answer.ok) return <p>{failureWords(answer, SNOW_POINT_FAILED)}</p>;
  return snowLines(answer.snow).map((line) => (
    <p key={line}>
      <Measure text={line} />
    </p>
  ));
}

/** Brings the card a press opened into view, without moving a page that shows it already. */
function useCardInView() {
  const mark = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    // In braces: newer browsers answer with a promise, which React would take for the effect's clean-up.
    mark.current?.closest(".map-card")?.scrollIntoView({ block: "nearest" });
  }, []);
  return mark;
}

/** The same for a pressed place, which asks when its card opens. */
function SnowAt({
  point,
  version,
  back,
}: {
  point: Coordinates;
  version: string;
  back: Coordinates;
}) {
  const { answer } = useSnowAt(point, version, back);
  const mark = useCardInView();
  return (
    <div ref={mark} className="maps-card-snow">
      <SnowWords point={point} answer={answer} />
    </div>
  );
}

function StationCard({ station, onClose }: { station: MapStation; onClose: () => void }) {
  const mark = useCardInView();
  return (
    <section className="map-card" aria-label="Selected snow station" aria-live="polite">
      <div ref={mark} className="map-card-name">
        {nearbyStationName(station)}
      </div>
      <dl className="maps-facts">
        {stationFacts(station).map(({ name, value }) => (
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
          {station.network === "SNOTEL" ? "Station's page" : "Station data"}
        </a>
        <button type="button" className="button-quiet" onClick={onClose}>
          Close
        </button>
      </div>
    </section>
  );
}

/** NOAA's colours for the chosen snow map, each with the amount it starts at where Medi knows it. */
function SnowKey({ layer }: { layer: "depth" | "water" }) {
  const steps = keyNumbers(layer);
  const numbered = steps.some((step) => step.number !== null);
  const name = layer === "depth" ? "Snow depth" : "Water in the snow";
  return (
    <div className="maps-key">
      <ul
        className="maps-key-steps"
        aria-label={numbered ? `${name} key` : undefined}
        aria-hidden={numbered ? undefined : true}
      >
        {steps.map(({ colour, number, words }) => (
          <li key={colour}>
            <span className="maps-key-colour" aria-hidden="true">
              <span style={{ background: colour }} />
            </span>
            {words === null ? null : (
              <>
                <span className="maps-key-number" aria-hidden="true">
                  {number}
                </span>
                <span className="visually-hidden">
                  <Measure text={words} />
                </span>
              </>
            )}
          </li>
        ))}
      </ul>
      {numbered ? (
        <p className="map-note quiet">
          Each colour starts at its number, in {UNIT_WORDS}. Bare map is less than the first, or no
          data.
        </p>
      ) : (
        <p className="map-note quiet">
          Less water on the left, more on the right. Medi doesn&apos;t have NOAA&apos;s numbers for
          these colours yet, so tap a place for its water. Bare map is almost none, or no data.
        </p>
      )}
    </div>
  );
}

const UNIT_WORDS = keyNumbers("depth")[0]!.words!.endsWith("cm") ? "centimetres" : "inches";

function Controls({
  choices,
  background,
  snowOff,
  onChoose,
}: {
  choices: MapChoices;
  /** What the map draws, which isn't the choice while the snow is off. */
  background: Background;
  /** Why the two snow backgrounds are off, or null. */
  snowOff: string | null;
  onChoose: (next: MapChoices) => void;
}) {
  return (
    <div className="maps-controls">
      <div
        className="elevation-switch"
        role="group"
        aria-label="Map background"
        aria-describedby={snowOff ? "maps-snow-off" : undefined}
      >
        <span className="elevation-switch-label" aria-hidden="true">
          Background
        </span>
        <div className="elevation-switch-buttons">
          {BACKGROUNDS.map(({ id, label }) => (
            <button
              key={id}
              type="button"
              aria-pressed={id === background}
              disabled={snowOff !== null && id !== "danger"}
              onClick={() => onChoose({ ...choices, background: id })}
            >
              {label}
            </button>
          ))}
        </div>
      </div>
      <fieldset className="maps-show">
        <legend>Show</legend>
        {MARKS.map(({ id, label }) => (
          <label key={id}>
            <input
              type="checkbox"
              checked={choices.show.includes(id)}
              onChange={(event) =>
                onChoose({ ...choices, show: withMark(choices.show, id, event.target.checked) })
              }
            />
            {label}
          </label>
        ))}
      </fieldset>
      {snowOff ? (
        <p id="maps-snow-off" className="map-note maps-snow-off" role="status">
          {snowOff}
        </p>
      ) : null}
    </div>
  );
}

/** Every station as a button: squares on a drawn map can't be reached from a keyboard. */
function StationList({
  stations,
  onOpen,
}: {
  stations: readonly MapStation[];
  onOpen: (id: string) => void;
}) {
  return (
    <details className="maps-stations">
      <summary>List of these stations</summary>
      <ul>
        {stations.map((station) => (
          <li key={station.id}>
            <button type="button" onClick={() => onOpen(station.id)}>
              {nearbyStationName(station)}
              <span className="quiet">
                {" "}
                <Measure text={stationLine(station)} />
              </span>
            </button>
          </li>
        ))}
      </ul>
    </details>
  );
}

/** Puts the choices in the address, with no request and no new entry in the history. */
function remember(choices: MapChoices): void {
  const { search, hash } = window.location;
  try {
    window.history.replaceState(null, "", forecastHref(search, choiceParams(choices)) + hash);
  } catch {
    // Safari refuses too many changes in a short time: the address just stays as it was.
  }
}

const NO_STATION_LIST: readonly MapStation[] = [];

export default function MapsView({
  point,
  name,
  zone,
  query,
  loadedAt,
  zones,
  areas,
  lookup,
  loadPlaces,
  save,
}: {
  point: Coordinates;
  /** The name the page is headed with. */
  name: string;
  /** The area's time zone, for the analysis's time. */
  zone: string;
  /** The address's query, which says what the map opens with. */
  query: string;
  loadedAt: string;
  zones: ZonesResult;
  areas: readonly ApiArea[];
  lookup: Lookup;
  loadPlaces: () => Promise<NearbyPlacesResult>;
  save: SaveAction;
}) {
  const [choices, setChoices] = useState(() => choicesIn(query));
  const [noBaseMap, setNoBaseMap] = useState(false);
  const [snowState, setSnowState] = useState<SnowState>("loading");
  const [attempt, setAttempt] = useState(0);
  const [stationId, setStationId] = useState<string | null>(null);
  const shows = (mark: Mark) => choices.show.includes(mark);

  const { answer: snow, again: snowAgain } = useSnowAt(point, loadedAt, point);
  const { answer: found, again: stationsAgain } = useAnswer<MapStationsResult>(
    keyOf(point),
    loadedAt,
    (signal) => stationsFromBrowser((input, init) => fetch(input, init), point, signal),
    point,
  );
  const { answer: near, again: placesAgain } = useAnswer<NearbyPlacesResult>(
    shows("places") ? keyOf(point) : null,
    loadedAt,
    () => loadPlaces().catch((): NearbyPlacesResult => ({ ok: false })),
    point,
  );

  const noData = beyondNoaa(point) || (snow?.ok === true && hasNoSnowData(snow.snow));
  const snowOff = noData ? noDataText(point) : noBaseMap ? NEEDS_DETAILED_MAP : null;
  const background = snowOff === null ? choices.background : "danger";
  const layer = background === "danger" ? null : background;

  const all = found?.ok ? found.stations : NO_STATION_LIST;
  const stations = shows("stations") ? all : NO_STATION_LIST;
  const places = near?.ok && shows("places") ? near.places : null;
  const station = stations.find((s) => s.id === stationId) ?? null;
  const chosen = station?.id ?? null;
  const pins = useMemo(
    () => mapPins({ point, name, areas, stations, places: places ?? [], chosen }),
    [point.latitude, point.longitude, name, areas, stations, places, chosen],
  );
  const first = useMemo(() => firstView(point), [point.latitude, point.longitude]);

  const choose = (next: MapChoices) => {
    setChoices(next);
    remember(next);
  };

  const validAt =
    layer && snow?.ok
      ? layer === "depth"
        ? snow.snow.depthValidAt
        : snow.snow.waterValidAt
      : null;
  const measured = measuredNearby(all);
  const tilesFailed = layer !== null && (snowState === "failed" || snowState === "rate_limited");

  const layerParts: MapLayer = {
    marks: null,
    onAvalanche: () => {},
    onArea: () => {},
    onNoBaseMap: () => setNoBaseMap(true),
    close: () => setStationId(null),
    escape: () => {
      if (!station) return false;
      setStationId(null);
      return true;
    },
    controls: (
      <>
        <Controls choices={choices} background={background} snowOff={snowOff} onChoose={choose} />
        {layer ? <SnowKey layer={layer} /> : <DangerKey />}
      </>
    ),
    card: station ? (
      <StationCard key={station.id} station={station} onClose={() => setStationId(null)} />
    ) : null,
    panel: (
      <div className="maps-panel">
        {layer && snowState === "loading" && !noBaseMap ? (
          <p className="map-note" role="status">
            {SNOW_MAP_LOADING}
          </p>
        ) : null}
        {tilesFailed ? (
          <Problem
            text={snowState === "rate_limited" ? tooManyRequestsText(null) : SNOW_MAP_FAILED}
            onAgain={() => setAttempt((n) => n + 1)}
          />
        ) : null}
        {layer && validAt ? (
          <p className="map-note quiet">
            <FreshnessLine
              what="Estimated by NOAA's daily snow analysis on a 1 km grid, for"
              at={dated("snowMap", validAt, zone)}
            />
            . Often lower than nearby stations.
          </p>
        ) : null}
        {snow && !snow.ok && !beyondNoaa(point) ? (
          <Problem text={failureWords(snow, SNOW_POINT_FAILED)} onAgain={snowAgain} />
        ) : null}
        <StationNotes found={found} shown={shows("stations")} onAgain={stationsAgain} />
        {shows("places") && !near ? (
          <p className="map-note quiet" role="status">
            Loading the nearby places.
          </p>
        ) : null}
        {shows("places") && near && !near.ok ? (
          <Problem text={failureWords(near, PLACES_FAILED)} onAgain={placesAgain} />
        ) : null}
        {stations.length > 0 ? <StationList stations={stations} onOpen={setStationId} /> : null}
      </div>
    ),
    pattern: null,
  };

  return (
    <ZoneMap
      id="nearby-map"
      heading={
        <h3 id="nearby-map-heading" className="visually-hidden">
          Map
        </h3>
      }
      shows={`${name} with ${layer ? "NOAA's snow estimate" : "avalanche zones"} and snow stations`}
      help="The ringed dot is this area. Select a square for a snow station's readings, or anywhere else for the snow and avalanche danger there. On a phone, move the map with two fingers."
      pins={pins}
      zones={zones}
      first={first}
      onPin={(id) => setStationId(stationOfPin(id))}
      pinCard={
        <section className="map-card" aria-label="This area">
          <p className="map-card-name">{name}</p>
          {/* A failure is said once, under the map, with Try again. */}
          {snow?.ok === false ? null : <SnowWords point={point} answer={snow} />}
          {measured ? (
            <p>
              <Measure text={measured} />
            </p>
          ) : null}
          <ZoneFacts zones={zones} point={point} />
        </section>
      }
      savedAs={(at) => savedAt(areas, at)?.name ?? null}
      lookup={lookup}
      save={save}
      layer={layerParts}
      snowMap={{
        shown: layer && { layer, attempt },
        onState: setSnowState,
        at: (at) => <SnowAt point={at} version={loadedAt} back={point} />,
      }}
    />
  );
}

/** A part that didn't load: its sentence and a way to ask again. */
function Problem({ text, onAgain }: { text: string; onAgain: () => void }): ReactNode {
  return (
    <div className="maps-problem">
      <p className="map-note" role="alert">
        {text}
      </p>
      <button type="button" className="button-quiet" onClick={onAgain}>
        Try again
      </button>
    </div>
  );
}

/** What the map's squares can't say: that they are loading, missing or none, and whose data they are. */
function StationNotes({
  found,
  shown,
  onAgain,
}: {
  found: MapStationsResult | null;
  shown: boolean;
  onAgain: () => void;
}) {
  if (!found) {
    return shown ? (
      <p className="map-note quiet" role="status">
        Loading the snow stations.
      </p>
    ) : null;
  }
  if (!found.ok) {
    return shown ? <Problem text={failureWords(found, STATIONS_FAILED)} onAgain={onAgain} /> : null;
  }
  return (
    <>
      {shown && found.sourceFailed ? <p className="map-note quiet">{STATIONS_MISSING}</p> : null}
      {shown && found.stations.length === 0 && !found.sourceFailed ? (
        <p className="map-note quiet">{NO_STATIONS}</p>
      ) : null}
      {found.attributions.map((text) => (
        <p key={text} className="map-note quiet">
          {text}
        </p>
      ))}
    </>
  );
}
