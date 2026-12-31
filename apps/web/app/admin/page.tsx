// Entry point for /admin (MEDI-606): the one place for what only Medi's owner may do. To anyone
// else the page doesn't exist. The owner is checked before anything is rendered; each section then
// streams in on its own, under its own heading.
import type { Metadata } from "next";
import { Suspense } from "react";
import { InvitesSection } from "./invites-section";
import { ownerCheck } from "./load";
import { OwnerCheckFailed } from "./owner-check-failed";

export const metadata: Metadata = { title: "Admin | Medi" };

export default async function AdminPage() {
  if ((await ownerCheck()) === "unavailable") return <OwnerCheckFailed />;
  return (
    <main className="areas">
      <h1>Admin</h1>
      <section className="admin-section" aria-labelledby="admin-invites">
        <h2 id="admin-invites">Invites</h2>
        <Suspense
          fallback={
            <p className="muted" role="status">
              Loading the invite list.
            </p>
          }
        >
          <InvitesSection />
        </Suspense>
      </section>
    </main>
  );
}
