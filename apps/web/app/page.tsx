// The home page. Signed in, it goes straight to the Areas page, where Medi starts (MEDI-311).
// Signed out, it says what Medi is and links to sign-in; there is no latitude and longitude form.
import { redirect } from "next/navigation";
import { sessionToken } from "./areas/load";
import { DASHBOARD_PATH } from "./sign-in/session";
import { LogoPlate } from "./brand/logo";

export default async function Home() {
  if (await sessionToken()) redirect(DASHBOARD_PATH);
  return (
    <main>
      <LogoPlate />
      <h1>Medi</h1>
      <p className="muted">
        Every weather model&apos;s snow forecast and the avalanche forecast for the places you ski.
      </p>
      <p className="muted">
        Invited? <a href="/sign-in">Sign in</a>.
      </p>
    </main>
  );
}
