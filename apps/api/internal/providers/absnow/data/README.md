# Alberta's past daily snow water

Past years for working out Alberta's normal snowpack (MEDI-494). Alberta's own site gives only the last 5 days without a token.

- `daily-water-mm.csv`: one row per day, one column per station, snow water equivalent in mm to one decimal. An empty cell is a missing day, never 0.
- `stations.csv`: id, name, latitude, longitude and elevation in metres.

**Source.** Canadian historical Snow Water Equivalent dataset (CanSWE), version 8, 1928 to 2025, [doi:10.5281/zenodo.19075529](https://doi.org/10.5281/zenodo.19075529). Contains information licensed under the Open Government Licence - Canada. The readings come from Alberta Environment and Protected Areas.

**How it was made, 2026-12-30.** From `CanSWE-CanEEN_1928-2025_v8.csv` in the dataset's zip (SHA-256 `c27e49206448be6aab9f8750294f5a439eea0c2a16d018a7547f564472a6b5d8`), the rows with `type_mes` 2 (automatic snow pillow) and a `station_id` of `ALE-<id>P`, where `<id>` is an Alberta station whose current snow water the province publishes. `snw` (kg/m², the same as mm) is the value. The retired Akamina Pass pillow (`05AD803-OLD`) is left out.

**Checked for sensor glitches.** CanSWE's flag columns are empty for these stations, so impossible jumps were blanked: 100 of 123,754 readings, in the six runs below. Going forward through a station's whole record, a reading is blanked when it is below 0, more than 150 mm above the last kept reading, or more than 150 mm below it. Each extra day since that reading adds 60 mm to the allowed fall, and 20 mm to the allowed rise when the day is in October to May. June to September add nothing to the rise, so a long summer glitch stays blank.

| Station                       | Days                    | Readings | Before the jump | Highest blanked |
| ----------------------------- | ----------------------- | -------- | --------------- | --------------- |
| 05BB803 Sunshine Village      | 1984-06-16              | 1        | 327.8 mm        | 0 mm            |
| 05BJ805 Little Elbow Summit   | 1984-12-18 to 12-28     | 11       | 135.8 mm        | 863 mm          |
| 05BJ805 Little Elbow Summit   | 1989-07-19 to 07-31     | 13       | 394.9 mm        | 935 mm          |
| 05DB802 Limestone Ridge       | 1989-07-01 to 07-31     | 31       | 0 mm            | 939 mm          |
| 05BL811 Lost Creek South      | 1991-07-02 to 08-11     | 41       | 48.5 mm         | 927.3 mm        |
| 05BL812 Mount Odlum           | 2016-04-28 to 04-30     | 3        | 331 mm          | 169.1 mm        |

Kept on purpose: the rise of June 8 to 12, 2002 at Gardiner Creek (677 to 942 mm), which five other stations show too, and the snow of late September 2019. Smaller errors remain, such as South Racehorse Creek standing near 165 mm through August 2015. The values are otherwise as published, so use medians and percentiles, and don't treat a single high or low as exact.

The record ends in July 2025: CanSWE adds a year each spring, and season 2025-26 is not in it. To refresh it, repeat these steps with the newer version.
