import { afterEach, describe, expect, it, vi } from "vitest";
import { UNAVAILABLE_MESSAGE } from "../lib/location-lookup";
import { lookUpLocationAction } from "./actions";
import { INITIAL_STATE } from "./location-form";

function form(latitude: string, longitude: string) {
  const data = new FormData();
  data.set("latitude", latitude);
  data.set("longitude", longitude);
  return data;
}

const apiBody = {
  coordinates: { latitude: 39.1, longitude: -107.6 },
  elevation: { feet: 10000, meters: 3048 },
  location: { name: "Marble", county: "", state: "Colorado", country: "US", country_code: "us" },
  timeZone: "America/Denver",
};

describe("lookUpLocationAction", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
  });

  it("GivenMediApiUrl_WhenSubmitted_ThenCallsTheApiThereAndReturnsTheFoundPoint", async () => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn(async () => Response.json(apiBody));
    vi.stubGlobal("fetch", fetch);

    const state = await lookUpLocationAction(INITIAL_STATE, form("39.1", "-107.6"));

    expect(state.status).toBe("found");
    expect(fetch).toHaveBeenCalledWith(
      "http://api:8080/location/forecast-point?latitude=39.1&longitude=-107.6",
      expect.objectContaining({ cache: "no-store" }),
    );
  });

  it("GivenNoMediApiUrl_WhenSubmitted_ThenReturnsTheErrorStateWithoutFetching", async () => {
    vi.stubEnv("MEDI_API_URL", "");
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});

    const state = await lookUpLocationAction(INITIAL_STATE, form("39.1", "-107.6"));

    expect(state).toEqual({
      status: "error",
      input: { latitude: "39.1", longitude: "-107.6" },
      message: UNAVAILABLE_MESSAGE,
    });
    expect(fetch).not.toHaveBeenCalled();
    expect(console.error).toHaveBeenCalledWith(
      "[location lookup] MEDI_API_URL is not set; cannot call the API",
    );
  });

  it("GivenMissingFields_WhenSubmitted_ThenReturnsInvalidWithoutFetching", async () => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);

    const state = await lookUpLocationAction(INITIAL_STATE, new FormData());

    expect(state.status).toBe("invalid");
    expect(fetch).not.toHaveBeenCalled();
  });
});
