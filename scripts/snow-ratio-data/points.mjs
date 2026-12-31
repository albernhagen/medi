// The 12 mountain points for the snow ratio fit (MEDI-470, for MEDI-337). Seven inland, five maritime.
// Schweitzer Basin, Mt Hood and Snowslide Canyon are where the review found the temperature curve
// too high. `heldOut: true` points stay out of the fit and are used only to check it. Coordinates are
// near each site's upper mountain; elevation is in meters and is sent to Open-Meteo so it adjusts
// temperature to that height. Snowslide Canyon uses the place and elevation (9720 ft) of SNOTEL
// station 927 (927:AZ:SNTL, Coconino County, Arizona) from the NRCS station service. Editing this
// file on main starts the workflow again.
export const POINTS = [
  // Maritime
  {
    id: "schweitzer-basin",
    name: "Schweitzer Basin, ID",
    climate: "maritime",
    latitude: 48.368,
    longitude: -116.623,
    elevation: 1830,
    heldOut: false,
  },
  {
    id: "mt-hood",
    name: "Mt Hood (Timberline), OR",
    climate: "maritime",
    latitude: 45.331,
    longitude: -121.711,
    elevation: 1830,
    heldOut: false,
  },
  {
    id: "palisades-tahoe",
    name: "Palisades Tahoe, CA",
    climate: "maritime",
    latitude: 39.197,
    longitude: -120.235,
    elevation: 2400,
    heldOut: false,
  },
  {
    id: "stevens-pass",
    name: "Stevens Pass, WA",
    climate: "maritime",
    latitude: 47.745,
    longitude: -121.089,
    elevation: 1240,
    heldOut: true,
  },
  {
    id: "mt-baker",
    name: "Mt Baker Ski Area, WA",
    climate: "maritime",
    latitude: 48.857,
    longitude: -121.673,
    elevation: 1280,
    heldOut: true,
  },
  // Inland
  {
    id: "snowslide-canyon",
    name: "Snowslide Canyon, AZ",
    climate: "inland",
    latitude: 35.342,
    longitude: -111.651,
    elevation: 2963,
    heldOut: false,
  },
  {
    id: "red-mountain-pass",
    name: "Red Mountain Pass, CO",
    climate: "inland",
    latitude: 37.898,
    longitude: -107.713,
    elevation: 3358,
    heldOut: false,
  },
  {
    id: "berthoud-summit",
    name: "Berthoud Summit, CO",
    climate: "inland",
    latitude: 39.798,
    longitude: -105.777,
    elevation: 3446,
    heldOut: false,
  },
  {
    id: "alta",
    name: "Alta, UT",
    climate: "inland",
    latitude: 40.588,
    longitude: -111.638,
    elevation: 2600,
    heldOut: false,
  },
  {
    id: "teton-pass",
    name: "Teton Pass, WY",
    climate: "inland",
    latitude: 43.497,
    longitude: -110.951,
    elevation: 2560,
    heldOut: false,
  },
  {
    id: "wolf-creek-pass",
    name: "Wolf Creek Pass, CO",
    climate: "inland",
    latitude: 37.48,
    longitude: -106.8,
    elevation: 3300,
    heldOut: true,
  },
  {
    id: "big-sky",
    name: "Big Sky, MT",
    climate: "inland",
    latitude: 45.284,
    longitude: -111.401,
    elevation: 2300,
    heldOut: true,
  },
];
