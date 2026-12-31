# Avalanche Canada sample reports

Made-up public reports in the two shapes `GET https://api.avalanche.ca/min/submissions` answers with. The tests, the made-up-data stack's stand-in and `mockseed -avalanche-reports` read them; nothing here was written by a real person.

- `current_shape.json`: the shape the API uses now, with `date` and `avalanches`.
- `older_shape.json`: the shape seen for 2016 to 2024, with `datetime` and `observations`. The field names inside `observations.avalanche` and the elevation band codes `btl`, `tln` and `alp` match real answers for 2024-01-01 to 2024-01-08 (MEDI-822). The sample's values are invented, and its `triggerType` and `avalancheCharacter` ones are spelled differently from the codes in those answers. Answers from before 2024 were not checked.

The user ID, username and photo are there so a test can show that Medi drops them. Never commit a recorded answer: it names the people who posted.

`Answer` in `../avcanlogtest.go` moves every date by the days since `SampleDay`, so the newest report is always yesterday's.
