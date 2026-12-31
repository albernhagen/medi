// Command mockseed fills the local Firebase emulators with Medi's test people (MEDI-669): their sign-in
// accounts, the invite list and saved areas. compose.mock.yaml runs it once at start:
//
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
//	go run ./cmd/mockseed -project demo-medi
//
// It is a test tool, and the production image does not hold it (apps/api/Dockerfile). It refuses a project
// that is not demo- and an emulator address that is not local, before it makes any call. Running it again
// changes nothing that is already there.
package main

import (
	"bytes"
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
	"slices"
	"strconv"
	"strings"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/firestorerest"
	"medi/internal/placeregistry"
	"medi/internal/placeregistry/firestoreplaces"
)

// timeout bounds one run, every call included.
const timeout = time.Minute

// person is a test account. All are @example.com, which nobody can own.
type person struct {
	email   string
	invited bool
	areas   []area
}

type area struct {
	name, kind          string
	lat, lon, elevation float64 // elevation in feet, as cmd/mockproviders gives it
}

var people = []person{
	{email: "owner@example.com", invited: true}, // MEDI_OWNEREMAIL in compose.yaml
	{email: "friend1@example.com", invited: true, areas: []area{
		{"Red Mountain Pass", "pass", 37.8986, -107.7123, 11018},
		{"Berthoud Pass", "pass", 39.7983, -105.7769, 11307},
		{"Snoqualmie Pass", "pass", 47.4245, -121.4116, 3022},
		{"Rogers Pass", "pass", 51.3009, -117.5195, 4364},
	}},
	{email: "friend2@example.com", invited: true},
	{email: "stranger@example.com"},
}

func main() { os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr)) }

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mockseed", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the emulators' project, demo-<id> (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	firestore, auth := strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")), strings.TrimSpace(getenv("FIREBASE_AUTH_EMULATOR_HOST"))
	problem := refusal(*project, firestore, auth)
	if flags.NArg() != 0 {
		problem = "it takes no arguments but -project"
	}
	if problem != "" {
		fmt.Fprintf(stderr, "mockseed: %s. Nothing was changed.\n", problem)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := seed(ctx, *project, firestore, auth, stdout); err != nil {
		fmt.Fprintf(stderr, "mockseed: %v\n", err)
		return 1
	}
	return 0
}

// refusal says why the command must not run, or "".
func refusal(project, firestore, auth string) string {
	switch {
	case !strings.HasPrefix(project, "demo-") || strings.ContainsAny(project, "/?#% "):
		return fmt.Sprintf("-project must be a demo- project, which exists only on the emulators; got %q", project)
	case !local(firestore):
		return fmt.Sprintf("FIRESTORE_EMULATOR_HOST must be a local emulator, such as 127.0.0.1:8081; got %q", firestore)
	case !local(auth):
		return fmt.Sprintf("FIREBASE_AUTH_EMULATOR_HOST must be a local emulator, such as 127.0.0.1:9099; got %q", auth)
	}
	return ""
}

// localHosts are the only emulator hosts: this machine, or compose's firebase-emulators service.
var localHosts = []string{"127.0.0.1", "::1", "localhost", "firebase-emulators"}

func local(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	_, err = strconv.ParseUint(port, 10, 16)
	return err == nil && slices.Contains(localHosts, host)
}

func seed(ctx context.Context, project, firestore, auth string, stdout io.Writer) error {
	client, err := firestorerest.New(firestorerest.Options{ProjectID: project, EmulatorHost: firestore})
	if err != nil {
		return err
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: project, EmulatorHost: firestore})
	if err != nil {
		return err
	}
	store := firestoreareas.New(client)
	registry := placeregistry.NewService(firestoreplaces.New(client), time.Now)
	for _, p := range people {
		userID, err := signIn(ctx, auth, p.email)
		if err != nil {
			return fmt.Errorf("make the account %s: %w", p.email, err)
		}
		status := "not invited"
		if p.invited {
			if err := invites.Add(ctx, p.email); err != nil {
				return fmt.Errorf("invite %s: %w", p.email, err)
			}
			status = "invited"
		}
		added, err := addAreas(ctx, store, registry, userID, p.areas)
		if err != nil {
			return fmt.Errorf("save the areas of %s: %w", p.email, err)
		}
		fmt.Fprintf(stdout, "%s: %s, %d areas added\n", p.email, status, added)
	}
	return nil
}

// addAreas saves the areas the user doesn't have by name yet, each linked to its shared place, and returns
// how many.
func addAreas(ctx context.Context, store *firestoreareas.Store, registry *placeregistry.Service, userID string, wanted []area) (int, error) {
	if len(wanted) == 0 {
		return 0, nil
	}
	saved, err := store.List(ctx, userID)
	if err != nil {
		return 0, err
	}
	added := 0
	start := time.Now().UTC().Truncate(time.Microsecond)
	for i, a := range wanted {
		if slices.ContainsFunc(saved, func(s areas.Area) bool { return s.Name == a.name }) {
			continue
		}
		place, err := registry.AtPoint(ctx, a.name, a.kind, a.lat, a.lon, a.elevation)
		if err != nil {
			return added, err
		}
		elevations, err := areas.NormaliseElevations(place.ElevationFeet, nil)
		if err != nil {
			return added, err
		}
		if _, err := store.Create(ctx, userID, areas.Area{
			Name: a.name, Latitude: a.lat, Longitude: a.lon, PlaceName: a.name,
			PlaceID: place.ID, ElevationFeet: place.ElevationFeet, Elevations: elevations,
			// The Areas page lists the oldest first.
			CreatedAt: start.Add(time.Duration(i) * time.Millisecond),
		}, areas.MaxAreas); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}

// signIn signs a test Google account in on the Auth emulator, which makes it on first use, and returns its
// user ID. It sends what the sign-in page sends (signInOnEmulator in apps/web/lib/auth-client.ts), so the
// page later signs in to the same account.
func signIn(ctx context.Context, emulator, email string) (string, error) {
	sum := sha256.Sum256([]byte(email))
	credential, err := json.Marshal(map[string]any{"sub": hex.EncodeToString(sum[:])[:28], "email": email, "email_verified": true})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(map[string]any{
		"postBody":   url.Values{"id_token": {string(credential)}, "providerId": {"google.com"}}.Encode(),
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
	var answer struct {
		LocalID string `json:"localId"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil {
		return "", err
	}
	if answer.LocalID == "" {
		return "", errors.New("the Auth emulator gave no user ID")
	}
	return answer.LocalID, nil
}
