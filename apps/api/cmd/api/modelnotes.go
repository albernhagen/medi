package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"medi/internal/areas"
	"medi/internal/modelnotes"
	"medi/internal/timezone"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// maxNoteBodyBytes caps the body that adds a note: 500 characters are at most 6,000 bytes of JSON.
const maxNoteBodyBytes = 16 << 10

// Codes a client can match in a model notes error body. not_found and invalid_user are shared with the areas
// routes.
const (
	errorCodeInvalidText  = "invalid_text"
	errorCodeInvalidModel = "invalid_model"
	errorCodeInvalidDate  = "invalid_date"
	errorCodeFutureDate   = "future_date"
	errorCodeNoteLimit    = "note_limit"
	errorCodeNotesDown    = "notes_unavailable"
)

// ModelNotesService is what the model notes routes need; *modelnotes.Service satisfies it.
type ModelNotesService interface {
	// List returns the notes, newest date first, and the area's time zone.
	List(ctx context.Context, userID, areaID string) ([]modelnotes.Note, string, error)
	Add(ctx context.Context, userID, areaID string, note modelnotes.Note) (modelnotes.Note, error)
	Delete(ctx context.Context, userID, areaID, noteID string) error
}

// noteAreas adapts the saved areas and the offline time zone lookup to modelnotes.Areas. It reads the store, not
// areas.Service, whose Get can also look points up and write.
type noteAreas struct {
	store interface {
		Get(ctx context.Context, userID, areaID string) (areas.Area, error)
	}
	timezones timezone.Service
}

// Zone returns the area's time zone.
func (n noteAreas) Zone(ctx context.Context, userID, areaID string) (string, error) {
	area, err := n.store.Get(ctx, userID, areaID)
	switch {
	case errors.Is(err, areas.ErrNotFound):
		return "", modelnotes.ErrAreaNotFound
	case errors.Is(err, areas.ErrInvalidUser):
		return "", modelnotes.ErrInvalidUser
	case err != nil:
		return "", err
	}
	zone, err := n.timezones.GetTimezone(area.Latitude, area.Longitude)
	if err != nil {
		// Not wrapped: its text holds the saved point.
		return "", errors.New("no time zone for a saved area")
	}
	return zone, nil
}

// forecastModelIDs are the models a note can be about: every one the forecast shows.
func forecastModelIDs() []string {
	ids := make([]string, 0, len(weather.AllModels))
	for _, m := range weather.AllModels {
		ids = append(ids, m.ID)
	}
	return ids
}

// NoteModel is a weather model a note can be about.
type NoteModel struct {
	ID   string `json:"id" example:"EcmwIfs"`
	Name string `json:"name" example:"ECMWF"`
}

// ModelNoteResponse is one note on a model at a saved area.
type ModelNoteResponse struct {
	ID    string `json:"id" example:"K7Q2M5XNRB3TYWZC4DHJ6FPLSA"`
	Model string `json:"model" example:"EcmwIfs"`
	// ModelName is the model's short name, or its ID once the forecast has dropped the model.
	ModelName string `json:"modelName" example:"ECMWF"`
	// Date is the day the note is about, where the area is.
	Date string `json:"date" example:"2026-12-29"`
	// Text is plain text, as the person typed it.
	Text      string    `json:"text" example:"Ran low here in northwest flow"`
	CreatedAt time.Time `json:"createdAt" example:"2026-12-29T18:00:00Z"`
}

// ModelNotesResponse is the body of GET /areas/{id}/model-notes.
type ModelNotesResponse struct {
	// Notes are newest date first, at most 100.
	Notes []ModelNoteResponse `json:"notes"`
	// Models are the ones a new note can be about, in the forecast's order.
	Models []NoteModel `json:"models"`
	// TimeZone is the area's: a note's date can't be after today there.
	TimeZone string `json:"timeZone" example:"America/Denver"`
}

// AddModelNoteRequest is the body of POST /areas/{id}/model-notes.
type AddModelNoteRequest struct {
	Model string `json:"model" example:"EcmwIfs"`
	Date  string `json:"date" example:"2026-12-29"`
	// Text is trimmed, then 1 to 500 characters.
	Text string `json:"text" example:"Ran low here in northwest flow"`
}

func newModelNoteResponse(n modelnotes.Note) ModelNoteResponse {
	name := n.Model
	for _, m := range weather.AllModels {
		if m.ID == n.Model {
			name = m.Name
		}
	}
	return ModelNoteResponse{ID: n.ID, Model: n.Model, ModelName: name, Date: n.Date, Text: n.Text, CreatedAt: n.CreatedAt.UTC()}
}

// writeModelNotesError answers an error from the model notes service. Its errors never hold a note's text, so
// neither does the log.
func (app *App) writeModelNotesError(c *gin.Context, err error) {
	for _, known := range []struct {
		err    error
		status int
		code   string
	}{
		{modelnotes.ErrInvalidText, http.StatusBadRequest, errorCodeInvalidText},
		{modelnotes.ErrInvalidModel, http.StatusBadRequest, errorCodeInvalidModel},
		{modelnotes.ErrInvalidDate, http.StatusBadRequest, errorCodeInvalidDate},
		{modelnotes.ErrFutureDate, http.StatusBadRequest, errorCodeFutureDate},
		{modelnotes.ErrLimitReached, http.StatusConflict, errorCodeNoteLimit},
		{modelnotes.ErrAreaNotFound, http.StatusNotFound, errorCodeAreaNotFound},
		{modelnotes.ErrNoteNotFound, http.StatusNotFound, errorCodeAreaNotFound},
		{modelnotes.ErrInvalidUser, http.StatusForbidden, errorCodeInvalidUser},
	} {
		if errors.Is(err, known.err) {
			c.JSON(known.status, ErrorResponse{Error: known.err.Error(), Code: known.code})
			return
		}
	}
	app.logger.Error("could not read or change model notes", "path", c.FullPath(), "error", err)
	c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "notes can't be reached right now", Code: errorCodeNotesDown})
}

// handleListModelNotes godoc
// @Summary      List the caller's notes on the weather models at a saved area
// @Description  Returns the signed-in user's own notes on how each model has done at one of their areas (MEDI-429), newest date first, at most 100, with the models a note can be about and the area's time zone. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Success      200            {object}  ModelNotesResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the notes can't be read (code notes_unavailable)"
// @Router       /areas/{id}/model-notes [get]
func (app *App) handleListModelNotes(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	notes, zone, err := app.modelNotesService.List(c.Request.Context(), user.UID, c.Param("id"))
	if err != nil {
		app.writeModelNotesError(c, err)
		return
	}
	resp := ModelNotesResponse{TimeZone: zone, Notes: make([]ModelNoteResponse, 0, len(notes))}
	for _, n := range notes {
		resp.Notes = append(resp.Notes, newModelNoteResponse(n))
	}
	for _, m := range weather.AllModels {
		resp.Models = append(resp.Models, NoteModel{ID: m.ID, Name: m.Name})
	}
	c.JSON(http.StatusOK, resp)
}

// handleAddModelNote godoc
// @Summary      Add a note on a weather model at a saved area
// @Description  Saves a dated note on one of the forecast's models at one of the signed-in user's areas (MEDI-429). Only that user sees it, and it changes no forecast. The text is trimmed and must be 1 to 500 characters. The date can't be after today where the area is. An area holds at most 100 notes.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string               true  "Bearer <Firebase ID token>"
// @Param        id             path      string               true  "Area ID"
// @Param        note           body      AddModelNoteRequest  true  "The note"
// @Success      201            {object}  ModelNoteResponse
// @Failure      400            {object}  ErrorResponse  "bad body (invalid_request), text (invalid_text), model (invalid_model) or date (invalid_date, or future_date for one after today)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      409            {object}  ErrorResponse  "the area has 100 notes already (code note_limit)"
// @Failure      503            {object}  ErrorResponse  "the note can't be saved (code notes_unavailable)"
// @Router       /areas/{id}/model-notes [post]
func (app *App) handleAddModelNote(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxNoteBodyBytes)
	var input AddModelNoteRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			// Only the text can make a body this long.
			app.writeModelNotesError(c, modelnotes.ErrInvalidText)
			return
		}
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the body must be a JSON object", Code: errorCodeInvalidRequest})
		return
	}
	note, err := app.modelNotesService.Add(c.Request.Context(), user.UID, c.Param("id"),
		modelnotes.Note{Model: input.Model, Date: input.Date, Text: input.Text})
	if err != nil {
		app.writeModelNotesError(c, err)
		return
	}
	c.JSON(http.StatusCreated, newModelNoteResponse(note))
}

// handleDeleteModelNote godoc
// @Summary      Delete a note on a weather model
// @Description  Deletes one of the signed-in user's notes at one of their areas. Another user's area or note answers 404, like a missing one.
// @Tags         areas
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Param        noteId         path      string  true  "Note ID"
// @Success      204
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area or note for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the note can't be deleted (code notes_unavailable)"
// @Router       /areas/{id}/model-notes/{noteId} [delete]
func (app *App) handleDeleteModelNote(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	if err := app.modelNotesService.Delete(c.Request.Context(), user.UID, c.Param("id"), c.Param("noteId")); err != nil {
		app.writeModelNotesError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
