// Entry point for /connect, where Claude sends a person to approve its connection (MEDI-831, ADR-0343).
// The query is Claude's OAuth request. The API checks it before anything of it is shown, and a refused one
// is never redirected anywhere. A signed-out visitor goes to sign-in and comes back with the whole query.
import type { Metadata } from "next";
import { SignedOutError } from "../../lib/medi-api-client";
import { whoIs } from "../admin/load";
import { sessionToken, toSignIn } from "../areas/load";
import { approve } from "./actions";
import { connectPath, oauthRequest, wholeQuery, type PageQuery } from "./connect";
import { ConnectView } from "./connect-view";
import { oauthApi } from "./load";

export const metadata: Metadata = { title: "Connect Claude to Medi | Medi" };

export default async function ConnectPage({ searchParams }: { searchParams: Promise<PageQuery> }) {
  const params = await searchParams;
  const query = wholeQuery(params);
  const back = connectPath(query);
  const token = await sessionToken();
  if (!token) toSignIn(undefined, back);
  try {
    const [me, answer] = await Promise.all([whoIs(token), oauthApi(token).check(query)]);
    if (me.kind === "signed-out") throw new SignedOutError();
    if (me.kind === "not-invited") throw new SignedOutError("not-invited");
    return (
      <ConnectView
        // Without the account there is nothing true to say about who is allowing what.
        answer={me.kind === "unavailable" && answer.kind === "valid" ? me : answer}
        email={me.kind === "signed-in" ? me.email : ""}
        owner={me.kind === "signed-in" && me.owner === true}
        request={oauthRequest((name) => params[name])}
        back={back}
        approve={approve}
      />
    );
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error, back);
    throw error;
  }
}
