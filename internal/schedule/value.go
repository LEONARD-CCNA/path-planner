package schedule

import (
	"github.com/LEONARD-CCNA/path-planner/internal/plan"
)

// Value compares what was planned, done and spent by a date (earned value management).
type Value struct {
	Budget  float64
	Planned float64 // budget of the work that should be done by now
	Earned  float64 // budget of the work that is done
	Spent   float64
}

// SPI below 1 means behind schedule.
func (v Value) SPI() float64 { return ratio(v.Earned, v.Planned) }

// CPI below 1 means over budget.
func (v Value) CPI() float64 { return ratio(v.Earned, v.Spent) }

// Forecast is what the whole project will cost if the rest goes as the work so far has.
func (v Value) Forecast() float64 {
	if v.CPI() == 0 {
		return v.Budget
	}
	return v.Budget / v.CPI()
}

func ratio(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

// Measure takes a schedule's start times and the quarter-days that have passed.
func Measure(tasks []plan.Task, start []int, now int) Value {
	var v Value
	for i, t := range tasks {
		share := 0.0
		switch {
		case now >= start[i]+t.Duration:
			share = 1
		case now > start[i]:
			share = float64(now-start[i]) / float64(t.Duration)
		}
		v.Budget += t.Budget
		v.Planned += t.Budget * share
		v.Earned += t.Budget * t.Done / 100
		v.Spent += t.Spent
	}
	return v
}
