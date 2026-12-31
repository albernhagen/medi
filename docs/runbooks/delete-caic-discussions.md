# Delete the saved copies of CAIC's Regional Discussion

Use this if the Colorado Avalanche Information Center (CAIC) objects to Medi keeping its text. Medi saves a copy of each region's discussion for good, in the database collection `regionalDiscussions` ([ADR-0257](../architecture/adr/0257-keep-caic-regional-discussions.md)). Stop the saving first: otherwise the next time Medi fetches the text it writes new copies. Everything here is done in the browser. The delete can't be undone.

## Stop saving

This also turns off the live text for everyone. Each account then sees only the link to CAIC's site, and Medi asks CAIC nothing.

1. Open [Secret Manager](https://console.cloud.google.com/security/secret-manager), pick Medi's project and open `medi-caic-owner-email`.
2. Choose **New version**, enter a single comma (`,`) as the value and choose **Add new version**. A comma names nobody. Don't disable or destroy the versions instead: the API and the digest job can't start without a value.
3. In GitHub, open **Actions**, **Deploy**, **Run workflow** on `main`, and wait until it has succeeded. A failed deploy puts the old API back. Until then the running API still has the old list and can save.
4. Check: sign in to Medi with an account that saw the text and open a forecast in Colorado. The avalanche section shows only the link to CAIC. If the text still shows, the deploy didn't take effect: don't go on.

## Delete the copies

1. Open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database and the `regionalDiscussions` collection.
2. Check the collection's name again. In the menu next to it, choose to delete the collection, and confirm. Delete nothing else: the other collections hold people's saved areas and invites.
3. Check: reload the page. `regionalDiscussions` is no longer in the list of collections. If it is still there, wait a minute and reload; a large delete takes time.
4. Open a Colorado forecast in Medi again, then reload Firestore. The collection must not come back. If it does, saving is still on: repeat "Stop saving".

## Backups

The daily database backups still hold the copies until they expire, 7 days after each was made. If you [restore one](alerts.md) from before the delete, delete the collection again.

## Turn it back on

Naming an account again ([Choose who sees the text](caic-readers.md)) turns on both the live text and the saving. No setting shows the text without saving it; that needs a code change.
