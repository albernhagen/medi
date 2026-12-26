import { LoadingState } from "../../components/states";

// Shown while the server asks the API for the forecast.
export default function Loading() {
  return (
    <main className="forecast">
      <LoadingState />
    </main>
  );
}
