# Avalanche history samples

Answers from avalanche.org and Avalanche Canada, read by the tests and by `digest -avalanche-samples`.

- `nac_map_layer.json`: recorded 2026-02-19, cut to one zone each of two centers. Each outline is cut to a triangle.
- `nac_products_CAIC.json`, `nac_product_186689.json`: Colorado's forecast of 2026-12-06, from the answers quoted in MEDI-674. The bottom line was cut there. The second file is the first one's item plus the problem quoted from the answer by ID.
- `avcan_products.json`: recorded 2026-12-29, cut to 5 of 25 zones, each one whole.
- `avcan_areas.json`: recorded 2026-12-29, cut to the outlines of those 5 zones.

`TestCaptureSnapshots` in `cmd/snapshot` records Colorado's two files again. Then set `SampleTime` in `recorded.go` to the time of the recording, delete the old `nac_product_<id>.json`, and fix the tests that name its values.
