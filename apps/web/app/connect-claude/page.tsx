// Entry point for /connect-claude (MEDI-831): how to connect Claude to Medi, linked in the footer. It
// shows the site's own address from MEDI_PUBLIC_URL and asks the API nothing.
import type { Metadata } from "next";
import { MessageState } from "../../components/states";
import "../connect/connect.css";
import { publicOrigin } from "../sign-in/session";
import { CopyAddress } from "./copy-address";

export const metadata: Metadata = { title: "Connect Claude | Medi" };

export default function ConnectClaudePage() {
  const origin = publicOrigin(process.env);
  // Without it the API has no routes for Claude either.
  if (!origin) {
    return (
      <main className="connect">
        <h1>Connect Claude</h1>
        <MessageState>Connecting Claude isn&apos;t set up on this server yet.</MessageState>
      </main>
    );
  }
  const address = `${origin}/mcp`;
  return (
    <main className="connect">
      <h1>Connect Claude</h1>
      <p>
        Once connected, Claude can read what you see in Medi and add a saved area for you. Medi asks
        you first.
      </p>
      <h2>Medi&apos;s address for Claude</h2>
      <div className="connect-address">
        <strong>{address}</strong>
        <CopyAddress address={address} />
      </div>
      <h2>Steps</h2>
      <ol>
        <li>In Claude, open Settings, then Connectors. In some versions it is under Customize.</li>
        <li>Press Add custom connector and paste the address.</li>
        <li>Press Connect, and sign in to Medi with the Google account you were invited with.</li>
        <li>Medi shows what Claude will be able to do. Press Allow.</li>
      </ol>
      <h2>To stop</h2>
      <p>Remove Medi from the same list in Claude.</p>
    </main>
  );
}
