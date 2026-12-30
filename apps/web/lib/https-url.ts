/**
 * The value when it is a string that parses as an https URL, else undefined. Every link the page
 * builds from an outside answer passes through this before it goes in an href.
 */
export function httpsUrl(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  try {
    return new URL(value).protocol === "https:" ? value : undefined;
  } catch {
    return undefined;
  }
}
