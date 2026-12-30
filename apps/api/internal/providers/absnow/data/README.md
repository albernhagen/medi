# Alberta's past daily snow water

Past years for working out Alberta's normal snowpack (MEDI-494). Alberta's own site gives only the last 5 days without a token.

- `daily-water-mm.csv`: one row per day, one column per station, snow water equivalent in mm to one decimal. An empty cell is a missing day, never 0.
- `stations.csv`: id, name, latitude, longitude and elevation in metres.

**Source.** Canadian historical Snow Water Equivalent dataset (CanSWE), version 8, 1928 to 2025, [doi:10.5281/zenodo.19075529](https://doi.org/10.5281/zenodo.19075529). Contains information licensed under the Open Government Licence - Canada. The readings come from Alberta Environment and Protected Areas.

**How it was made, 2026-12-30.** From `CanSWE-CanEEN_1928-2025_v8.csv` in the dataset's zip (SHA-256 `c27e49206448be6aab9f8750294f5a439eea0c2a16d018a7547f564472a6b5d8`), the rows with `type_mes` 2 (automatic snow pillow) and a `station_id` of `ALE-<id>P`, where `<id>` is an Alberta station whose current snow water the province publishes. `snw` (kg/m², the same as mm) is the value. The retired Akamina Pass pillow (`05AD803-OLD`) is left out.

The record ends in July 2025: CanSWE adds a year each spring, and season 2025-26 is not in it. To refresh it, repeat these steps with the newer version.
