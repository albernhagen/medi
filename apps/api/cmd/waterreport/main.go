// Command waterreport compares raw and adjusted forecast water with what the stations measured, on days
// kept out of the fit (MEDI-359, ADR-0207), to help decide whether the adjusted figure may become the
// default. It reads what Medi already stored in Firestore, prints a report, writes nothing and calls
// nothing else: no Open-Meteo or station call.
//
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 waterreport -project demo-medi
//
// A demo- project uses the Firestore emulator. Any other project is the real one and needs
// GOOGLE_OAUTH_ACCESS_TOKEN, for example $(gcloud auth print-access-token).
//
// Exit codes: 0 when the report was printed; 1 when something stored could not be read, with no report
// printed; 2 for a bad setting.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"medi/internal/digest/firestorebackfill"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/measuredwater/firestorewater"
	"medi/internal/waterfactor"
	"medi/internal/waterfactor/firestorefactors"
)

// timeout bounds one run, every Firestore read included.
const timeout = 5 * time.Minute

const usage = "usage: waterreport -project <demo-<id> or the real project id>"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, time.Now))
}

// run is the whole command; it returns the exit code.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, now func() time.Time) int {
	flags := flag.NewFlagSet("waterreport", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the Firebase project: demo-<id> on the emulator, or the real one (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	opts, err := options(*project, strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")), strings.TrimSpace(getenv("GOOGLE_OAUTH_ACCESS_TOKEN")))
	if err != nil {
		fmt.Fprintf(stderr, "waterreport: %v. Nothing was read.\n%s\n", err, usage)
		return 2
	}
	client, err := firestorerest.New(opts)
	if err != nil {
		fmt.Fprintf(stderr, "waterreport: %v. Nothing was read.\n", err)
		return 2
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()

	history := storedHistory{measured: firestorewater.New(client, now), records: firestorerecords.New(client, now),
		backfill: firestorebackfill.New(client, now)}
	got, err := waterfactor.CompareHeldOut(ctx, firestorefactors.New(client), history, modelNames(), now())
	if err != nil {
		fmt.Fprintf(stderr, "waterreport: %v. No comparison was printed.\n", err)
		return 1
	}
	if _, err := stdout.Write(render(got)); err != nil {
		fmt.Fprintf(stderr, "waterreport: could not print the report: %v\n", err)
		return 1
	}
	return 0
}

// options picks the emulator for a demo- project and Google's Firestore for any other, or says what is
// wrong with the settings.
func options(project, emulator, token string) (firestorerest.Options, error) {
	opts := firestorerest.Options{ProjectID: project, EmulatorHost: emulator}
	demo := strings.HasPrefix(project, "demo-")
	switch {
	case project == "":
		return opts, errors.New("-project is required")
	case demo && emulator == "":
		return opts, errors.New("set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) for a demo- project")
	case demo:
		return opts, nil
	case emulator != "":
		return opts, errors.New("FIRESTORE_EMULATOR_HOST is set, but the project is a real one: unset it, or use a demo- project")
	case token == "":
		return opts, errors.New("set GOOGLE_OAUTH_ACCESS_TOKEN, for example to $(gcloud auth print-access-token)")
	}
	// A person's token, so Google asks which project's quota it uses.
	opts.Tokens, opts.UserProject = firestorerest.StaticToken(token), project
	return opts, nil
}

// render is the report as text.
func render(c waterfactor.Comparison) []byte {
	var out bytes.Buffer
	fmt.Fprintln(&out, "Raw and adjusted forecast water against measured water, on days kept out of the fit.")
	fmt.Fprintf(&out, "Factors fitted on %s to %s, compared on %s to %s.\n", c.FitFrom, c.FitTo, c.HeldOutFrom, c.HeldOutTo)
	fmt.Fprintln(&out, "Forecasts made 1 day ahead; water in inches. Error is the size of the difference between a forecast total and the measured total.")
	if len(c.Pairs) == 0 {
		fmt.Fprintln(&out, "\nNo location has stored water factors, so there is nothing to compare.")
		return out.Bytes()
	}

	fmt.Fprint(&out, "\nBy model, counting locations\n\n")
	table := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Model\tCompared\tMean raw error\tMean adjusted error\tAdjusted better\tRaw better\tTied\tNo data\tNo factor")
	line := func(name string, t waterfactor.Tally) {
		raw, adjusted := "-", "-"
		if t.Compared > 0 {
			raw, adjusted = hundredths(t.MeanRawError), hundredths(t.MeanAdjustedError)
		}
		fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%d\t%d\t%d\t%d\t%d\n", name, t.Compared, raw, adjusted,
			t.AdjustedBetter, t.RawBetter, t.Tied, t.NoData, t.NoFactor)
	}
	for _, m := range c.Models {
		line(m.Model, m.Tally)
	}
	line("all models", c.All)
	_ = table.Flush() // a bytes.Buffer never fails

	fmt.Fprint(&out, "\nBy station and model\n\n")
	table = tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Station\tModel\tLocation\tDays\tMeasured\tRaw\tAdjusted\tFactor\tRaw error\tAdjusted error\tResult")
	for _, p := range c.Pairs {
		days, measured, raw, rawError := "-", "-", "-", "-"
		if p.Outcome != waterfactor.NoData {
			days, measured, raw, rawError = fmt.Sprint(p.Days), hundredths(p.MeasuredInches), hundredths(p.RawInches), hundredths(p.RawError)
		}
		adjusted, factor, adjustedError := "-", "-", "-"
		if p.Outcome.Compared() {
			adjusted, factor, adjustedError = hundredths(p.AdjustedInches), hundredths(p.Factor), hundredths(p.AdjustedError)
		}
		fmt.Fprintf(table, "%s\t%s\t%.2f, %.2f\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.Station, p.Model,
			p.Point.Latitude(), p.Point.Longitude(), days, measured, raw, adjusted, factor, rawError, adjustedError, p.Outcome)
	}
	_ = table.Flush()
	return out.Bytes()
}

func hundredths(v float64) string { return fmt.Sprintf("%.2f", v) }
