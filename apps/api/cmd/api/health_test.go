package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newHealthTestApp() *App {
	gin.SetMode(gin.TestMode)
	app := &App{
		router: gin.New(),
		logger: slog.New(slog.DiscardHandler),
	}
	app.registerRoutes()
	return app
}

func TestHandleHealth_Returns200AndStatusOK(t *testing.T) {
	app := newHealthTestApp()

	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != "ok" {
		t.Errorf("status field = %q, want %q", body.Status, "ok")
	}
}

func TestCheckHealth_SucceedsAgainstHealthRoute(t *testing.T) {
	srv := httptest.NewServer(newHealthTestApp().router)
	defer srv.Close()

	if err := checkHealth(srv.Client(), srv.URL+"/health"); err != nil {
		t.Fatalf("checkHealth: %v", err)
	}
}

func TestCheckHealth_FailsOnNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	if err := checkHealth(srv.Client(), srv.URL+"/health"); err == nil {
		t.Fatal("checkHealth returned nil for a 503")
	}
}

func TestCheckHealth_FailsWhenNothingListens(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/health"
	srv.Close()

	client := &http.Client{Timeout: time.Second}
	if err := checkHealth(client, url); err == nil {
		t.Fatal("checkHealth returned nil with no server listening")
	}
}

func TestHealthURL_UsesLoopbackAndPort(t *testing.T) {
	if got, want := healthURL(8080), "http://127.0.0.1:8080/health"; got != want {
		t.Errorf("healthURL(8080) = %q, want %q", got, want)
	}
}
