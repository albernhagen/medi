# Alberta's past daily snow water

Past years for working out Alberta's normal snowpack (MEDI-494). Alberta's own site gives only the last 5 days without a token.

- `daily-water-mm.csv`: one row per day, one column per station, snow water equivalent in mm to one decimal. An empty cell is a missing day, never 0.
- `stations.csv`: id, name, latitude, longitude and elevation in metres.

**Source.** Canadian historical Snow Water Equivalent dataset (CanSWE), version 8, 1928 to 2025, [doi:10.5281/zenodo.19075529](https://doi.org/10.5281/zenodo.19075529). Contains information licensed under the Open Government Licence - Canada. The readings come from Alberta Environment and Protected Areas.

**How it was made, 2026-12-30.** From `CanSWE-CanEEN_1928-2025_v8.csv` in the dataset's zip (SHA-256 `c27e49206448be6aab9f8750294f5a439eea0c2a16d018a7547f564472a6b5d8`), the rows with `type_mes` 2 (automatic snow pillow) and a `station_id` of `ALE-<id>P`, where `<id>` is an Alberta station whose current snow water the province publishes. `snw` (kg/m², the same as mm) is the value. The retired Akamina Pass pillow (`05AD803-OLD`) is left out.

**Checked for sensor glitches.** CanSWE's flag columns are empty for these stations, so impossible jumps were blanked, 93 of 123,754 readings. Going forward through each season (October 1 to September 30, starting from 0), a reading is blanked when it is below 0, more than 100 mm above the last kept reading, or more than 100 mm below it. Each extra day since that reading adds 20 mm to the allowed rise and 60 mm to the allowed fall. Example: Little Elbow Summit at 861 mm for 11 days in December 1984, after 136 mm in November. Smaller errors remain: the values are otherwise as published, so use medians and percentiles, and don't treat a single high or low as exact. Blanking changed no December to April median at the dates checked (December 15 and 29, February 15, April 15).

The record ends in July 2025: CanSWE adds a year each spring, and season 2025-26 is not in it. To refresh it, repeat these steps with the newer version.
