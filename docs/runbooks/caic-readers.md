# Choose who sees CAIC's full Regional Discussion and avalanches

CAIC is the Colorado Avalanche Information Center. The same people get its full Regional Discussion on the forecast page. They also see the avalanches reported to it, in three places:

- The forecast page's "[Recent reports nearby](../features/avalanche-activity.md)" block shows facts, counts and links, and each report's title, zone and text. It reads `GET /avalanche/activity`.
- The [Areas map's](../features/areas-map.md) Avalanches layer shows each report's text, up to 1,000 bytes of it, on the card a press on a dot opens. It reads `GET /avalanche/map`.
- [Claude](../features/claude-avalanche-tools.md), when they have connected it, gets the avalanches near a place with each report's text, and the discussion.

The field reports without an avalanche are in the first and the third of these.

This page also says how to [start reading the avalanches again](#start-reading-the-avalanches-again) after CAIC refused Medi, how to [link older avalanches to their field reports](#link-avalanches-stored-before-field-reports), and how to [stop and delete them](#stop-and-delete-the-avalanches).

Use the switch on Medi's Admin page. It needs no deploy ([ADR-0239](../architecture/adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)). At most 3 people see the full text. CAIC's terms prohibit automated reading, so turning someone on means accepting that risk for them.

## On the Admin page

1. Open Areas, then "Admin". Only the owner sees that link.
2. Find the person under "Invited". If they aren't there, invite them first ([invites](../features/invites.md)).
3. Press "CAIC's full Regional Discussion and Colorado's reported avalanches: off". Read the question, then press "Turn on". They see the text within a minute.
4. To stop, press the same switch again. They get only the link within a minute.

If the page says the limit is 3 people, turn someone else off first. A person shown as "on. The server's settings decide this." has no switch: change them with the setting below.

## In the server's settings

The secret `medi-caic-owner-email` still works. It is for the owner's own account and for when the Admin page isn't available. Each email in it takes one of the 3 places. Everything here is done in the browser.

1. Open [Secret Manager](https://console.cloud.google.com/security/secret-manager), pick Medi's project and open `medi-caic-owner-email`.
2. Choose **New version**. Enter every email the setting should name, separated by commas, the owner's first: `owner@example.com,friend@example.com`. Use the addresses they sign in with. A new version replaces the old one, so leave out only the people the setting should stop naming. Choose **Add new version**.
3. In GitHub, open **Actions**, **Deploy**, **Run workflow** on `main`. This makes every part read the new value at once; without it, each one picks the value up the next time it starts.
4. If the deploy fails at the API step, check the value: it can't have more than 3 emails or an entry that isn't one address. Fix it straight away with another new version, because the live API also refuses to start with a bad value.
5. Look at the Admin page. Someone you took out of the setting may still be on by their switch: turn it off there. Someone who no longer has a place is shown as getting only the link for now.

An account the setting names must also be on the invite list to sign in.

Turning someone off, or taking them out of the setting, doesn't delete the copies of the text Medi has saved. To turn the text off for everyone and delete them, follow [Delete the saved copies](delete-caic-discussions.md).

Nor does it stop Medi from collecting CAIC's avalanches: that doesn't depend on who may see them. With nobody turned on, they are stored and shown to nobody.

## Start reading the avalanches again

When CAIC answers 401, 403 or 429, or its robots.txt disallows a feed, Medi stops asking for avalanches and field reports until a person says otherwise. The log line is `the avalanche source refused Medi`, and gives the reason. The Regional Discussion is read from another host and goes on, or pauses for a day, by itself.

1. Find out why first. Open https://api.avalanche.state.co.us/robots.txt. If it disallows `/api/`, or if CAIC wrote to Andy, don't go on: [stop and delete](#stop-and-delete-the-avalanches) instead. After a 429, wait at least a day.
2. Open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database, the `avalancheSources` collection and the `caic` document.
3. Delete the field `blockedAt`. Change nothing else. The document `caic_reports` beside it has no such field: this one covers both.
4. Check after the next run of the `medi-alerts` job, which starts at 10 and 40 minutes past each hour. Opening a page no longer starts a collection. Reload the document:
   - Between 5:10 AM and midnight in Denver, when `tries` is under 3 or `triedAt` is from an earlier day, and CAIC hasn't been read today, `collectedAt` is the time of that run.
   - Otherwise Medi reads CAIC at 5:10 AM the next morning. Check then.
   - If `blockedAt` is back, CAIC refused again: leave it.

To see what a collection did, open [Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-alerts`, and the logs of a run. `avalanche collection done` or `avalanche collection failed` names the source and the try. `avalanche backfill` gives the page of the history it reached.

## Link avalanches stored before field reports

Do this once, after the release that added field reports. Avalanches that Medi stored before it have no `reportId`. They join their field report only when both carry the same address of the original report. Otherwise Medi lists one event twice.

1. Wait for the first collection after that release, at 5:10 AM in Denver. In Firestore, check that `avalancheSources/caic_reports` has a `collectedAt`.
2. In `avalancheReports`, filter by `source` equal to `caic`. Look at avalanches from 1 October of this season or later that have no `reportId`. Compare each one's `url` with the `url` of its field report (ID starting `caic_report-`, about the same day and place). If the addresses are the same, stop here. If they differ, or are `https://avalanche.state.co.us/`, go on.
3. In the `avalancheSources/caic` document, note whether there is a `backfillDoneAt`. Then delete the fields `backfillPage`, `backfillEmptyAt` and `backfillDoneAt`. Change nothing else. Medi reads CAIC's avalanches again, newest first, 5 older pages a day.
4. Only if there was a `backfillDoneAt` in step 3: field reports go back only to 1 October, so nothing older is needed. The log line `avalanche backfill` with `source` `caic` gives each page's `oldest` day. Once that is before 1 October, add `backfillDoneAt` again, with the type **timestamp** and the time now. Without it, Medi reads CAIC's whole history again. If there was none, leave it: Medi was still reading the history and goes on by itself.

## Stop and delete the avalanches

Use this if CAIC objects to Medi keeping its records. The delete can't be undone.

1. **Stop at once.** In the same `caic` document, add the field `blockedAt` with the type **timestamp** and the time now. Another type doesn't work. Wait 2 minutes, for a collection that is already running. Medi asks CAIC nothing from now on, but may still make the map's lists from what it has stored; step 3 deletes them.
2. **Stop for good.** Open a PR that adds `MEDI_CAIC_COLLECT = "false"` to the `env` of `alert_check_settings` in `infra/prod/alertcheck.tf`. In the same PR, add `"MEDI_CAIC_COLLECT"` to the list of `alert_check_settings.env` keys in `infra/prod/tests/services.tftest.hcl`: the test names every setting of the job, so the required check fails without it. The `medi-alerts` job does the collecting, and collects when the setting isn't there. The setting of the same name in `infra/prod/services.tf` is the API's and no longer does anything. Approve its plan, merge it and approve the apply, as in [Deploys](deploys.md). The deploy starts after that. Step 1 keeps the collection stopped until then.
3. **Delete.** In Firestore, delete the whole `avalancheReports` collection from the menu next to its name. Check the name first. It also holds Avalanche Canada's reports, which Medi reads again by itself after the next step. **Wait 2 minutes** after the delete has finished, so that a list being made from those reports is done. Then delete the whole `avalancheSeasons` collection the same way: it holds the days, places and sizes of the same avalanches, for the map.
4. Delete the document `avalancheSources/avcan`, so that Avalanche Canada's history is read again from today back. Keep the `caic` document: it holds the stop.
5. Check: `avalancheReports` comes back with the next run of `medi-alerts` after 5:10 AM in Denver, at 10 or 40 minutes past the hour. Filter it by `source` equal to `caic`. There must be none, and no document in `avalancheSeasons` whose name starts with `caic_`.

The daily database backups still hold the records for 7 days. If you [restore one](alerts.md) from before, delete both collections again.

To collect again later, open a PR that takes `MEDI_CAIC_COLLECT` out of `infra/prod/alertcheck.tf` and out of the list of `alert_check_settings.env` keys in `infra/prod/tests/services.tftest.hcl`. With only the first, the required check fails. Once it is applied and deployed, delete the documents `caic` and `caic_reports`. Medi then reads the whole history of avalanches, and this season's field reports, again.
