// The /search results page's markup (MEDI-310), apart from cookies and the API so it renders in
// unit tests. The same places the header box lists, each a link to its forecast.
import { Fragment } from "react";
import { EmptyState, MessageState } from "../../components/states";
import {
  MAP_HEADING,
  MAP_UNAVAILABLE_MESSAGE,
  placeDetail,
  placeGroups,
  placeHref,
  searchable,
  searchMessage,
  SHORT_QUERY_MESSAGE,
  type PlaceSearchResult,
} from "./places";

export function SearchResultsView({ query, result }: { query: string; result: PlaceSearchResult }) {
  const message = searchMessage(query, result);
  return (
    <main className="search-results">
      <h1>Places</h1>
      {!searchable(query) ? (
        <EmptyState heading="Search for a place">{SHORT_QUERY_MESSAGE}</EmptyState>
      ) : message ? (
        <MessageState alert={message.alert}>{message.text}</MessageState>
      ) : result.ok ? (
        <>
          <p className="muted">
            {result.places.length} {result.places.length === 1 ? "place matches" : "places match"}{" "}
            &ldquo;{query}&rdquo;.
          </p>
          {placeGroups(result.places).map(({ heading, places }) => (
            <Fragment key={heading}>
              {heading ? <h2>{heading}</h2> : null}
              <ul className="search-list">
                {places.map((place, i) => (
                  <li key={`${place.latitude},${place.longitude},${i}`}>
                    <a href={placeHref(place)}>
                      <span className="place-search-name">{place.name}</span>
                      <span className="place-search-detail">{placeDetail(place)}</span>
                    </a>
                  </li>
                ))}
              </ul>
            </Fragment>
          ))}
          {result.mapUnavailable ? (
            <>
              <h2>{MAP_HEADING}</h2>
              <MessageState>{MAP_UNAVAILABLE_MESSAGE}</MessageState>
            </>
          ) : null}
        </>
      ) : null}
    </main>
  );
}
