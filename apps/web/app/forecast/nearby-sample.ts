// Sample answers for the nearby stations and places tests (MEDI-306), in the API's shapes
// (docs/features/snow-stations.md, nearby-stations-and-places.md, snow-depth.md), round the sample
// forecast's point on Grand Mesa. Every value is made up.

const stationBody = (id: string, name: string, miles: number, change: object = {}) => ({
  id,
  network: "SNOTEL",
  name,
  elevationFeet: 10_000,
  distanceMiles: miles,
  latitude: 39.11539 + miles / 69,
  longitude: -107.6584,
  url: `https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=${id}`,
  date: "2026-12-29",
  readingAt: "2026-12-30T08:00:00Z",
  depthInches: 44,
  newSnow24hInches: 3,
  newSnow3dInches: 5,
  newSnow7dInches: 9,
  waterInches: 12.44,
  airTempF: 13.6,
  fetchedAt: "2026-12-29T15:00:00Z",
  ...change,
});

export const stationsBody = () => ({
  stations: [
    stationBody("1234", "Invented Mesa", 2.4),
    stationBody("5678", "Made Up Creek", 6, {
      date: "2026-12-27",
      readingAt: null,
      depthInches: 30,
      newSnow24hInches: null,
      airTempF: -4,
    }),
    stationBody("9012", "Quiet Park", 11, { depthInches: null, waterInches: null }),
  ],
  unavailable: [],
  sources: [{ network: "SNOTEL", name: "USDA NRCS SNOTEL", attribution: "", status: "ok" }],
});

export const placesBody = () => ({
  places: [
    {
      name: "Invented Peak",
      kind: "peak",
      latitude: 39.13,
      longitude: -107.64,
      elevationFeet: 11_234,
      distanceMiles: 1.4,
      bearingDegrees: 44,
    },
    {
      name: "Sample Pass",
      kind: "pass",
      latitude: 39.05,
      longitude: -107.66,
      elevationFeet: null,
      distanceMiles: 4.5,
      bearingDegrees: 181,
    },
  ],
});

/** The zone round the sample point, rated 3, and one off to the west with no rating. */
export const zonesBody = () => ({
  type: "FeatureCollection",
  features: [
    [-108, 3, "Grand Mesa"],
    [-110, null, "Far West"],
  ].map(([west, danger, zone]) => ({
    type: "Feature",
    id: String(zone),
    geometry: {
      type: "MultiPolygon",
      coordinates: [
        [
          [
            [Number(west), 38.5],
            [Number(west) + 1, 38.5],
            [Number(west) + 1, 39.5],
            [Number(west), 39.5],
            [Number(west), 38.5],
          ],
        ],
      ],
    },
    properties: { zone, center: "Colorado Avalanche Information Center", danger },
  })),
  sources: [{ name: "avalanche.org", url: "https://avalanche.org/", status: "ok" }],
});

/** 30 days ending Dec 29: Dec 29 not reported yet, Dec 12 missing, 44 in on Dec 28. */
export const depthBody = (id = "1234", name = "Invented Mesa") => ({
  station: {
    id,
    name,
    elevation: 10_000,
    latitude: 39.1,
    longitude: -107.6,
    distance: 0,
    url: `https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=${id}`,
  },
  days: Array.from({ length: 30 }, (_, i) => ({
    date: new Date(Date.UTC(2026, 10, 30 + i)).toISOString().slice(0, 10),
    depth: i === 29 || i === 12 ? null : i === 28 ? 44 : i === 21 ? 41 : 30 + i * 0.3,
  })),
});
