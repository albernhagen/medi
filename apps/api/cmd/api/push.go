package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"medi/internal/auth"
	"medi/internal/push"

	"github.com/gin-gonic/gin"
)

// pushTestsPerMinute is how many test notifications one user may ask for in a minute.
const pushTestsPerMinute = 3

// PushService is what the phone notification routes need; *push.Service satisfies it.
type PushService interface {
	PublicKey() string
	Add(ctx context.Context, userID string, sub push.Subscription, label string) (push.Device, error)
	List(ctx context.Context, userID string) ([]push.Device, error)
	Remove(ctx context.Context, userID, deviceID string) error
	SendTest(ctx context.Context, user auth.User, deviceID string) error
}

// PushKeyResponse is the body of GET /push/key.
type PushKeyResponse struct {
	// PublicKey is what the browser's pushManager.subscribe takes as applicationServerKey, in base64url.
	PublicKey string `json:"publicKey" example:"BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"`
}

// AddDeviceRequest is the body of POST /push/devices: a browser's PushSubscription as its toJSON() gives
// it, with a label.
type AddDeviceRequest struct {
	Endpoint string         `json:"endpoint" example:"https://web.push.apple.com/QExample"`
	Keys     DeviceKeysBody `json:"keys"`
	// Label names the device to the person, 1 to 40 characters.
	Label string `json:"label" example:"iPhone"`
}

// DeviceKeysBody is the device's own keys, in base64url.
type DeviceKeysBody struct {
	P256DH string `json:"p256dh" example:"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"`
	Auth   string `json:"auth" example:"BTBZMqHH6r4Tts7J_aSIgg"`
}

// DeviceResponse is one signed-up device. It never holds the endpoint or the keys.
type DeviceResponse struct {
	// ID is the hex SHA-256 of the endpoint, so a page can tell which device it runs on.
	ID        string    `json:"id" example:"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"`
	Label     string    `json:"label" example:"iPhone"`
	CreatedAt time.Time `json:"createdAt" example:"2026-12-31T09:00:00Z"`
	// LastSuccessAt is when a push server last took a notification for it, absent when none has.
	LastSuccessAt *time.Time `json:"lastSuccessAt,omitempty" example:"2026-12-31T09:05:00Z"`
}

// DevicesResponse is the body of GET /push/devices: the caller's devices, oldest first.
type DevicesResponse struct {
	Devices []DeviceResponse `json:"devices"`
}

func newDeviceResponse(d push.Device) DeviceResponse {
	r := DeviceResponse{ID: d.ID, Label: d.Label, CreatedAt: d.CreatedAt.UTC()}
	if !d.LastSuccessAt.IsZero() {
		at := d.LastSuccessAt.UTC()
		r.LastSuccessAt = &at
	}
	return r
}

// requirePush answers 503 not_configured on every notification route while there is no signing key.
func (app *App) requirePush(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if app.pushService == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "phone notifications are not configured", Code: "not_configured"})
	}
}

// pushErrors is the answer to each error the push package names. Their texts hold no endpoint or key.
var pushErrors = []struct {
	err    error
	status int
	code   string
}{
	{push.ErrInvalidEndpoint, http.StatusBadRequest, "invalid_endpoint"},
	{push.ErrInvalidKeys, http.StatusBadRequest, "invalid_keys"},
	{push.ErrInvalidLabel, http.StatusBadRequest, "invalid_label"},
	{push.ErrInvalidUser, http.StatusForbidden, errorCodeInvalidUser},
	{push.ErrNotInvited, http.StatusForbidden, "not_invited"},
	{push.ErrNotFound, http.StatusNotFound, "not_found"},
	{push.ErrLimitReached, http.StatusConflict, "device_limit"},
	{push.ErrGone, http.StatusGone, "device_gone"},
	{push.ErrDailyLimit, http.StatusTooManyRequests, "daily_limit"},
	{push.ErrSendFailed, http.StatusBadGateway, "send_failed"},
}

// writePushError answers an error from the push service, and logs the ones that aren't the caller's doing.
func (app *App) writePushError(c *gin.Context, err error) {
	for _, known := range pushErrors {
		if errors.Is(err, known.err) {
			if known.status == http.StatusBadGateway {
				app.logger.Error("could not send a notification", "error", err)
			}
			c.JSON(known.status, ErrorResponse{Error: known.err.Error(), Code: known.code})
			return
		}
	}
	app.logger.Error("could not read or change a person's devices", "path", c.FullPath(), "error", err)
	c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "notifications can't be reached right now", Code: "push_unavailable"})
}

// handleGetPushKey godoc
// @Summary      Get the public key a browser needs to sign up for notifications
// @Description  Returns the server's Web Push (VAPID) public key. The private key never leaves the API.
// @Tags         push
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  PushKeyResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "phone notifications are not configured (code not_configured)"
// @Router       /push/key [get]
func (app *App) handleGetPushKey(c *gin.Context) {
	c.JSON(http.StatusOK, PushKeyResponse{PublicKey: app.pushService.PublicKey()})
}

// handleListDevices godoc
// @Summary      List the caller's devices
// @Description  Returns the devices the signed-in user signed up for notifications, oldest first, at most 10. It never returns an endpoint or a key.
// @Tags         push
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  DevicesResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "not_configured, or the devices can't be read (push_unavailable)"
// @Router       /push/devices [get]
func (app *App) handleListDevices(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	list, err := app.pushService.List(c.Request.Context(), user.UID)
	if err != nil {
		app.writePushError(c, err)
		return
	}
	resp := DevicesResponse{Devices: make([]DeviceResponse, 0, len(list))}
	for _, d := range list {
		resp.Devices = append(resp.Devices, newDeviceResponse(d))
	}
	c.JSON(http.StatusOK, resp)
}

// handleAddDevice godoc
// @Summary      Sign a device up for notifications
// @Description  Takes a browser's PushSubscription and a label. The endpoint must be https at Apple's, Google's, Mozilla's or Microsoft's push servers. The same device signed up again gets the new keys and label. At most 10 devices a user.
// @Tags         push
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string            true  "Bearer <Firebase ID token>"
// @Param        device         body      AddDeviceRequest  true  "The device"
// @Success      201            {object}  DeviceResponse
// @Failure      400            {object}  ErrorResponse  "invalid_request, invalid_endpoint, invalid_keys or invalid_label; nothing saved"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      409            {object}  ErrorResponse  "device_limit: the user has 10 devices already"
// @Failure      503            {object}  ErrorResponse  "not_configured, or the device can't be saved (push_unavailable)"
// @Router       /push/devices [post]
func (app *App) handleAddDevice(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var body AddDeviceRequest
	if !bindAreaBody(c, &body) {
		return
	}
	device, err := app.pushService.Add(c.Request.Context(), user.UID,
		push.Subscription{Endpoint: body.Endpoint, P256DH: body.Keys.P256DH, Auth: body.Keys.Auth}, body.Label)
	if err != nil {
		app.writePushError(c, err)
		return
	}
	c.JSON(http.StatusCreated, newDeviceResponse(device))
}

// handleRemoveDevice godoc
// @Summary      Stop notifications to a device
// @Description  Deletes one of the signed-in user's devices.
// @Tags         push
// @Produce      json
// @Param        Authorization  header  string  true  "Bearer <Firebase ID token>"
// @Param        id             path    string  true  "The device's id"
// @Success      204
// @Failure      401  {object}  ErrorResponse  "no valid token"
// @Failure      404  {object}  ErrorResponse  "not_found: the user has no such device"
// @Failure      503  {object}  ErrorResponse  "not_configured, or the device can't be deleted (push_unavailable)"
// @Router       /push/devices/{id} [delete]
func (app *App) handleRemoveDevice(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	if err := app.pushService.Remove(c.Request.Context(), user.UID, c.Param("id")); err != nil {
		app.writePushError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// handleSendTestPush godoc
// @Summary      Send a test notification to a device
// @Description  Sends one fixed notification to one of the signed-in user's devices. 204 means the browser maker's push server took it. At most 3 a minute, and 200 notifications a user in a UTC day. A device its push server says is gone is deleted.
// @Tags         push
// @Produce      json
// @Param        Authorization  header  string  true  "Bearer <Firebase ID token>"
// @Param        id             path    string  true  "The device's id"
// @Success      204
// @Failure      400  {object}  ErrorResponse  "invalid_endpoint: the saved device's push server is no longer allowed; nothing sent"
// @Failure      401  {object}  ErrorResponse  "no valid token"
// @Failure      403  {object}  ErrorResponse  "not_invited"
// @Failure      404  {object}  ErrorResponse  "not_found: the user has no such device"
// @Failure      410  {object}  ErrorResponse  "device_gone: the device no longer accepts notifications and was deleted"
// @Failure      429  {object}  ErrorResponse  "rate_limited (over 3 a minute, with Retry-After) or daily_limit"
// @Failure      502  {object}  ErrorResponse  "send_failed: the push server refused it or could not be reached"
// @Failure      503  {object}  ErrorResponse  "not_configured, or Medi's own data can't be read (push_unavailable)"
// @Router       /push/devices/{id}/test [post]
func (app *App) handleSendTestPush(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	if err := app.pushService.SendTest(c.Request.Context(), user, c.Param("id")); err != nil {
		app.writePushError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
