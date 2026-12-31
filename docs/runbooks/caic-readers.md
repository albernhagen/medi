# Choose who sees CAIC's full Regional Discussion

Use the switch on Medi's Admin page. It needs no deploy ([ADR-0239](../architecture/adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)). At most 3 people see the full text. CAIC's terms prohibit automated reading, so turning someone on means accepting that risk for them.

## On the Admin page

1. Open Areas, then "Admin". Only the owner sees that link.
2. Find the person under "Invited". If they aren't there, invite them first ([invites](../features/invites.md)).
3. Press "CAIC's full Regional Discussion: off". Read the question, then press "Turn on". They see the text within a minute.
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
