---
title: A person's notes on the weather models live under their own saved area and only they see them
status: proposed
date: 2027-01-01
---

# ADR-0960: A person's notes on the weather models live under their own saved area and only they see them

## Context

Andy asked for a way to comment on how accurate each weather model has been at a place over time (MEDI-429). Two things had to be settled: whether a note belongs to the person's saved area or to the place itself, where other invited people would see it, and whether it is free text or a rating.

People no longer share places: an area is the person's own, on an official place or not ([ADR-0355](0355-places-are-official-or-private.md)). An area is the Firestore document `users/{uid}/areas/{areaId}` ([ADR-0067](0067-saved-areas-in-firestore.md)). Firestore keeps the documents under a document when that one is deleted.

## Decision

- **A note belongs to one saved area of one person.** It is the document `users/{uid}/areas/{areaId}/modelNotes/{noteId}`. Nobody else can read it, and no job, AI summary or Claude tool does.
- **A note is a model, a date and free text.** The model is one of the forecast's. The date is a calendar day at the area, today or earlier. The text is 1 to 500 characters. There is no rating, and a note changes no forecast and no model's weight.
- **At most 100 notes an area.** Adding one is a transaction that reads and writes the area's document (`notesChangedAt`), counts the notes and writes the new one. Two adds at once therefore conflict, and Firestore makes one try again.
- **Deleting an area deletes its notes in the same transaction.** It reads the area's document too, so a note added meanwhile makes the delete try again and take that note with it.

## Consequences

- Deleting an area is now a transaction of four calls to Firestore, where it was one.
- Two people with the same official place don't see each other's notes. Sharing them would need a new place to store them and a say for the writer.
- The notes can't be counted or compared across models the way a rating could.

## Options not taken

- **A list in a field of the area's document.** Every read of the areas, such as the Areas page and the daily email, would load up to 200 KB of text an area.
- **A collection of its own with the area's ID in each note.** Finding an area's notes would need an index and a check of whose they are on every read.
- **Notes on the place, seen by everyone invited.** It shows what one person wrote to others, and Andy has not asked for that.
- **A rating for each model.** The [accuracy scores](../../features/forecast-accuracy.md) already measure that; a note says when and why.
