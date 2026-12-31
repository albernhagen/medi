/** The credit under every list of nearby places: the forecast page's and the add-place sheet's. */
export function PlacesCredit() {
  return (
    <p className="note quiet">
      Places from <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>, found with{" "}
      <a href="https://photon.komoot.io/">Photon</a>.
    </p>
  );
}
