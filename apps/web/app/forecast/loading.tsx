import { LoadingState } from "../../components/states";
import "./area-nav.css";
import { AreaLoadingHead } from "./area-nav";

// Shown while the server asks the API for the forecast. The header and the sub nav come first, so
// they hold their place and a reader can already change view (MEDI-706).
export default function Loading() {
  return (
    <main className="forecast">
      <AreaLoadingHead />
      <LoadingState />
    </main>
  );
}
