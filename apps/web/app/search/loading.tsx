// Shown while /search asks the API for places (design.md, States: one plain sentence).
export default function Loading() {
  return (
    <main className="search-results">
      <h1>Places</h1>
      <p role="status" className="muted">
        Searching for places.
      </p>
    </main>
  );
}
