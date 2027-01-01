// The four sites of the ridge wind check (MEDI-905), at the coordinates and elevations (meters) of
// the benchmark sites in apps/api/config.yaml. `stations: false` is a site outside the US, where the
// National Weather Service has no stations: it gets model values only. Editing this file on main
// starts the workflow again.
export const SITES = [
  {
    id: "red-mountain-pass",
    name: "Red Mountain Pass, CO",
    latitude: 37.898,
    longitude: -107.713,
    elevation: 3358,
    stations: true,
  },
  {
    id: "alta",
    name: "Alta, UT",
    latitude: 40.588,
    longitude: -111.638,
    elevation: 2600,
    stations: true,
  },
  {
    id: "jackson-hole",
    name: "Jackson Hole, WY",
    latitude: 43.592,
    longitude: -110.849,
    elevation: 2550,
    stations: true,
  },
  {
    id: "rogers-pass",
    name: "Rogers Pass, BC",
    latitude: 51.3009,
    longitude: -117.5195,
    elevation: 1330,
    stations: false,
  },
];
