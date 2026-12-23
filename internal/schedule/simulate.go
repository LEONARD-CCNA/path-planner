package schedule

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
)

// Simulation is what happened over many made-up runs of the project.
type Simulation struct {
	Finishes []float64 // in days, sorted
	Critical []float64 // for each task, the share of runs in which it was critical
}

// Simulate runs the project many times, drawing each duration from its three-point estimate. Unlike the PERT formula it
// follows every path, so it notices when a side path overtakes the critical one.
func Simulate(tasks []plan.Task, runs int, seed uint64) Simulation {
	rng := rand.New(rand.NewPCG(seed, 0))
	drawn := slices.Clone(tasks)
	out := Simulation{Finishes: make([]float64, runs), Critical: make([]float64, len(tasks))}
	for r := range runs {
		for i, t := range tasks {
			drawn[i].Duration = int(math.Round(draw(rng, t) * plan.Quarters))
		}
		c := Analyse(drawn)
		out.Finishes[r] = plan.Days(c.Finish)
		for i, t := range c.Tasks {
			if t.Critical() {
				out.Critical[i] += 1 / float64(runs)
			}
		}
	}
	slices.Sort(out.Finishes)
	return out
}

// Chance is the share of runs that finished within a number of days.
func (s Simulation) Chance(days float64) float64 {
	n, _ := slices.BinarySearch(s.Finishes, math.Nextafter(days, math.Inf(1)))
	return float64(n) / float64(len(s.Finishes))
}

// Within is the number of days that a share of the runs stayed inside.
func (s Simulation) Within(share float64) float64 {
	i := int(math.Ceil(share*float64(len(s.Finishes)))) - 1
	return s.Finishes[min(max(i, 0), len(s.Finishes)-1)]
}

// draw takes a duration from the PERT distribution: a beta distribution whose mean is (o + 4m + p) / 6.
func draw(rng *rand.Rand, t plan.Task) float64 {
	width := t.Pessimistic - t.Optimistic
	if width == 0 {
		return t.Likely
	}
	a := gamma(rng, 1+4*(t.Likely-t.Optimistic)/width)
	b := gamma(rng, 1+4*(t.Pessimistic-t.Likely)/width)
	return t.Optimistic + width*a/(a+b)
}

// gamma draws from a gamma distribution with shape k >= 1, by Marsaglia and Tsang's method.
func gamma(rng *rand.Rand, k float64) float64 {
	d := k - 1.0/3
	c := 1 / math.Sqrt(9*d)
	for {
		x := rng.NormFloat64()
		v := math.Pow(1+c*x, 3)
		if v > 0 && math.Log(1-rng.Float64()) < 0.5*x*x+d-d*v+d*math.Log(v) {
			return d * v
		}
	}
}
