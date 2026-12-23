package schedule

import (
	"cmp"
	"math/rand/v2"
	"slices"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
)

// Levelled is a schedule in which nobody is asked to be in two places at once.
type Levelled struct {
	Start  []int
	Finish int
}

// Usage counts how much of each resource a schedule uses in each quarter-day.
func Usage(p *plan.Plan, start []int, finish int) map[string][]int {
	use := map[string][]int{}
	for name := range p.Resources {
		use[name] = make([]int, finish)
	}
	for i, t := range p.Tasks {
		for name, n := range t.Needs {
			for q := start[i]; q < start[i]+t.Duration; q++ {
				use[name][q] += n
			}
		}
	}
	return use
}

// Level delays tasks until the people they need are free. Finding the shortest such schedule is a famously hard
// problem, so this builds many good ones and keeps the best: first by a few sensible orders, then by shuffles of them.
// The same plan always gives the same answer.
func Level(p *plan.Plan, c CriticalPath, tries int) Levelled {
	rules := []func(i int) float64{
		func(i int) float64 { return float64(c.Tasks[i].LateStart) },
		func(i int) float64 { return float64(c.Tasks[i].LateFinish) },
		func(i int) float64 { return float64(c.Tasks[i].Slack) },
		func(i int) float64 { return -float64(p.Tasks[i].Duration) },
	}
	rng := rand.New(rand.NewPCG(1, 2))
	var best Levelled
	rank := make([]float64, len(p.Tasks))
	for try := range max(tries, len(rules)) {
		for i := range rank {
			rank[i] = rules[try%len(rules)](i)
			if try >= len(rules) {
				rank[i] += rng.Float64() * float64(c.Finish) / 4
			}
		}
		if s := build(p, rank); best.Start == nil || s.Finish < best.Finish {
			best = s
		}
		if best.Finish == c.Finish {
			break // it can't be shorter than the critical path
		}
	}
	return best
}

// build places tasks one at a time, lowest rank first among those whose earlier tasks are placed, each at the first
// moment when its links allow it and its resources are free throughout.
func build(p *plan.Plan, rank []float64) Levelled {
	n := len(p.Tasks)
	horizon := 1
	for _, t := range p.Tasks {
		horizon += t.Duration
		for _, l := range t.Links {
			horizon += max(l.Lag, 0)
		}
	}
	free := map[string][]int{}
	for name, have := range p.Resources {
		free[name] = slices.Repeat([]int{have}, 2*horizon)
	}
	out := Levelled{Start: make([]int, n)}
	placed := make([]bool, n)
	for range n {
		next := -1
		for i, t := range p.Tasks {
			ready := !placed[i] && !slices.ContainsFunc(t.Links, func(l plan.Link) bool { return !placed[l.From] })
			if ready && (next < 0 || cmp.Less(rank[i], rank[next])) {
				next = i
			}
		}
		t := p.Tasks[next]
		at := 0
		for _, l := range t.Links {
			at = max(at, earliest(l, out.Start[l.From], out.Start[l.From]+p.Tasks[l.From].Duration, t.Duration))
		}
		for clash := true; clash; {
			clash = false
			for name, need := range t.Needs {
				// Jump past the last busy moment in the window. Nothing earlier can work.
				for q := at + t.Duration - 1; q >= at; q-- {
					if free[name][q] < need {
						at, clash = q+1, true
						break
					}
				}
			}
		}
		for name, need := range t.Needs {
			for q := at; q < at+t.Duration; q++ {
				free[name][q] -= need
			}
		}
		out.Start[next], placed[next] = at, true
		out.Finish = max(out.Finish, at+t.Duration)
	}
	return out
}
