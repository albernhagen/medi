---
title: The owner picks who reads CAIC's Regional Discussion on the Admin page
status: proposed
date: 2026-12-31
---

# ADR-0239: The owner picks who reads CAIC's Regional Discussion on the Admin page

Amends [ADR-0144](0144-caic-regional-discussion-for-named-accounts.md): its setting stays, and the owner's stored choices now count beside it. That ADR turned down a flag on each invite; this one adds it.

## Context

Up to 3 accounts read the full Regional Discussion of the Colorado Avalanche Information Center (CAIC). Everyone else gets a link. Naming an account took a new version of a Google Cloud secret and a deploy. The owner now has an Admin page that lists everyone invited, so the choice belongs there (MEDI-607).

CAIC's terms prohibit automated reading. Andy accepted that risk for Andy's own account and one second account. Each further reader extends it.

## Decision

- **One field, `readsCaicDiscussion`, on the person's document in `invites`.** A missing or odd value means off. Removing the person deletes it, so inviting them again starts at off.
- **A person reads the text when `MEDI_CAIC_OWNEREMAIL` names them or the owner chose them.** For someone the setting names, the page shows "on" with no switch, and the API refuses a change (409 `caic_setting`).
- **At most 3 readers in all.** Everyone the setting names takes a place, invited or not. The API refuses to turn on a fourth (409 `caic_limit`).
- **The limit is applied again when someone reads.** The setting can grow after the choices, and two choices can be made at the same moment. People the setting names come first, then the chosen ones by email, until there are 3. Anyone past that gets the link, and the page says so.
- **Turning someone on asks first**, with one sentence saying that CAIC's terms prohibit automated reading and that this accepts the risk for one more person. Turning off doesn't ask.
- **`POST /invites/caic-discussion` makes the change**, behind the same owner check as the other invite routes ([ADR-0149](0149-the-owner-manages-invites-on-the-site.md)).
- **The API remembers the choices for 60 seconds at most**, like the invite check. When it can't read them, anyone the setting doesn't name gets the link, and the failure is logged with no address.

## Alternatives

- **Using the entry the sign-in check already read:** saves a read, but it holds one person, so it can't apply the limit when someone reads.
- **A Firestore transaction for the limit:** stops two choices racing, but not a setting that grew later. Applying the limit at reading covers both.
- **A collection of its own:** removing a person would need two deletes, and one could be missed.
- **Removing the setting:** out of scope here. It also works when the owner's page doesn't.

## Consequences

- Choosing a reader takes effect within a minute, with no deploy.
- Whoever takes over the owner's Google account can choose up to 3 readers.
- An unset setting no longer means that CAIC is never asked: the owner's choices count too.
- The people the owner chose count as readers for the saved copies too ([ADR-0257](0257-keep-caic-regional-discussions.md)): their visit can save one, and they may read it once a page shows it. To stop the saving, turn off every switch as well as emptying the setting.
- When someone the setting doesn't name opens a CAIC forecast, the API reads the invite list, at most once a minute for each instance.
- Taking an email out of the setting doesn't clear a choice stored for that person. The Admin page then shows them as on, with a switch.
