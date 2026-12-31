# Choose who sees CAIC's data, and stop collecting it

The Colorado Avalanche Information Center (CAIC) publishes a Regional Discussion and a feed of reported avalanches. At most 3 accounts see them in Medi: the discussion's full text on the page ([ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md)), and the avalanches in the API's answers ([ADR-0318](../architecture/adr/0318-caic-avalanches-for-caic-readers.md)). CAIC's terms prohibit automated reading, so naming an account means accepting that risk for it. Everything here is done in the browser.

## Choose the accounts

1. Open [Secret Manager](https://console.cloud.google.com/security/secret-manager), pick Medi's project and open `medi-caic-owner-email`.
2. Choose **New version**. Enter every email that should see the text, separated by commas, the owner's first: `owner@example.com,friend@example.com`. Use the addresses they sign in with. A new version replaces the old one, so leave out only the people who should lose access. Choose **Add new version**.
3. In GitHub, open **Actions**, **Deploy**, **Run workflow** on `main`. This makes every part read the new value at once; without it, each one picks the value up the next time it starts.
4. If the deploy fails at the API step, check the value: it can't have more than 3 emails or an entry that isn't one address. Fix it straight away with another new version, because the live API also refuses to start with a bad value.

The account must also be on the [invite list](../features/invites.md).

Taking an account off the list doesn't delete the copies of the text Medi has saved. To turn the text off for everyone and delete them, follow [Delete the saved copies](delete-caic-discussions.md).

This list only decides who sees the data. With nobody on it, Medi still collects and stores CAIC's avalanches and shows them to nobody.

## When CAIC blocks Medi

When CAIC's avalanche feed answers 401, 403 or 429, or its robots.txt disallows the feed, Medi stops asking for avalanches. The API's log has `avalanche source blocked`. Readers still get what is stored, marked `stale`. Medi never starts again by itself.

1. Find out why. Search the API's log in [Cloud Logging](https://console.cloud.google.com/logs) for `avalanche collection failed` with the source `caic`: the error names the status or robots.txt. Then open `https://api.avalanche.state.co.us/robots.txt`.
2. If CAIC doesn't want the feed read, leave it blocked and follow "Stop collecting" below.
3. If it was a mistake or has passed, open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database, the collection `avalancheSources` and the document `caic`.
4. Delete the field `blockedAt`. Change nothing else.
5. Check: Medi tries again at the next request for avalanche activity near Colorado that comes at least 30 minutes after the last try. After it, `collectedAt` in the same document is new and `blockedAt` hasn't come back.

## When the history stops early

Medi reads CAIC's older avalanches page by page, back to October 1, 2010. In the API's log in [Cloud Logging](https://console.cloud.google.com/logs), `avalanche backfill page` has a `page` that goes up from one collection to the next. When it is done, `backfilledTo` in `avalancheSources/caic` is `2010-10-01`. If it isn't done and the page hasn't gone up for a day while people read points near Colorado, ask for a change.

When a page is empty and still is a day later, Medi takes it as the end. The log then has `avalanche backfill ended at an empty page`, or `avalanche gap ended at an empty page` for recent days it was catching up on, and `reached` is the oldest day it read. If CAIC has avalanches from before that day:

1. Open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database, the collection `avalancheSources` and the document `caic`.
2. Delete the field `backfillVersion`. Change nothing else. The next collection starts again from the newest page. Stored avalanches stay.
3. If it ends at about the same day again, CAIC has stopped giving older pages. Ask for a change.

## Stop collecting

1. Ask for a change that sets `MEDI_CAIC_COLLECT` to `"false"` for the API in `infra/prod/services.tf`. It isn't a secret and has nothing to do with the list of accounts. To stop at once, before that is deployed, add a field `blockedAt` of type timestamp, with the time now, to `avalancheSources/caic` in Firestore.
2. Stored avalanches stay, and the named accounts still see them. To hide them from everyone, name nobody (step 2 of [Stop saving](delete-caic-discussions.md#stop-saving)); this also turns off the Regional Discussion.

If CAIC wants its avalanches deleted, stop collecting first. The records are the documents in `avalancheReports` whose `source` is `caic`. There can be tens of thousands, next to Avalanche Canada's in the same collection, and the Firestore page can't delete a filtered set. Ask for a change that deletes them; don't delete the collection. The daily backups hold them for 7 more days.
