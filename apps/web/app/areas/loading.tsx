// What /areas shows while the server waits for the API's list.
export default function AreasLoading() {
  return (
    <main className="areas">
      <h1>Areas</h1>
      <p className="muted" role="status">
        Loading your areas.
      </p>
    </main>
  );
}
