"use client";

// "By elevation" (MEDI-653): the area's two or three elevations side by side, first in Charts. It is
// one table: CSS puts an elevation on each row, or, on a phone, in each column. Styles that change a
// table's display can drop its meaning for screen readers, so the roles are written out.
import type { CSSProperties, MouseEvent } from "react";
import { useUnits } from "../../components/account-units";
import { Cell, Measure } from "../../components/measure";
import { spokenLengths } from "../../lib/units";
import { notLoadedText, type ByElevationView, type ElevationCells } from "./by-elevation";
import "./by-elevation.css";
import { useElevationChoice } from "./elevation-choice";
import { HowToRead } from "./how-to-read";

/** The measures, in the table's order. Wind is one cell across every elevation. */
const MEASURES = [
  { key: "next24h", name: "Snow, next 24 h", className: "large-reading" },
  { key: "next3d", name: "Snow, 3 days", className: "by-elevation-snow" },
  { key: "next7d", name: "Snow, 7 days", className: "by-elevation-snow" },
  { key: "type", name: "Snow type, 7 days" },
  { key: "temperatures", name: "Low / high today" },
  { key: "wind", name: "Wind today" },
  { key: "freezing", name: "Freezing level" },
] as const satisfies readonly {
  key: keyof ElevationCells | "wind";
  name: string;
  className?: string;
}[];

/** Where a cell goes: `elevation` and `measure` count from 0, the headings. */
const at = (elevation: number, measure: number) =>
  ({ "--elevation": elevation, "--measure": measure }) as CSSProperties;

/** The wind, once, or the word that the numbers are on their way. */
function Wind({ wind, loading }: { wind: ByElevationView["wind"]; loading: boolean }) {
  if (loading) return <span className="quiet">Loading each elevation&apos;s forecast…</span>;
  if (!wind) return <Cell text={null} />;
  return (
    <>
      {wind.speed ? (
        <strong>
          <Measure text={wind.speed} />
        </strong>
      ) : null}
      {wind.speed && wind.gusts ? ", " : null}
      {wind.gusts ? <Measure text={wind.gusts} /> : null}
      <span className="quiet"> (same at all elevations)</span>
    </>
  );
}

export function ByElevation({
  view,
  loading = false,
  note,
}: {
  view: ByElevationView;
  /** The forecasts are on their way: the cells hold their places as dashes. */
  loading?: boolean;
  /** Where the other elevations' numbers come from. */
  note: string;
}) {
  const choice = useElevationChoice();
  const units = useUnits();
  if (!choice) return null;
  const { options, shown, saving } = choice;
  const count = options.length;
  const main = options.find((option) => option.isDefault);
  const missing = loading ? null : notLoadedText(view, units);
  /** A press anywhere on an elevation's cells is a press on its button, which keyboards use. */
  const pressCell = (feet: number) => (event: MouseEvent<HTMLElement>) => {
    const target = event.target as HTMLElement;
    if (!target.closest("button, .by-elevation-wind")) choice.choose(feet);
  };
  return (
    <section id="by-elevation" className="by-elevation" aria-labelledby="by-elevation-heading">
      <h2 id="by-elevation-heading">By elevation</h2>
      <HowToRead>
        <p>
          Press an elevation to move every chart to it. Snow is the models&apos; average from this
          hour on.
        </p>
        <p>
          <Measure text={note} />
        </p>
      </HowToRead>
      <table
        role="table"
        aria-labelledby="by-elevation-heading"
        aria-busy={loading || undefined}
        style={{ "--count": count } as CSSProperties}
      >
        <thead role="rowgroup">
          <tr role="row">
            <th scope="col" role="columnheader" style={at(0, 0)}>
              <span className="visually-hidden">Elevation</span>
            </th>
            {MEASURES.map(({ key, name }, i) => (
              <th key={key} scope="col" role="columnheader" style={at(0, i + 1)}>
                {name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody role="rowgroup">
          {options.map(({ feet, text, name, isDefault }, e) => {
            const cells = view.rows.find((row) => row.feet === feet);
            return (
              <tr key={feet} role="row" onClick={pressCell(feet)}>
                <th scope="row" role="rowheader" style={at(e + 1, 0)}>
                  <button
                    type="button"
                    className="by-elevation-pick"
                    aria-pressed={feet === shown}
                    onClick={() => choice.choose(feet)}
                  >
                    <strong>
                      <Measure text={text} />
                    </strong>
                    {name ? <span className="quiet">{name}</span> : null}
                  </button>
                  {isDefault ? (
                    <span className="by-elevation-default">
                      <span aria-hidden="true">★ </span>Default
                    </span>
                  ) : (
                    <button
                      type="button"
                      className="button-quiet by-elevation-make"
                      // Not disabled, so the keyboard keeps its place while it saves.
                      aria-disabled={saving !== null || undefined}
                      onClick={() => choice.makeDefault(feet)}
                    >
                      {saving === feet ? "Saving…" : "Make default"}
                      <span className="visually-hidden"> for {spokenLengths(text)}</span>
                    </button>
                  )}
                </th>
                {MEASURES.map((measure, i) => {
                  const style = at(e + 1, i + 1);
                  if (measure.key !== "wind") {
                    const className = "className" in measure ? measure.className : undefined;
                    return (
                      <td key={measure.key} role="cell" className={className} style={style}>
                        <Cell text={cells?.[measure.key] ?? null} />
                      </td>
                    );
                  }
                  if (e > 0) return null;
                  return (
                    <td
                      key="wind"
                      role="cell"
                      rowSpan={count}
                      aria-rowspan={count}
                      className="by-elevation-wind"
                      style={style}
                    >
                      <Wind wind={view.wind} loading={loading} />
                    </td>
                  );
                })}
              </tr>
            );
          })}
        </tbody>
      </table>
      <p className="by-elevation-status" role="status">
        <Measure text={choice.message} />
      </p>
      {missing ? (
        <p className="note">
          <Measure text={missing} />
        </p>
      ) : null}
      {main ? (
        <p className="note quiet">
          <span aria-hidden="true">★ </span>
          <Measure text={main.text} /> is this area&apos;s default. The Areas table and the daily
          email show its snow, and say when rain or thaw reaches it.
        </p>
      ) : null}
    </section>
  );
}
