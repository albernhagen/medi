import type { ForecastPoint, LookupState } from "../lib/location-lookup";

export const IDLE_MESSAGE =
  "Enter a latitude and longitude to see the place, elevation and time zone.";
export const LOADING_MESSAGE = "Looking up the location...";
export const INVALID_MESSAGE = "Fix the highlighted fields, then look up again.";

const whole = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const degrees = new Intl.NumberFormat("en-US", { maximumFractionDigits: 5 });

function Place({ point }: { point: ForecastPoint }) {
  const { name, county, state, country } = point.location;
  const region = [county, state, country].filter((part) => part !== "" && part !== name).join(", ");
  return (
    <article className="result">
      <h2>{name || "Unnamed place"}</h2>
      {region && <p className="muted">{region}</p>}
      <dl>
        <div>
          <dt>Elevation</dt>
          <dd>
            {whole.format(point.elevation.feet)} ft ({whole.format(point.elevation.meters)} m)
          </dd>
        </div>
        <div>
          <dt>Time zone</dt>
          <dd>{point.timeZone || "Unknown"}</dd>
        </div>
        <div>
          <dt>Coordinates</dt>
          <dd>
            {degrees.format(point.coordinates.latitude)},{" "}
            {degrees.format(point.coordinates.longitude)}
          </dd>
        </div>
      </dl>
    </article>
  );
}

// The area under the form: one plain sentence for each state, or the place once found.
export function LookupResult({ state, pending }: { state: LookupState; pending: boolean }) {
  if (pending) return <p className="muted">{LOADING_MESSAGE}</p>;
  switch (state.status) {
    case "idle":
      return <p className="muted">{IDLE_MESSAGE}</p>;
    case "invalid":
      return <p className="error">{INVALID_MESSAGE}</p>;
    case "error":
      return (
        <p className="error" role="alert">
          {state.message}
        </p>
      );
    case "found":
      return <Place point={state.point} />;
  }
}
