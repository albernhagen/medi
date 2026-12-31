package pushtest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/push"
)

// RunStoreContract checks what every push.Store must do. newUser gives a user ID with no devices.
func RunStoreContract(t *testing.T, store push.Store, newUser func() string) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	device := func(n int) push.Device {
		endpoint := fmt.Sprintf("https://fcm.googleapis.com/fcm/send/%d", n)
		return push.Device{ID: push.DeviceID(endpoint), Label: "iPhone", CreatedAt: t0,
			Subscription: push.Subscription{Endpoint: endpoint, P256DH: "key", Auth: "secret"}}
	}
	save := func(t *testing.T, uid string, d push.Device, max int) push.Device {
		t.Helper()
		saved, err := store.Save(ctx, uid, d, max)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}

	t.Run("a saved device reads back, for its owner only", func(t *testing.T) {
		uid, other := newUser(), newUser()
		save(t, uid, device(1), 10)
		if got, err := store.Get(ctx, uid, device(1).ID); err != nil || got != device(1) {
			t.Errorf("Get = %+v, %v", got, err)
		}
		if list, err := store.List(ctx, uid); err != nil || !slices.Equal(list, []push.Device{device(1)}) {
			t.Errorf("List = %+v, %v", list, err)
		}
		if list, err := store.List(ctx, other); err != nil || len(list) != 0 {
			t.Errorf("another person's List = %+v, %v", list, err)
		}
		if _, err := store.Get(ctx, other, device(1).ID); !errors.Is(err, push.ErrNotFound) {
			t.Errorf("another person's Get: %v", err)
		}
		if err := store.Delete(ctx, other, device(1).ID); !errors.Is(err, push.ErrNotFound) {
			t.Errorf("another person's Delete: %v", err)
		}
	})

	t.Run("saving again replaces the keys and label, keeps the times and needs no room", func(t *testing.T) {
		uid := newUser()
		save(t, uid, device(1), 1)
		if err := store.MarkSuccess(ctx, uid, device(1).ID, t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		again := device(1)
		again.Auth, again.Label, again.CreatedAt = "new secret", "My phone", t0.Add(2*time.Hour)
		want := again
		want.CreatedAt, want.LastSuccessAt = t0, t0.Add(time.Hour)
		if saved := save(t, uid, again, 1); saved != want {
			t.Errorf("Save = %+v, want %+v", saved, want)
		}
		if got, err := store.Get(ctx, uid, again.ID); err != nil || got != want {
			t.Errorf("Get = %+v, %v; want %+v", got, err, want)
		}
	})

	t.Run("no more devices than max, even when saved at once", func(t *testing.T) {
		uid := newUser()
		save(t, uid, device(1), 2)
		var wg sync.WaitGroup
		errs := make([]error, 3)
		for i := range errs {
			wg.Go(func() { _, errs[i] = store.Save(ctx, uid, device(10+i), 2) })
		}
		wg.Wait()
		saved := 0
		for _, err := range errs {
			if err == nil {
				saved++
			} else if !errors.Is(err, push.ErrLimitReached) {
				t.Errorf("Save: %v", err)
			}
		}
		if list, err := store.List(ctx, uid); err != nil || saved != 1 || len(list) != 2 {
			t.Errorf("%d saved, %d listed, %v; want 1 and 2", saved, len(list), err)
		}
	})

	t.Run("a deleted device is gone, and marking it doesn't bring it back", func(t *testing.T) {
		uid := newUser()
		save(t, uid, device(1), 10)
		if err := store.Delete(ctx, uid, device(1).ID); err != nil {
			t.Fatal(err)
		}
		if err := store.Delete(ctx, uid, device(1).ID); !errors.Is(err, push.ErrNotFound) {
			t.Errorf("second Delete: %v", err)
		}
		if err := store.MarkSuccess(ctx, uid, device(1).ID, t0); !errors.Is(err, push.ErrNotFound) {
			t.Errorf("MarkSuccess: %v", err)
		}
		if list, err := store.List(ctx, uid); err != nil || len(list) != 0 {
			t.Errorf("List = %+v, %v", list, err)
		}
	})

	t.Run("sends are counted per person and day, up to the limit", func(t *testing.T) {
		uid, other := newUser(), newUser()
		for range 2 {
			if err := store.CountSend(ctx, uid, "2026-12-31", 2); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.CountSend(ctx, uid, "2026-12-31", 2); !errors.Is(err, push.ErrDailyLimit) {
			t.Errorf("third send: %v", err)
		}
		if err := store.CountSend(ctx, uid, "2027-01-01", 2); err != nil {
			t.Errorf("next day: %v", err)
		}
		if err := store.CountSend(ctx, other, "2026-12-31", 2); err != nil {
			t.Errorf("another person: %v", err)
		}
	})

	t.Run("a user ID that can't be stored under is refused", func(t *testing.T) {
		for _, uid := range []string{"", "a/b"} {
			_, listErr := store.List(ctx, uid)
			_, getErr := store.Get(ctx, uid, device(1).ID)
			_, saveErr := store.Save(ctx, uid, device(1), 10)
			for name, err := range map[string]error{
				"List": listErr, "Get": getErr, "Save": saveErr,
				"Delete":      store.Delete(ctx, uid, device(1).ID),
				"MarkSuccess": store.MarkSuccess(ctx, uid, device(1).ID, t0),
				"CountSend":   store.CountSend(ctx, uid, "2026-12-31", 2),
			} {
				if !errors.Is(err, push.ErrInvalidUser) || strings.Contains(err.Error(), "a/b") {
					t.Errorf("%s with user %q: %v", name, uid, err)
				}
			}
		}
	})
}
