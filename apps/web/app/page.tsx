import { LogoPlate } from "./brand/logo";
import { PointForm } from "./point-form";

export default function Home() {
  return (
    <main>
      <LogoPlate />
      <h1>Medi</h1>
      <p className="muted">Enter a latitude and longitude to see the forecast for that point.</p>
      <PointForm />
      <p className="muted">
        Invited? <a href="/sign-in">Sign in</a>.
      </p>
    </main>
  );
}
