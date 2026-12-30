// What /areas shows while the server waits for the API's list. Everything after it is put in place
// by JavaScript, so a browser without it goes on to /areas-table, which arrives whole (MEDI-322).
export default function AreasLoading() {
  return (
    <main className="areas">
      <noscript>
        <meta httpEquiv="refresh" content="0; url=/areas-table" />
        <p>
          The map needs JavaScript. <a href="/areas-table">See your areas in a table</a>.
        </p>
      </noscript>
      <h1>Areas</h1>
      <p className="muted" role="status">
        Loading your areas.
      </p>
    </main>
  );
}
