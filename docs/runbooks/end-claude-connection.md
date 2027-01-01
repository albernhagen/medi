# End someone's Claude connection

Use this when a token Claude holds for someone may have leaked, and the person should stay invited. It deletes their tokens from Medi's database, so nobody can use them. Medi has no button for this yet ([R-MEDI-830](../security/risks/R-MEDI-830.md)). Everything here is done in the browser. The delete can't be undone, but the person can connect Claude again.

If the person should lose Medi altogether, take them off the invite list instead: that stops Claude within a minute. Before you invite them again, do the steps below.

## Delete the tokens

1. Open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database and the `mcpGrants` collection.
2. Filter the collection: field `email`, condition `==`, type string, value the address the person signs in with. If nothing is found, try the address in lower case.
3. Open one result and copy its `userId`. Filter again with field `userId` and that value. This also finds tokens made under an earlier address.
4. Delete every result whose ID starts with `refresh-`. Do these first, because they make new access tokens. Check the `userId` on each before you delete it: the other documents are other people's connections.
5. Delete every result whose ID starts with `code-`, then every one that starts with `access-`. One whose `expiresAt` is in the past is dead already and can stay.
6. Check: reload the page and filter by the same `userId` again. No `refresh-` document may be left, and no other one with an `expiresAt` in the future. If there is one, a code or token was used while you worked: repeat steps 4 and 5.

It works from the next call, because Medi reads the database on each one.

**If you can't tell which documents are the person's,** delete the whole `mcpGrants` collection from the menu next to its name. It holds only Claude's codes and tokens. Everyone who uses Claude with Medi must then connect again. Delete no other collection.

## Check that it worked

Ask the person to use Medi in Claude, for example "Who am I signed in as in Medi?". Medi answers that call with 401, so Claude must ask them to connect again. If it answers with their email instead, an access token is left: go back to step 6.

Then ask them to look at their Areas page. Claude can add areas ([R-MEDI-835](../security/risks/R-MEDI-835.md)), so whoever had the token may have added some. The person deletes any they don't know.

## Backups

The daily database backups still hold the deleted tokens until they expire, 7 days after each was made. If you [restore one](alerts.md) from before the delete, do these steps again.
