// The latitude and longitude form. A plain GET form to /forecast, so it works without JavaScript
// and the point stays in the address. The home page and /forecast without a point both show it.
import type { LookupInput } from "../lib/location-lookup";

export function PointForm({
  input = { latitude: "", longitude: "" },
  errors = {},
}: {
  input?: LookupInput;
  errors?: { latitude?: string; longitude?: string };
}) {
  return (
    <form action="/forecast" method="get" className="lookup" noValidate>
      <div className="field">
        <label htmlFor="latitude">Latitude</label>
        <input
          id="latitude"
          name="latitude"
          inputMode="decimal"
          autoComplete="off"
          placeholder="39.115"
          defaultValue={input.latitude}
          aria-invalid={errors.latitude ? true : undefined}
          aria-describedby={errors.latitude ? "latitude-error" : undefined}
        />
        {errors.latitude && (
          <p id="latitude-error" className="error">
            {errors.latitude}
          </p>
        )}
      </div>
      <div className="field">
        <label htmlFor="longitude">Longitude</label>
        <input
          id="longitude"
          name="longitude"
          inputMode="decimal"
          autoComplete="off"
          placeholder="-107.658"
          defaultValue={input.longitude}
          aria-invalid={errors.longitude ? true : undefined}
          aria-describedby={errors.longitude ? "longitude-error" : undefined}
        />
        {errors.longitude && (
          <p id="longitude-error" className="error">
            {errors.longitude}
          </p>
        )}
      </div>
      <button type="submit">Show forecast</button>
    </form>
  );
}
