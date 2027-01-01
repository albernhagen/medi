// Command mockseed is a test tool (MEDI-669, ADR-0285): it fills the Firebase emulators with the made-up data
// stack's test people, with a season of stored history for two of their areas (MEDI-686, internal/mockseason) and
// with two seasons of avalanches for the map (MEDI-692).
// compose.mock.yaml runs it once at each start; running it again changes nothing.
//
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 mockseed -project demo-medi
//
// With -avalanche-reports it also stores made-up avalanche reports (MEDI-690), for a stack without the stand-ins
// for the outside services. compose.mock.yaml leaves it off: there the API collects them from its stand-in.
//
// It refuses a project that is not demo- and an emulator address that is not local, before it calls anything.
// It is not in the production image.
package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // the history is dated in each area's time zone, in any image

	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/mockseason"
	"medi/internal/summary/firestoresummaries"
)

// timeout bounds one run. The history is 5 documents an area and day, for at most 450 days.
const timeout = 3 * time.Minute

// person is one test account.
type person struct {
	email   string
	invited bool
	areas   []areas.Area
}

// people are the test accounts docs/features/mock-data.md lists. The addresses are example.com's, which nobody has.
var people = []person{
	{email: "owner@example.com", invited: true},
	{email: "friend1@example.com", invited: true, areas: []areas.Area{
		{Name: "Red Mountain Pass", Latitude: 37.8986, Longitude: -107.7123, PlaceName: "San Juan County, Colorado, United States"},
		{Name: "Berthoud Pass", Latitude: 39.7982, Longitude: -105.7770, PlaceName: "Clear Creek County, Colorado, United States"},
		{Name: "Snoqualmie Pass", Latitude: 47.4240, Longitude: -121.4130, PlaceName: "King County, Washington, United States"},
		{Name: "Rogers Pass", Latitude: 51.3009, Longitude: -117.5195, PlaceName: "Columbia-Shuswap Regional District, British Columbia, Canada"},
	}},
	{email: "friend2@example.com", invited: true},
	{email: "stranger@example.com"},
}

// target is the emulators to fill, after settingsProblem has checked them.
type target struct{ project, firestore, auth string }

// stores is what the seed writes to.
type stores struct {
	invites interface {
		Add(ctx context.Context, email string) error
	}
	areas interface {
		List(ctx context.Context, userID string) ([]areas.Area, error)
		Create(ctx context.Context, userID string, area areas.Area, max int, onePerPoint bool) (areas.Area, error)
	}
	// signIn makes the person's account on the Auth emulator, or finds it, and returns its user ID.
	signIn func(ctx context.Context, email string) (string, error)
	// avalanches is Medi's stored avalanche reports.
	avalanches avalanchelog.Store
	// history stores the areas' season up to now, and two seasons of avalanches for the map.
	history func(ctx context.Context, now time.Time) error
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, open))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer, open func(target) (stores, error)) int {
	flags := flag.NewFlagSet("mockseed", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the emulators' project, which must start with demo- (required)")
	withReports := flags.Bool("avalanche-reports", false, "also store made-up avalanche reports near Rogers Pass and Whistler, as if they had just been collected")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	t := target{project: *project, firestore: getenv("FIRESTORE_EMULATOR_HOST"), auth: getenv("FIREBASE_AUTH_EMULATOR_HOST")}
	if problem := settingsProblem(t); problem != "" || flags.NArg() != 0 {
		fmt.Fprintf(stderr, "mockseed: %s. Nothing was changed.\n", cmp.Or(problem, "it takes no arguments but -project and -avalanche-reports"))
		return 2
	}
	s, err := open(t)
	if err != nil {
		fmt.Fprintf(stderr, "mockseed: %v. Nothing was changed.\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	now := time.Now()
	if err := seed(ctx, s, now); err != nil {
		fmt.Fprintf(stderr, "mockseed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%d test accounts, the history of %d areas and the avalanches of the map are in project %s on the emulators.\n", len(people), len(mockseason.Areas), t.project)
	if *withReports {
		stored, err := seedAvalanches(ctx, s.avalanches, now)
		if err != nil {
			fmt.Fprintf(stderr, "mockseed: store the avalanche reports: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "%d made-up avalanche reports are stored too.\n", stored)
	}
	return 0
}

// settingsProblem says what is wrong with the target, or "".
func settingsProblem(t target) string {
	if !strings.HasPrefix(t.project, "demo-") || strings.ContainsAny(t.project, "/?#%") {
		return fmt.Sprintf("-project must be a demo- project, which exists only on the emulators; got %q", t.project)
	}
	for name, address := range map[string]string{"FIRESTORE_EMULATOR_HOST": t.firestore, "FIREBASE_AUTH_EMULATOR_HOST": t.auth} {
		if !localAddress(address) {
			return fmt.Sprintf("%s must be a local emulator's host:port, such as 127.0.0.1:8081; got %q", name, address)
		}
	}
	return ""
}

// localAddress reports whether address is on this machine, or is compose's emulator service.
func localAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" || strings.Trim(port, "0123456789") != "" {
		return false
	}
	if host == "localhost" || host == "firebase-emulators" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// seed adds what is missing: accounts, invites, areas and their history.
func seed(ctx context.Context, s stores, now time.Time) error {
	for _, p := range people {
		userID, err := s.signIn(ctx, p.email)
		if err != nil {
			return fmt.Errorf("make the account %s: %w", p.email, err)
		}
		if p.invited {
			if err := s.invites.Add(ctx, p.email); err != nil {
				return fmt.Errorf("invite %s: %w", p.email, err)
			}
		}
		if len(p.areas) == 0 {
			continue
		}
		saved, err := s.areas.List(ctx, userID)
		if err != nil {
			return fmt.Errorf("list the areas of %s: %w", p.email, err)
		}
		has := map[string]bool{}
		for _, a := range saved {
			has[a.Name] = true
		}
		for i, a := range p.areas {
			if has[a.Name] {
				continue
			}
			// A second apart, so that they are listed in this order.
			a.CreatedAt = now.UTC().Truncate(time.Second).Add(time.Duration(i-len(p.areas)) * time.Second)
			if _, err := s.areas.Create(ctx, userID, a, areas.MaxAreas, false); err != nil {
				return fmt.Errorf("save %s for %s: %w", a.Name, p.email, err)
			}
		}
	}
	return s.history(ctx, now)
}

// seedAvalanches stores the made-up reports of the last 30 days and returns how many. The source then counts as
// just collected and read 30 days back, so the API asks nobody for the next 30 minutes. BackfillVersion stays
// empty, so the first real collection reads the whole history from today.
func seedAvalanches(ctx context.Context, store avalanchelog.Store, now time.Time) (int, error) {
	clock := func() time.Time { return now }
	source := avcanlog.New(avcanlogtest.Samples{Now: clock}, clock)
	from := now.UTC().AddDate(0, 0, -30).Format(time.DateOnly)
	batch, err := source.Collect(ctx, from, "")
	if err != nil {
		return 0, err
	}
	for i := range batch.Reports {
		batch.Reports[i].CollectedAt = now
	}
	if err := store.Save(ctx, batch.Reports); err != nil {
		return 0, err
	}
	return len(batch.Reports), store.UpdateState(ctx, source.Info().ID, func(avalanchelog.State) (avalanchelog.State, bool) {
		return avalanchelog.State{CollectedAt: now, BackfilledTo: from}, true
	})
}

func open(t target) (stores, error) {
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: t.project, EmulatorHost: t.firestore})
	if err != nil {
		return stores{}, err
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: t.project, EmulatorHost: t.firestore})
	if err != nil {
		return stores{}, err
	}
	history := mockseason.Stores{Avalanches: firestorehistory.New(client, time.Now),
		Forecasts: firestorerecords.New(client, time.Now), Summaries: firestoresummaries.New(client)}
	avalanches := firestorelog.New(client)
	return stores{
		invites:    invites,
		areas:      firestoreareas.New(client),
		avalanches: avalanches,
		signIn: func(ctx context.Context, email string) (string, error) {
			return signIn(ctx, t.auth, email)
		},
		history: func(ctx context.Context, now time.Time) error {
			return errors.Join(mockseason.Seed(ctx, history, now), mockseason.SeedMap(ctx, avalanches, now))
		},
	}, nil
}

// signIn is the call the sign-in page makes to the emulator (signInOnEmulator in apps/web/lib/auth-client.ts),
// with the same made-up Google account, so the person who signs in there is the one with these areas.
func signIn(ctx context.Context, emulator, email string) (string, error) {
	subject := sha256.Sum256([]byte(email))
	account, err := json.Marshal(map[string]any{"sub": hex.EncodeToString(subject[:])[:28], "email": email, "email_verified": true})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(map[string]any{
		"postBody":   url.Values{"id_token": {string(account)}, "providerId": {"google.com"}}.Encode(),
		"requestUri": "http://localhost", "returnSecureToken": true,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+emulator+"/identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key=demo-medi-key", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the Auth emulator answered %d", resp.StatusCode)
	}
	var out struct {
		LocalID string `json:"localId"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("read the Auth emulator's answer: %w", err)
	}
	if out.LocalID == "" {
		return "", errors.New("the Auth emulator gave no user ID")
	}
	return out.LocalID, nil
}
