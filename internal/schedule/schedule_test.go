package schedule

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
)

func fixed(quarters int, links ...plan.Link) plan.Task {
	d := plan.Days(quarters)
	return plan.Task{Optimistic: d, Likely: d, Pessimistic: d, Duration: quarters, Links: links}
}

func fs(from int) plan.Link { return plan.Link{From: from, Kind: "FS"} }

func TestTheTwoPasses(t *testing.T) {
	// A(3) -> B(4) -> D(2), and A -> C(1) -> D
	c := Analyse([]plan.Task{fixed(3), fixed(4, fs(0)), fixed(1, fs(0)), fixed(2, fs(1), fs(2))})
	want := []Times{{0, 3, 0, 3, 0, 0}, {3, 7, 3, 7, 0, 0}, {3, 4, 6, 7, 3, 3}, {7, 9, 7, 9, 0, 0}}
	for i, w := range want {
		if c.Tasks[i] != w {
			t.Errorf("task %d: %+v, want %+v", i, c.Tasks[i], w)
		}
	}
}

func TestEachKindOfLink(t *testing.T) {
	for kind, want := range map[string]int{"FS": 7, "SS": 2, "FF": 4, "SF": 0} {
		// A lasts 5 and B lasts 3, with a lag of 2
		c := Analyse([]plan.Task{fixed(5), fixed(3, plan.Link{From: 0, Kind: kind, Lag: 2})})
		if got := c.Tasks[1].EarlyStart; got != want {
			t.Errorf("%s: B starts at %d, want %d", kind, got, want)
		}
	}
}

func TestThePertChance(t *testing.T) {
	task := plan.Task{Optimistic: 4, Likely: 7, Pessimistic: 16, Duration: 32} // expected 8, standard deviation 2
	c := Analyse([]plan.Task{task})
	for days, want := range map[float64]float64{8: 0.5, 10: 0.8413, 4: 0.0228} {
		if got := c.Chance(days); math.Abs(got-want) > 1e-4 {
			t.Errorf("chance of %v days is %.4f, want %v", days, got, want)
		}
	}
	if sure := Analyse([]plan.Task{fixed(4)}); sure.Chance(1) != 1 || sure.Chance(0.9) != 0 {
		t.Error("a fixed task should finish exactly on time")
	}
}

// project makes a random but valid project, the same one for the same seed.
func project(seed uint64) *plan.Plan {
	rng := rand.New(rand.NewPCG(seed, 7))
	p := &plan.Plan{Resources: map[string]int{"dev": 1 + rng.IntN(3), "tester": 1}}
	kinds := []string{"FS", "FS", "FS", "SS", "FF", "SF"}
	for i := range 2 + rng.IntN(9) {
		t := fixed(rng.IntN(12))
		t.ID = fmt.Sprint(i)
		for j := range i {
			if rng.Float64() < 0.3 {
				t.Links = append(t.Links, plan.Link{From: j, Kind: kinds[rng.IntN(len(kinds))], Lag: rng.IntN(7) - 2})
			}
		}
		t.Needs = map[string]int{}
		if rng.Float64() < 0.8 {
			t.Needs["dev"] = 1 + rng.IntN(p.Resources["dev"])
		}
		if rng.Float64() < 0.2 {
			t.Needs["tester"] = 1
		}
		p.Tasks = append(p.Tasks, t)
	}
	return p
}

// Slack means something exact: a task can slip by all of it with no effect, and by one more with some. This pushes
// every task of 500 random projects by both amounts and sees what happens to the end.
func TestSlackIsExactlyWhatATaskCanLose(t *testing.T) {
	for seed := range uint64(500) {
		p := project(seed)
		c := Analyse(p.Tasks)
		for i := range p.Tasks {
			for _, slip := range []int{c.Tasks[i].Slack, c.Tasks[i].Slack + 1} {
				if got, late := finishWhenDelayed(p.Tasks, c, i, slip), slip > c.Tasks[i].Slack; (got > c.Finish) != late {
					t.Fatalf("project %d, task %d, slack %d: slipping %d moves the end from %d to %d", seed, i, c.Tasks[i].Slack, slip, c.Finish, got)
				}
			}
		}
	}
}

func finishWhenDelayed(tasks []plan.Task, c CriticalPath, late, by int) int {
	start := make([]int, len(tasks))
	finish := 0
	for i, t := range tasks {
		if i == late {
			start[i] = c.Tasks[i].EarlyStart + by
		}
		for _, l := range t.Links {
			start[i] = max(start[i], earliest(l, start[l.From], start[l.From]+tasks[l.From].Duration, t.Duration))
		}
		finish = max(finish, start[i]+t.Duration)
	}
	return finish
}

func TestALevelledScheduleBreaksNoRules(t *testing.T) {
	for seed := range uint64(500) {
		p := project(seed)
		c := Analyse(p.Tasks)
		s := Level(p, c, 20)
		if s.Finish < c.Finish {
			t.Fatalf("project %d: %d is shorter than the critical path, %d", seed, s.Finish, c.Finish)
		}
		for name, use := range Usage(p, s.Start, s.Finish) {
			for q, n := range use {
				if n > p.Resources[name] {
					t.Fatalf("project %d uses %d %s at %d and has %d", seed, n, name, q, p.Resources[name])
				}
			}
		}
		for i, task := range p.Tasks {
			for _, l := range task.Links {
				if s.Start[i] < earliest(l, s.Start[l.From], s.Start[l.From]+p.Tasks[l.From].Duration, task.Duration) {
					t.Fatalf("project %d: task %d starts before its %s link allows", seed, i, l.Kind)
				}
			}
		}
	}
}

func TestLevellingFindsTheBestOrder(t *testing.T) {
	// One person. Whatever the order, three jobs of 4, 3 and 2 take 9.
	p := &plan.Plan{Resources: map[string]int{"dev": 1}, Tasks: []plan.Task{fixed(4), fixed(3), fixed(2)}}
	for i := range p.Tasks {
		p.Tasks[i].Needs = map[string]int{"dev": 1}
	}
	if s := Level(p, Analyse(p.Tasks), 50); s.Finish != 9 {
		t.Errorf("took %d, want 9", s.Finish)
	}
}

func TestSimulation(t *testing.T) {
	one := plan.Task{Optimistic: 5, Likely: 8, Pessimistic: 17, Duration: 36}
	alone := Simulate([]plan.Task{one}, 20_000, 1)
	mean := 0.0
	for _, d := range alone.Finishes {
		mean += d / float64(len(alone.Finishes))
	}
	if math.Abs(mean-one.Expected()) > 0.05 {
		t.Errorf("the mean is %.3f, want about %v", mean, one.Expected())
	}
	if lo, hi := alone.Finishes[0], alone.Finishes[len(alone.Finishes)-1]; lo < 5 || hi > 17 {
		t.Errorf("durations ran from %v to %v, outside 5 to 17", lo, hi)
	}
	// Four such tasks side by side are only as fast as the slowest, which the PERT formula misses.
	four := []plan.Task{one, one, one, one}
	if sim, formula := Simulate(four, 5000, 1).Chance(9), Analyse(four).Chance(9); sim > 0.2 || formula < 0.49 {
		t.Errorf("simulated %.2f and by formula %.2f; the simulation should be far less hopeful", sim, formula)
	}
	if a, b := Simulate(four, 500, 3), Simulate(four, 500, 3); a.Within(0.8) != b.Within(0.8) {
		t.Error("the same seed gave two answers")
	}
}

func TestEarnedValue(t *testing.T) {
	tasks := []plan.Task{fixed(10), fixed(10, fs(0))}
	tasks[0].Budget, tasks[0].Done, tasks[0].Spent = 1000, 100, 1250
	tasks[1].Budget, tasks[1].Done = 2000, 0
	v := Measure(tasks, []int{0, 10}, 15) // all of the first and half of the second should be done
	if v.Planned != 2000 || v.Earned != 1000 || v.SPI() != 0.5 || v.CPI() != 0.8 || v.Forecast() != 3750 {
		t.Errorf("%+v, SPI %v, CPI %v, forecast %v", v, v.SPI(), v.CPI(), v.Forecast())
	}
}
