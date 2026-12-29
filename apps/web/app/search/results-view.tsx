// The /search results page's markup (MEDI-310), apart from cookies and the API so it renders in
// unit tests. The same places the header box lists, each a link to its forecast.
import { EmptyState, MessageState } from "../../components/states";
import {
  placeDetail,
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
          <ul className="search-list">
            {result.places.map((place, i) => (
              <li key={`${place.latitude},${place.longitude},${i}`}>
                <a href={placeHref(place)}>
                  <span className="place-search-name">{place.name}</span>
                  <span className="place-search-detail">{placeDetail(place)}</span>
                </a>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </main>
  );
}
