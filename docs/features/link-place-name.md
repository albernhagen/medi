# The name in a forecast link

A place picked from search keeps its name: it heads the forecast page and names the area when it is saved (MEDI-488). Before, Wolf Creek Pass opened and saved as "US 160", the road the location lookup finds on the pass.

## Product

- Search, a forecast's nearby list and an [official place's dot](areas-map.md) on the Areas map open `/forecast?latitude=…&longitude=…&name=Wolf+Creek+Pass`. The name shows in the heading and the browser title.
- **Save this area** saves the area under that name, with or without JavaScript. The [add-place sheet](add-a-place.md) opens with that name filled in. The area keeps it, also when it is saved on an [official place](place-registry.md) of another name.
- **Order:** a saved area's own name, then the link's name, then the location lookup's name.
- The quiet line under the heading keeps the lookup's county and state, and the footer's Sources its full address.
- **Rules:** the link's name follows an area name's rules: trimmed, 1 to 60 characters, no control characters. A name that breaks them is ignored whole, and the lookup's name shows. Markup shows as plain text.
- Other users don't see it. The owner may see it on a coarse [candidate row](admin-status.md) when two or more users save a custom place within 1 mile of each other.
- A sign-in that runs out while the forecast loads brings the user back to the point without the name.

To check it: run the Compose stack, sign in, search for "Wolf Creek Pass" and pick it. The heading and the tab say "Wolf Creek Pass". Press Save this area, then Save area: the area has the same name.

## Architecture

- `apps/web/app/forecast/load.ts`: `linkNameInput` reads `name` and checks it with `checkName` (`app/areas/areas.ts`), the rules a rename uses. The API checks an area's name again.
- The page and its title (`app/forecast/page.tsx`) give `headingName` the saved name, else the link's.
- `app/areas/add-place.ts`: `placeToSave` picks the official place, and `addPlace` saves the area under the name in the field.
- Tests: `app/areas/page.test.tsx` (heading, title, save, each bad name, markup), `app/areas/add-place-sheet.test.tsx`, `app/areas/add-place.test.ts`, `internal/areas/areas_test.go`, `cmd/api/areas_test.go`.
- Security: [name in the link](../security/link-place-name.md).
