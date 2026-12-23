package plan

import (
	"strings"
	"testing"
	"time"
)

func read(t *testing.T, text string) *Plan {
	t.Helper()
	p, err := Read(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEstimates(t *testing.T) {
	p := read(t, "start: 2026-02-02\ntasks: [{id: A, estimate: [1, 2, 9]}, {id: B, estimate: [4, 7, 9]}, {id: C, days: 2.5}]")
	want := []struct {
		expected, variance float64
		quarters           int
	}{{3, 64.0 / 36, 12}, {41.0 / 6, 25.0 / 36, 28}, {2.5, 0, 10}}
	for i, w := range want {
		got := p.Tasks[i]
		if got.Expected() != w.expected || got.Variance()-w.variance > 1e-12 || got.Duration != w.quarters {
			t.Errorf("%s: %v days, variance %v, %d quarters; want %v", got.ID, got.Expected(), got.Variance(), got.Duration, w)
		}
	}
}

func TestLinksAndOrder(t *testing.T) {
	p := read(t, `
start: 2026-02-02
tasks:
  - {id: B, days: 1, after: [A, "C:SS+2", "D:FF - 0.5d", "E:SF"]}
  - {id: A, days: 1}
  - {id: C, days: 1}
  - {id: D, days: 1}
  - {id: E, days: 1}`)
	last := p.Tasks[4]
	if last.ID != "B" {
		t.Fatalf("B should come after everything it depends on, got order ending in %s", last.ID)
	}
	want := []struct {
		id, kind string
		lag      int
	}{{"A", "FS", 0}, {"C", "SS", 8}, {"D", "FF", -2}, {"E", "SF", 0}}
	for i, w := range want {
		l := last.Links[i]
		if p.Tasks[l.From].ID != w.id || l.Kind != w.kind || l.Lag != w.lag {
			t.Errorf("link %d is %+v, want %+v", i, l, w)
		}
	}
}

func TestEveryProblemIsReported(t *testing.T) {
	_, err := Read(strings.NewReader(`
start: soon
resources: {dev: 1}
tasks:
  - {id: A, days: 1, needs: {dev: 2, cook: 1}}
  - {id: A, estimate: [5, 2, 9]}
  - {id: C, after: [Z, "A:XX"]}`))
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{`"soon" is not a date`, "needs 2 dev, but the project has 1", "cook, which isn't listed", "two tasks have the id A", "runs from optimistic to pessimistic", "C: give days", "comes after Z, which doesn't exist", `"A:XX" is not a link`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

func TestALoopIsNamed(t *testing.T) {
	_, err := Read(strings.NewReader("start: 2026-02-02\ntasks: [{id: A, days: 1, after: [C]}, {id: B, days: 1, after: [A]}, {id: C, days: 1, after: [B]}]"))
	if err == nil || !strings.Contains(err.Error(), "in a loop: ") || strings.Count(err.Error(), "->") != 3 {
		t.Errorf("got %v", err)
	}
}

func TestAMisspelledFieldIsRefused(t *testing.T) {
	if _, err := Read(strings.NewReader("start: 2026-02-02\ntasks: [{id: A, day: 1}]")); err == nil {
		t.Error("day in place of days went unnoticed")
	}
}

func TestDatesSkipWeekendsAndHolidays(t *testing.T) {
	p := read(t, "start: 2026-04-01\nholidays: [2026-04-03, 2026-04-06]\ntasks: [{id: A, days: 1}]")
	// Wednesday, Thursday, then Good Friday, a weekend and Easter Monday off
	for quarter, want := range map[int]string{0: "2026-04-01", 3: "2026-04-01", 4: "2026-04-02", 8: "2026-04-07"} {
		if got := p.Date(quarter).Format(time.DateOnly); got != want {
			t.Errorf("quarter %d is on %s, want %s", quarter, got, want)
		}
	}
	if got := p.Quarter(p.Date(8)); got != 12 {
		t.Errorf("three working days should be 12 quarters, got %d", got)
	}
}
