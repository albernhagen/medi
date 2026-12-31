// What /notifications shows while the server waits for the API. The rest is put in place by
// JavaScript, so a browser without it stays here and says why.
export default function AlertsLoading() {
  return (
    <main className="alerts-page">
      <h1>Alerts</h1>
      <noscript>
        <p>Choosing alerts needs JavaScript.</p>
      </noscript>
      <p className="muted" role="status">
        Loading your alerts.
      </p>
    </main>
  );
}
