// Command livetest compares two Gemini models on two videos. Test branch only.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"medi/internal/providers/gemini"
	"medi/internal/videoforecast"
)

func main() {
	prompt := strings.Split(videoforecast.Prompt, "\n")[0] + "\nWrite each number exactly as the speaker says it. Answer with JSON only: {\"transcript\": \"...\", \"onScreenNumbers\": []}. Leave onScreenNumbers empty."
	type run struct {
		Model, Video, Err string
		N                 int
		Answer            videoforecast.Answer
	}
	var runs []run
	for _, v := range []string{"Fd7Z52CX7QQ", "jCh7svCJTcY"} {
		for n := 1; n <= 2; n++ {
			runs = append(runs, run{Model: "gemini-3.5-flash-lite", Video: v, N: n}, run{Model: "gemini-3.8-flash", Video: v, N: n})
		}
	}
	var wg sync.WaitGroup
	for i := range runs {
		wg.Go(func() {
			r := &runs[i]
			c, err := gemini.NewClient(slog.New(slog.NewTextHandler(os.Stdout, nil)), gemini.Options{APIKey: os.Getenv("GEMINI_API_KEY"), Model: r.Model, UserAgent: "medi-live-test"})
			if err == nil {
				r.Answer, err = c.Transcribe(context.Background(), videoforecast.WatchURL(r.Video), prompt)
			}
			if err != nil {
				r.Err = err.Error()
			}
		})
	}
	wg.Wait()
	data, _ := json.Marshal(runs)
	if err := os.WriteFile(os.Args[1], data, 0o600); err != nil {
		fmt.Println("write failed")
		os.Exit(1)
	}
}
