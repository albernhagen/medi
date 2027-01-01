// Sample answers for the Maps view's tests (MEDI-811), in the API's shapes (docs/features/snow-map.md,
// snow-stations-map.md), round the sample forecast's point on Grand Mesa. Every value is made up.

export const snowPointBody = (change: object = {}) => ({
  depthInches: 34.25,
  waterInches: 11.73,
  depthValidAt: "2026-12-31T12:00:00Z",
  waterValidAt: "2026-12-30T12:00:00Z",
  units: { snow: "in" },
  source: { name: "NOAA NOHRSC", url: "https://www.nohrsc.noaa.gov/nsa/" },
  ...change,
});

const station = (id: string, name: string, miles: number, change: object = {}) => ({
  id,
  network: "SNOTEL",
  name,
  latitude: 39.11539 + miles / 69,
  longitude: -107.6584,
  elevationFeet: 10_000,
  distanceMiles: miles,
  depthInches: 44,
  newSnow24hInches: 3,
  waterInches: 12.44,
  date: "2026-12-30",
  url: `https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=${id}`,
  ...change,
});

export const mapStationsBody = () => ({
  stations: [
    station("1234", "Invented Mesa", 1.4),
    station("5678", "Made Up Creek", 6, { depthInches: 30, newSnow24hInches: null }),
    station("9012", "Quiet Park", 11, { depthInches: null, elevationFeet: null }),
  ],
  units: { snow: "in", elevation: "ft", distance: "mi" },
  sources: [{ network: "SNOTEL", name: "USDA NRCS SNOTEL", attribution: "", status: "ok" }],
});
