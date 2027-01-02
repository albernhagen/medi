package avalanchelog_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
)

// slid is a report of avalanches with these destructive sizes; 0 is one without a size.
func slid(source, id, on string, sizes ...float64) avalanchelog.Report {
	r := avalanchelogtest.Report(source, id, on)
	for _, size := range sizes {
		a := avalanchelog.Avalanche{Trigger: avalanchelog.TriggerNatural}
		if size > 0 {
			a.DestructiveSize = avalanchelogtest.Number(size)
		}
		r.Avalanches = append(r.Avalanches, a)
	}
	return r
}

func TestRecent_GivenAnOldCollection_ThenItCountsWhatIsStoredAndAsksNoSource(t *testing.T) {
	far := slid("avcan", "far", "2026-12-25", 4)
	far.Latitude = lat + 0.46 // 51 km
	source := &fakeSource{reports: []avalanchelog.Report{slid("avcan", "a", "2026-12-25", 2.5, 0), slid("avcan", "b", "2026-12-24", 1),
		report("quiet", "2026-12-24"), slid("avcan", "before", "2026-12-18", 3), far}}
	service, _, c, _ := setup(source, true)
	near(t, service, 7)
	asked := len(source.requests())
	c.add(3 * time.Hour)

	got, err := service.Recent(t.Context(), lat, lon)
	want := &avalanchelog.Recent{Avalanches: 3, LargestSize: avalanchelogtest.Number(2.5), Sources: []avalanchelog.Info{source.Info()}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("recent = %+v, %v; want %+v", got, err, want)
	}
	if now := len(source.requests()); now != asked {
		t.Errorf("the source was asked %d more times", now-asked)
	}
	if got, err := service.Recent(t.Context(), 89, lon); err != nil || got == nil || got.Avalanches != 0 {
		t.Errorf("near the pole: %+v, %v; want none", got, err)
	}
}

func TestRecent_GivenCAICsRecords_ThenTheyAreNeitherCountedNorCredited(t *testing.T) {
	p := pagedLog(0)
	public := &fakeSource{}
	p.service = avalanchelog.NewService(p.store, []avalanchelog.Source{public}, p.opts)
	p.read(t, 7, reader)
	if err := p.store.Save(t.Context(), []avalanchelog.Report{slid(avalanchelog.CAIC, "c", "2026-12-25", 4), slid("avcan", "a", "2026-12-25", 2)}); err != nil {
		t.Fatal(err)
	}
	if found := avalanchelog.Summarise(p.read(t, 7, reader).Reports); found.Avalanches != 2 {
		t.Fatalf("a reader of CAIC finds %d avalanches, want 2", found.Avalanches)
	}
	got, err := p.service.Recent(t.Context(), lat, lon)
	if err != nil || got == nil || got.Avalanches != 1 || *got.LargestSize != 2 || !reflect.DeepEqual(got.Sources, []avalanchelog.Info{public.Info()}) {
		t.Errorf("recent = %+v, %v; want Avalanche Canada's one", got, err)
	}
}

// A store nobody could fill for days holds none of the newest reports, so its count, 0 or not, isn't the week's.
func TestRecent_GivenASourceFailingForDays_ThenNobodyCanSay(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{slid("avcan", "a", "2026-12-25", 2)}}
	service, _, c, _ := setup(source, false)
	near(t, service, 7)
	source.err = errors.New("avalanche canada answered 503")
	for range 6 {
		c.add(24 * time.Hour)
		near(t, service, 7)
	}
	for name, at := range map[string]float64{"near a report": lat, "with none near": lat + 5} {
		if got, err := service.Recent(t.Context(), at, lon); got != nil || err != nil {
			t.Errorf("%s: %+v, %v; want nil", name, got, err)
		}
	}
}

func TestRecent_GivenNoCollectionInTheLastDay_ThenNobodyCanSay(t *testing.T) {
	source := &fakeSource{}
	service, _, c, _ := setup(source, false)
	if got, err := service.Recent(t.Context(), lat, lon); got != nil || err != nil {
		t.Errorf("never read: %+v, %v; want nil", got, err)
	}
	near(t, service, 7)
	c.add(24 * time.Hour)
	if got, err := service.Recent(t.Context(), lat, lon); got == nil || err != nil {
		t.Errorf("read 24 hours ago: %+v, %v; want a count", got, err)
	}
	c.add(time.Second)
	if got, err := service.Recent(t.Context(), lat, lon); got != nil || err != nil {
		t.Errorf("read more than 24 hours ago: %+v, %v; want nil", got, err)
	}
	_, _, _, opts := setup(source, false)
	broken := avalanchelog.NewService(brokenStore{memorylog.New()}, []avalanchelog.Source{source}, opts)
	if got, err := broken.Recent(t.Context(), lat, lon); got != nil || err == nil {
		t.Errorf("a store that can't be read: %+v, %v; want an error", got, err)
	}
}
