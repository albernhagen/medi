// The server's side of keeping a page for when there is no connection (MEDI-651): waits for every part
// of the page and then sends the client part that keeps it, last. It asks the API for nothing.
import { Suspense } from "react";
import type { KeptFacts } from "../../lib/kept-pages";
import { sessionToken } from "../areas/load";
import { KeepPage } from "./keep-page";
import { accountMark } from "./nav-slot";

interface KeptPageProps {
  /** Everything the page streams in. */
  parts: readonly unknown[];
  facts: KeptFacts;
  /** Whether the page has what the person came for, once `parts` are in. */
  worthKeeping?: () => Promise<boolean>;
  areas?: string[] | null;
}

async function WhenLoaded({ parts, facts, worthKeeping, areas = null }: KeptPageProps) {
  const account = accountMark((await sessionToken()) ?? undefined);
  await Promise.allSettled(parts);
  const keeps = !worthKeeping || (await worthKeeping());
  if (!account || (!keeps && !areas)) return null;
  return <KeepPage account={account} facts={keeps ? facts : null} areas={areas} />;
}

export function KeptPage(props: KeptPageProps) {
  return (
    <Suspense fallback={null}>
      <WhenLoaded {...props} />
    </Suspense>
  );
}
