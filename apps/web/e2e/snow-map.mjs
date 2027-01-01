// The stand-in API's snow for the Maps view (MEDI-811): made-up pictures, numbers and stations. Like the
// real analysis it has nothing past 54 degrees north, and its cells are about 1 km.
import { Buffer } from "node:buffer";
import { crc32, deflateSync } from "node:zlib";

const SIZE = 1024;
const TOP = 54;
const CELL_DEGREES = 0.01;
/** Where each depth colour starts, in inches, and the colour (docs/features/snow-map.md). */
const STEPS = [
  [0.39, 0xabc1bf],
  [2, 0x66c1c4],
  [3.9, 0x63a9cb],
  [9.8, 0x5079c8],
  [20, 0x3c3fc2],
  [39, 0x5720c3],
  [59, 0x7d01bb],
  [98, 0xb404b1],
];
const WATER_SHARE = 0.3;

/** Made-up inches of snow: 0 to about 110, in hills a few miles across. Null where there is no data. */
function depthAt(latitude, longitude) {
  if (latitude > TOP) return null;
  const hills = Math.sin(latitude * 31) * Math.cos(longitude * 27) + Math.sin(longitude * 11);
  return Math.max(0, 34 + 38 * hills);
}

function chunk(type, data) {
  const body = Buffer.concat([Buffer.from(type, "latin1"), data]);
  const out = Buffer.alloc(body.length + 8);
  out.writeUInt32BE(data.length, 0);
  body.copy(out, 4);
  out.writeUInt32BE(crc32(body), body.length + 4);
  return out;
}

/** GET /snow/map/{layer}/{z}/{x}/{y}: a PNG with a palette, its first colour clear. */
export function snowTile(z, x, y) {
  const rows = Buffer.alloc(SIZE * (SIZE + 1));
  const across = 2 ** z * SIZE;
  const cell = (degrees) => Math.round(degrees / CELL_DEGREES) * CELL_DEGREES;
  for (let j = 0; j < SIZE; j++) {
    const turn = Math.PI * (1 - (2 * (y * SIZE + j)) / across);
    const latitude = cell((Math.atan(Math.sinh(turn)) * 180) / Math.PI);
    for (let i = 0; i < SIZE; i++) {
      const depth = depthAt(latitude, cell(((x * SIZE + i) / across) * 360 - 180)) ?? 0;
      rows[j * (SIZE + 1) + 1 + i] = STEPS.filter(([from]) => depth >= from).length;
    }
  }
  const header = Buffer.alloc(13);
  header.writeUInt32BE(SIZE, 0);
  header.writeUInt32BE(SIZE, 4);
  header.set([8, 3, 0, 0, 0], 8);
  const colours = STEPS.flatMap(([, rgb]) => [rgb >> 16, (rgb >> 8) & 255, rgb & 255]);
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", header),
    chunk("PLTE", Buffer.from([0, 0, 0, ...colours])),
    chunk("tRNS", Buffer.from([0])),
    chunk("IDAT", deflateSync(rows)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

/** GET /snow/map/point: the same snow, for noon UTC of the day. */
export function snowPointAnswer(now, query) {
  const depth = depthAt(Number(query.get("latitude")), Number(query.get("longitude")));
  const inches = (share) => (depth === null ? null : Number((depth * share).toFixed(2)));
  const at = `${now.toISOString().slice(0, 10)}T00:00:00Z`;
  return {
    depthInches: inches(1),
    waterInches: inches(WATER_SHARE),
    depthValidAt: at,
    waterValidAt: at,
    units: { snow: "in" },
    source: { name: "NOAA (made up)", url: "https://www.nohrsc.noaa.gov/nsa/" },
  };
}

/** Made-up stations round a point: north and east in miles, then what they measured. */
const AROUND = [
  ["North Bowl", 0.9, 0.4, 48, 4],
  ["Cabin Creek", -4.2, -5.1, 31, 2],
  ["Long Lake", 5.5, 6.8, 57, null],
  ["Aspen Flat", -8.9, 7.2, null, null],
  ["Far Ridge", 21, -18, 64, 6],
];

/** GET /snow/stations/map. */
export function mapStationsAnswer(now, query) {
  const latitude = Number(query.get("latitude"));
  const longitude = Number(query.get("longitude"));
  const date = now.toISOString().slice(0, 10);
  return {
    stations: AROUND.map(([name, north, east, depthInches, newSnow24hInches], i) => ({
      id: String(900 + i),
      network: "SNOTEL",
      name,
      latitude: latitude + north / 69,
      longitude: longitude + east / (69 * Math.cos((latitude * Math.PI) / 180)),
      elevationFeet: 10_200 + 350 * i,
      distanceMiles: Number(Math.hypot(north, east).toFixed(1)),
      depthInches,
      newSnow24hInches,
      waterInches: depthInches === null ? null : depthInches * 0.27,
      date,
      url: `https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=${900 + i}`,
    })),
    units: { snow: "in", elevation: "ft", distance: "mi" },
    sources: [
      {
        network: "SNOTEL",
        name: "USDA NRCS SNOTEL",
        url: "https://wcc.sc.egov.usda.gov/",
        attribution: "",
        status: "ok",
      },
    ],
  };
}
