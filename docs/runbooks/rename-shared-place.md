# Correct a shared place's name

Medi keeps one list of places shared by all users ([shared places](../features/place-registry.md)). A user who saves a point on a map near one sees its name on the save screen ([adding a place](../features/add-a-place.md)). A name there can be a road or a map label instead of the pass. No page in Medi changes it, so it is done in the browser, in the database. It needs your Google Cloud sign-in.

Do this once for the five places below. Later, use it for any shared place whose name bothers you: a new one takes the map's name for the point, so a road name can come back at another pass.

## The five places from 2026-12-30

These were saved before the fix (MEDI-488), so their shared places probably have the wrong names. The position is approximate. Use it to check that you have the right one.

| Wrong name                         | Correct name     | Near (latitude, longitude) |
| ---------------------------------- | ---------------- | -------------------------- |
| US 160                             | Wolf Creek Pass  | 37.5, -106.8               |
| East Highway 287                   | Togwotee Pass    | 43.8, -110.1               |
| State Highway 130                  | Snowy Range Pass | 41.3, -106.3               |
| Skyway Station                     | Grand Mesa       | 39.0, -108.1               |
| Boulder Mountain Snowmobile Trails | Boulder Mountain | 51.0, -118.3               |

## Steps

1. Open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database and the `places` collection.
2. Filter the collection: field `name`, condition equal to, type string, value the wrong name exactly as in the table. No result means there is nothing to correct for that row: the area was linked to a place that was already there under another name.
3. Open the document and compare its `latitude` and `longitude` with the table. If they are far off, it is another place on the same road: leave it.
4. Edit the `name` field only: type the correct name, 1 to 60 characters, and save. Leave `latitude`, `longitude`, `elevationFeet`, `kind` and `createdAt` as they are. Don't delete the document or change its ID, because saved areas point at it.
5. Repeat for each row.

## Check

1. Add 0.005 to the `latitude` from the document, which is about 0.35 miles north, and leave the `longitude`. For 37.4829, -106.8018 that is 37.4879, -106.8018.
2. Type the two numbers in Medi's search box, as "37.4879, -106.8018", and press Enter. Don't search by name: the save screen then keeps the name you searched for and offers no choice.
3. On the forecast, press **Save this area**. "Forecast for" shows the new name and its elevation as the first choice.
4. Press **Cancel** to close without saving.

Only the nearest shared place shows. If it is another one, take 0.005 off the latitude instead, or pick a point closer to this place than to the other but still at least 0.1 miles from it.

## Areas already saved

Each area keeps its own copy of the name, so this changes nobody's area. An area still called "US 160" is renamed by its owner: open it from the Areas page and press **Rename**.

## Undo

Edit the `name` field back to the old name.
