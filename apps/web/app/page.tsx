import { LocationForm } from "./location-form";

export default function Home() {
  return (
    <main>
      <h1>Medi</h1>
      <p className="muted">Look up a point by latitude and longitude.</p>
      <LocationForm />
    </main>
  );
}
