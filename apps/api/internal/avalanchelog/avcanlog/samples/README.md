# Avalanche Canada sample reports

Made-up public reports in the two shapes `GET https://api.avalanche.ca/min/submissions` answers with. The local stack and the tests read them; nothing here was written by a real person.

- `current_shape.json`: the shape the API uses now, with `date` and `avalanches`.
- `older_shape.json`: the shape seen for 2016 to 2024, with `datetime` and `observations`. The names inside `observations.avalanche` are the older report form's and were not checked against a real answer.

The user ID, username and photo are there so a test can show that Medi drops them. Never commit a recorded answer: it names the people who posted.

`Samples` in `../samples.go` moves every date by the days since `SampleDay`, so the newest report is always yesterday's. The folder is not called `testdata` because `apps/api/.dockerignore` keeps those out of the image, which embeds these files.
