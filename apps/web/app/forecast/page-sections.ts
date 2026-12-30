// The forecast page's sections, in page order (MEDI-431). The "On this page" row links to each one
// the page has. A new section adds its link here, with its id on the section's element.

export interface PageSection {
  id: string;
  label: string;
}

export const PAGE_SECTIONS: readonly PageSection[] = [
  { id: "snow", label: "Snow" },
  { id: "avalanche", label: "Avalanche" },
  { id: "hourly", label: "Hourly" },
  { id: "discussion", label: "Discussion" },
  { id: "measured-depth", label: "Stations" },
  { id: "season-snowpack", label: "Snowpack" },
  { id: "forecast-accuracy", label: "Accuracy" },
  { id: "sources", label: "Sources" },
];
