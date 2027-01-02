"use client";
// The parts of "Nearby stations and places" a reader presses (MEDI-306, design.md: Nearby stations
// and places): the station table whose rows open a 30-day depth chart, and the place list with Save.
// nearby-section.tsx streams each in on its own. What they say is worked out in nearby.ts.
import { useEffect, useRef, useState } from "react";
import { useUnits } from "../../components/account-units";
import { Cell, Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { SaveButton, type SaveAction } from "../areas/save-button";
import { pointHref } from "../search/places";
import { FreshnessLine } from "./freshness-line";
import { measuredDepthView, type SnowDepthResult } from "./measured-depth";
import { MeasuredDepth } from "./measured-depth-section";
import { STATION_COLUMNS, ownDepth, stationRowId, type PlaceRow, type StationRow } from "./nearby";

/** What an open row shows: the station's 30 days, why there are none, or a loading line. */
export function StationDepth({
  row,
  result,
  pointElevationFeet,
}: {
  row: StationRow;
  result: SnowDepthResult | undefined;
  pointElevationFeet: number;
}) {
  const units = useUnits();
  if (!result) {
    return (
      <p className="note quiet" role="status">
        Loading 30 days of snow depth from SNOTEL.
      </p>
    );
  }
  const own = ownDepth(result, row);
  if (own.ok)
    return <MeasuredDepth view={measuredDepthView(own.depth, pointElevationFeet, units)} />;
  return (
    <p role="alert">
      {typeof own.message === "string"
        ? own.message
        : tooManyRequestsText(own.message.retryAfterSeconds)}
    </p>
  );
}

/**
 * The station table, nearest first. A press on a SNOTEL station's row opens its chart under it, one
 * at a time; the depths are asked for on the first press. New `rows` mean the page's data was loaded
 * again (MEDI-647): the depths kept so far are dropped and an open row asks for its own again, with
 * its old chart, which says its dates, in place until then so the page doesn't move. On a phone each row stacks its six
 * measurements under the station, so the roles are written out: CSS that changes a table's display
 * can hide them from a screen reader.
 */
export function StationTable({
  rows,
  pointElevationFeet,
  loadDepth,
}: {
  rows: readonly StationRow[];
  pointElevationFeet: number;
  loadDepth: (latitude: number, longitude: number) => Promise<SnowDepthResult>;
}) {
  const [open, setOpen] = useState<string | null>(null);
  const [depths, setDepths] = useState<Record<string, SnowDepthResult | undefined>>({});

  /** The rows on the page, so an answer asked for before a reload isn't kept after it. */
  const loaded = useRef(rows);

  function ask(row: StationRow) {
    const askedFor = loaded.current;
    loadDepth(row.latitude, row.longitude)
      .catch((): SnowDepthResult => ({ ok: false, failure: "unavailable" }))
      .then((result) => {
        if (loaded.current === askedFor) setDepths((before) => ({ ...before, [row.id]: result }));
      });
  }

  function toggle(row: StationRow) {
    if (open === row.id) return setOpen(null);
    setOpen(row.id);
    if (depths[row.id]?.ok) return;
    // A failed answer is asked for again, with the loading line in its place.
    setDepths((before) => ({ ...before, [row.id]: undefined }));
    ask(row);
  }

  useEffect(() => {
    if (loaded.current === rows) return;
    loaded.current = rows;
    const row = rows.find((r) => r.id === open && r.chart);
    const old = row && depths[row.id];
    setDepths(row && old?.ok ? { [row.id]: old } : {});
    if (row) ask(row);
    else setOpen(null);
  });

  return (
    <table className="snow-table station-table" role="table">
      <caption className={rows.some((row) => row.chart) ? "note quiet" : "visually-hidden"}>
        {rows.some((row) => row.chart)
          ? "Select a station for its last 30 days."
          : "Nearby snow stations"}
      </caption>
      <thead role="rowgroup">
        <tr role="row">
          <th scope="col" role="columnheader">
            Station
          </th>
          {STATION_COLUMNS.map((column) => (
            <th key={column} scope="col" role="columnheader">
              {column}
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup">
        {rows.map((row) => [
          <tr
            key={row.id}
            id={stationRowId(row.id)}
            role="row"
            tabIndex={-1}
            className={row.chart ? "station-row station-row-opens" : "station-row"}
            onClick={(event) => {
              // The button inside answers for itself, and a link goes where it says.
              if (!row.chart || (event.target as Element).closest("a, button")) return;
              toggle(row);
            }}
          >
            <th scope="row" role="rowheader">
              {row.chart ? (
                <button
                  type="button"
                  className="station-name"
                  aria-expanded={open === row.id}
                  aria-controls={open === row.id ? `${stationRowId(row.id)}-depth` : undefined}
                  onClick={() => toggle(row)}
                >
                  {row.name}
                  <span className="visually-hidden">, last 30 days of depth</span>
                </button>
              ) : (
                <a className="standalone-link" href={row.url} rel="noreferrer">
                  {row.name}
                </a>
              )}
              <span className="station-where">
                <Measure text={row.where} />
              </span>
              <span className="station-where">
                {row.readAt ? (
                  <FreshnessLine what="Reading from" at={row.readAt} />
                ) : (
                  `Reading from ${row.day}`
                )}
              </span>
            </th>
            {row.cells.map((cell, i) => (
              <td key={STATION_COLUMNS[i]} role="cell">
                <span className="cell-label">{STATION_COLUMNS[i]}</span>
                <Cell text={cell} />
              </td>
            ))}
          </tr>,
          open === row.id ? (
            <tr
              key={`${row.id}-depth`}
              id={`${stationRowId(row.id)}-depth`}
              className="station-depth"
              role="row"
            >
              <td colSpan={STATION_COLUMNS.length + 1} role="cell">
                <StationDepth
                  row={row}
                  result={depths[row.id]}
                  pointElevationFeet={pointElevationFeet}
                />
              </td>
            </tr>
          ) : null,
        ])}
      </tbody>
    </table>
  );
}

/** The nearby places, each a link to its forecast, with Save. */
export function PlaceList({ rows, save }: { rows: readonly PlaceRow[]; save: SaveAction }) {
  return (
    <ul className="nearby-places">
      {rows.map((row) => (
        <li key={`${row.latitude},${row.longitude}`}>
          <div>
            <a className="standalone-link" href={pointHref(row, row.name)}>
              {row.name}
            </a>
            <p className="note quiet">
              <Measure text={row.about} />
            </p>
          </div>
          {row.saved ? (
            <p className="quiet">Saved</p>
          ) : (
            <SaveButton
              action={save}
              picked
              about={`Save ${row.name}`}
              savedText={() => "Saved"}
              fields={{
                name: row.name,
                latitude: String(row.latitude),
                longitude: String(row.longitude),
              }}
            />
          )}
        </li>
      ))}
    </ul>
  );
}
