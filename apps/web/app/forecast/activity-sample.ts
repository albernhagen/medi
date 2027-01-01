// A made-up GET /avalanche/activity answer for the tests (MEDI-693), in the API's shape.

const SOURCES = [
  {
    id: "avcan",
    name: "Avalanche Canada Mountain Information Network",
    url: "https://avalanche.ca/min",
    status: "ok",
    collectedAt: "2026-02-20T17:50:00Z",
  },
  {
    id: "caic",
    name: "Colorado Avalanche Information Center",
    url: "https://avalanche.state.co.us",
    status: "ok",
    collectedAt: "2026-02-20T17:45:00Z",
  },
];

export const avalancheBody = (change: object = {}) => ({
  size: 2,
  relativeSize: null,
  trigger: "natural",
  type: "slab",
  problem: "stormSlab",
  aspects: ["N"],
  elevations: ["nearTreeline"],
  ...change,
});

/** One report with the avalanches given; its words are a stranger's, with HTML in them. */
export const reportBody = (n: number, avalanches: object[], change: object = {}) => ({
  source: "caic",
  id: `r${n}`,
  url: `https://avalanche.state.co.us/invented/${n}`,
  date: `2026-02-${String(20 - n).padStart(2, "0")}`,
  latitude: 39.1,
  longitude: -107.6,
  distanceMiles: 2.24 + n,
  title: "<img src=x onerror=alert(1)>",
  region: "<b>Somewhere</b>",
  text: "<script>alert(1)</script> met Jane Invented",
  sawAvalanche: avalanches.length > 0,
  instability: [] as { sign: string; strength: string }[],
  weakLayers: "",
  approximateLocation: false,
  caught: null,
  killed: null,
  incident: false,
  avalanches,
  ...change,
});

interface Avalanche {
  size: number | null;
  trigger: string;
  aspects: string[];
  elevations: string[];
}

/** The answer over these reports, counted as the API counts them. */
export function activityBody(
  reports: { avalanches: object[] }[],
  { days = 7, sources = SOURCES as object[] } = {},
) {
  const all = reports.flatMap((r) => r.avalanches) as Avalanche[];
  const cells = new Map<string, { aspect: string; elevation: string; count: number }>();
  for (const a of all) {
    for (const aspect of a.aspects.length > 0 ? a.aspects : ["unknown"]) {
      for (const elevation of a.elevations.length > 0 ? a.elevations : ["unknown"]) {
        const cell = cells.get(aspect + elevation) ?? { aspect, elevation, count: 0 };
        cells.set(aspect + elevation, { ...cell, count: cell.count + 1 });
      }
    }
  }
  const sizes = all.flatMap((a) => a.size ?? []);
  // A CAIC avalanche record with no field report is an entry the API doesn't count as one.
  const fieldReports = (reports as ReturnType<typeof reportBody>[]).filter(
    (r) =>
      r.source !== "caic" || r.id.startsWith("report-") || r.text || (r.instability?.length ?? 0),
  );
  const noted = (sign: string) =>
    fieldReports.filter((r) => r.instability?.some((s) => s.sign === sign)).length;
  return {
    days,
    radiusKm: 50,
    reports,
    total: reports.length,
    summary: {
      avalanches: all.length,
      largestSize: sizes.length > 0 ? Math.max(...sizes) : null,
      personTriggered: all.filter((a) => a.trigger === "person").length,
      rose: [...cells.values()],
      reports: fieldReports.length,
      reportsWithCracking: noted("cracking"),
      reportsWithCollapsing: noted("collapsing"),
    },
    sources,
  };
}

/** Six avalanches, most on north to east slopes near treeline: the ticket's own example. */
export const sixAvalanches = () => [
  reportBody(1, [avalancheBody({ size: 2.5, trigger: "person" })]),
  reportBody(2, [avalancheBody({ aspects: ["NE"] }), avalancheBody({ aspects: ["E"], size: 1 })]),
  reportBody(3, [avalancheBody({ aspects: ["E"], trigger: "person" })]),
  reportBody(4, []),
  reportBody(5, [avalancheBody({ aspects: ["SW"], elevations: ["aboveTreeline"] })]),
  reportBody(6, [
    avalancheBody({ size: null, trigger: "unknown", aspects: [], elevations: ["belowTreeline"] }),
  ]),
];

export const sourceBody = (change: object = {}) => ({ ...SOURCES[0], ...change });
