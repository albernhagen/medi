package main

import (
	"context"
	"errors"
	"net/http"

	"medi/internal/auth"
	"medi/internal/branding"

	"github.com/gin-gonic/gin"
)

// BrandingService serves the full logo routes (internal/branding, MEDI-392, ADR-0162).
type BrandingService interface {
	Settings(ctx context.Context, uid string) (branding.Settings, error)
	SetFullLogo(ctx context.Context, uid string, on bool) (branding.Settings, error)
	Upload(ctx context.Context, data []byte) (branding.Artwork, error)
	ArtworkFor(ctx context.Context, uid string) (branding.Artwork, error)
}

// maxLogoBodyBytes caps an upload's JSON body: the artwork's cap in base64, plus room for the
// field name. A larger body is refused as too_large before it is read in full.
const maxLogoBodyBytes = (branding.MaxArtworkBytes+2)/3*4 + 1<<10

// artworkCSP is the content security policy on the artwork: nothing loads or runs, even if an
// SVG is opened on its own rather than through an img element.
const artworkCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// LogoSettingsResponse is the account's full logo switch.
type LogoSettingsResponse struct {
	// FullLogo is the account's switch; a new account's is off.
	FullLogo bool `json:"fullLogo" example:"false"`
	// Available is whether the owner has uploaded the artwork. Without it the switch is hidden.
	Available bool `json:"available" example:"true"`
}

// LogoSettingsRequest turns the full logo on or off.
type LogoSettingsRequest struct {
	FullLogo *bool `json:"fullLogo" example:"true"`
}

// LogoUploadRequest is the artwork, base64 in JSON.
type LogoUploadRequest struct {
	// Data is the PNG or SVG file, at most 256 KiB, in standard base64.
	Data []byte `json:"data" swaggertype:"string" format:"base64"`
}

// LogoUploadResponse is the stored file's type, found from its bytes.
type LogoUploadResponse struct {
	ContentType string `json:"contentType" enums:"image/png,image/svg+xml" example:"image/png"`
}

func (app *App) writeBrandingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, branding.ErrNotImage):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: "not_image"})
	case errors.Is(err, branding.ErrTooLarge):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: "too_large"})
	case errors.Is(err, branding.ErrSwitchOff):
		c.JSON(http.StatusForbidden, ErrorResponse{Error: err.Error(), Code: "full_logo_off"})
	case errors.Is(err, branding.ErrNoArtwork):
		c.JSON(http.StatusNotFound, ErrorResponse{Error: err.Error(), Code: "no_full_logo"})
	default:
		app.logger.Error("could not read or change the full logo", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the logo settings can't be reached right now", Code: "branding_unavailable"})
	}
}

// handleGetLogoSettings godoc
// @Summary      The account's full logo switch
// @Description  Returns the caller's switch for the full Medi logo, and whether the owner has uploaded it. A new account's switch is off.
// @Tags         branding
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  LogoSettingsResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_invited"
// @Failure      503            {object}  ErrorResponse  "branding_unavailable"
// @Router       /me/logo [get]
func (app *App) handleGetLogoSettings(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, _ := auth.UserFrom(c.Request.Context())
	settings, err := app.brandingService.Settings(c.Request.Context(), user.UID)
	if err != nil {
		app.writeBrandingError(c, err)
		return
	}
	c.JSON(http.StatusOK, LogoSettingsResponse{FullLogo: settings.FullLogo, Available: settings.Available})
}

// handlePutLogoSettings godoc
// @Summary      Turn the full logo on or off
// @Description  Stores the caller's switch for the full Medi logo, so it follows the account to every device.
// @Tags         branding
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string               true  "Bearer <Firebase ID token>"
// @Param        body           body      LogoSettingsRequest  true  "the switch"
// @Success      200            {object}  LogoSettingsResponse
// @Failure      400            {object}  ErrorResponse  "invalid_request"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_invited"
// @Failure      503            {object}  ErrorResponse  "branding_unavailable"
// @Router       /me/logo [put]
func (app *App) handlePutLogoSettings(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<10)
	var body LogoSettingsRequest
	if err := c.ShouldBindJSON(&body); err != nil || body.FullLogo == nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the body must be a JSON object with fullLogo true or false", Code: errorCodeInvalidRequest})
		return
	}
	user, _ := auth.UserFrom(c.Request.Context())
	settings, err := app.brandingService.SetFullLogo(c.Request.Context(), user.UID, *body.FullLogo)
	if err != nil {
		app.writeBrandingError(c, err)
		return
	}
	c.JSON(http.StatusOK, LogoSettingsResponse{FullLogo: settings.FullLogo, Available: settings.Available})
}

// handleGetFullLogo godoc
// @Summary      The full logo artwork
// @Description  Returns the uploaded PNG or SVG, only to an account whose switch is on, with nosniff and a content security policy that lets nothing load or run. Show it only through an img element.
// @Tags         branding
// @Produce      image/png
// @Produce      image/svg+xml
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {file}    file
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "full_logo_off, or not_invited"
// @Failure      404            {object}  ErrorResponse  "no_full_logo: nothing uploaded"
// @Failure      503            {object}  ErrorResponse  "branding_unavailable"
// @Router       /logo/full [get]
func (app *App) handleGetFullLogo(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", artworkCSP)
	user, _ := auth.UserFrom(c.Request.Context())
	artwork, err := app.brandingService.ArtworkFor(c.Request.Context(), user.UID)
	if err != nil {
		app.writeBrandingError(c, err)
		return
	}
	c.Data(http.StatusOK, artwork.ContentType, artwork.Data)
}

// handleUploadFullLogo godoc
// @Summary      Upload or replace the full logo
// @Description  Stores the artwork in Medi's database. Only a PNG or an SVG of at most 256 KiB, its type found from its bytes. Only for the owner; a refused upload leaves the stored file as it was.
// @Tags         branding
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string             true  "Bearer <Firebase ID token>"
// @Param        body           body      LogoUploadRequest  true  "the file, base64"
// @Success      200            {object}  LogoUploadResponse
// @Failure      400            {object}  ErrorResponse  "not_image, too_large or invalid_request; nothing changed"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_owner, or not_invited"
// @Failure      503            {object}  ErrorResponse  "branding_unavailable"
// @Router       /logo/full [put]
func (app *App) handleUploadFullLogo(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxLogoBodyBytes)
	var body LogoUploadRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			app.writeBrandingError(c, branding.ErrTooLarge)
			return
		}
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the body must be a JSON object with the file in data, base64", Code: errorCodeInvalidRequest})
		return
	}
	artwork, err := app.brandingService.Upload(c.Request.Context(), body.Data)
	if err != nil {
		app.writeBrandingError(c, err)
		return
	}
	c.JSON(http.StatusOK, LogoUploadResponse{ContentType: artwork.ContentType})
}
