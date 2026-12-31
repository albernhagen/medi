# CAIC sample avalanches

Invented records in the shape `GET https://api.avalanche.state.co.us/api/v2/avalanche_observations` answers with. The real field names and codes, but no real avalanche, place description or person. The tests and the made-up-data stack's stand-in read them.

They include one record dated too far ahead, one without coordinates and one that isn't approved: Medi must drop all three. The observer's name is there so a test can show that Medi drops it.

Never commit a real CAIC record: CAIC's terms don't allow reuse, and this repo is public.

`Answer` in `../caiclogtest.go` moves every date by the days since `SampleDay`.
