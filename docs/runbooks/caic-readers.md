# Choose who sees CAIC's full Regional Discussion

At most 3 accounts see the full text, on the page and in the daily email ([ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md)). CAIC's terms prohibit automated reading, so naming an account means accepting that risk for it. Everything here is done in the browser.

1. Open [Secret Manager](https://console.cloud.google.com/security/secret-manager), pick Medi's project and open `medi-caic-owner-email`.
2. Choose **New version**. Enter every email that should see the text, separated by commas, the owner's first: `owner@example.com,friend@example.com`. Use the addresses they sign in with. A new version replaces the old one, so leave out only the people who should lose access. Choose **Add new version**.
3. In GitHub, open **Actions**, **Deploy**, **Run workflow** on `main`. This makes every part read the new value at once; without it, each one picks the value up the next time it starts.
4. If the deploy fails at the API step, check the value: it can't have more than 3 emails or an entry that isn't one address. Fix it straight away with another new version, because the live API also refuses to start with a bad value.

The account must also be on the [invite list](../features/invites.md).

Taking an account off the list doesn't delete the copies of the text Medi has saved. To turn the text off for everyone and delete them, follow [Delete the saved copies](delete-caic-discussions.md).
