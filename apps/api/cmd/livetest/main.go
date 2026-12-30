// Command livetest sends MEDI-420's exact Gemini request once. Test branch only.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"medi/internal/providers/gemini"
	"medi/internal/videoforecast"
)

func main() {
	c, err := gemini.NewClient(slog.New(slog.NewTextHandler(os.Stdout, nil)), gemini.Options{APIKey: os.Getenv("GEMINI_API_KEY"), UserAgent: "medi-live-test"})
	if err != nil {
		fmt.Println("client:", err)
		os.Exit(1)
	}
	v := videoforecast.Video{ID: os.Getenv("VIDEO_ID"), Title: "Mountain Weather Update"}
	a, err := c.Transcribe(context.Background(), videoforecast.WatchURL(v.ID), videoforecast.Prompt)
	fmt.Println("transcribe error:", err)
	t, cerr := videoforecast.Check(v, a)
	fmt.Println("check error:", cerr, "numbers:", len(a.Numbers), "characters:", len(a.Text))
	data, _ := json.Marshal(map[string]any{"answer": a, "transcript": t})
	if err := os.WriteFile(os.Args[1], data, 0o600); err != nil {
		os.Exit(1)
	}
}
