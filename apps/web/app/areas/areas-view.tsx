// The dashboard's markup (MEDI-97), apart from cookies and the API so it renders in unit tests. It
// uses the shared state messages, form fields and list rules (design.md, Components and States).
import type { ReactNode } from "react";
import { EmptyState } from "../../components/states";
import {
  AREA_LIMIT,
  areaCoordinates,
  areaForecastPath,
  type ApiArea,
  type AreasResult,
} from "./areas";

/** One row per area: its name, its place when the API found one, and its point. */
export function AreaList({ areas }: { areas: readonly ApiArea[] }) {
  return (
    <ul className="area-list" aria-label="Your areas">
      {areas.map((area) => (
        <li key={area.id}>
          <a className="area-row" href={areaForecastPath(area)}>
            <span className="area-name">{area.name}</span>
            {area.placeName ? <span className="muted">{area.placeName}</span> : null}
            <span className="muted">{areaCoordinates(area)}</span>
          </a>
        </li>
      ))}
    </ul>
  );
}

/** The list, the empty state, or why the list didn't load (never the empty state then). */
export function SavedAreas({ result }: { result: AreasResult }) {
  if (!result.ok) {
    return (
      <section className="state-message" role="alert">
        <h2>Your areas didn&apos;t load</h2>
        <p>Medi couldn&apos;t reach your saved areas. Reload the page in a few minutes.</p>
      </section>
    );
  }
  if (result.areas.length === 0) {
    return (
      <EmptyState heading="No areas yet">
        An area is a place you want a forecast for. Add your first one below: give it a name and its
        latitude and longitude.
      </EmptyState>
    );
  }
  return (
    <>
      <AreaList areas={result.areas} />
      <p className="muted area-count">
        {result.areas.length} of {AREA_LIMIT} areas. Open one to see its forecast.
      </p>
    </>
  );
}

/** The dashboard page: the saved areas, then the add form. */
export function AreasView({ result, form }: { result: AreasResult; form: ReactNode }) {
  return (
    <main className="areas">
      <h1>Areas</h1>
      <SavedAreas result={result} />
      <section className="add-area-section" id="add-area" aria-labelledby="add-area-heading">
        <h2 id="add-area-heading">Add an area</h2>
        {form}
      </section>
    </main>
  );
}
