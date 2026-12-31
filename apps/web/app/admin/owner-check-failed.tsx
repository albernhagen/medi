/** An owner page when the API couldn't say who is asking: nothing of the owner's (MEDI-606). */
export function OwnerCheckFailed() {
  return (
    <main className="areas">
      <section className="state-message" role="alert">
        <p>This page didn&apos;t load. Reload it in a few minutes.</p>
      </section>
    </main>
  );
}
