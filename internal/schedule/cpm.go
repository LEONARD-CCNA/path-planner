// Package schedule works out when tasks can happen: the critical path, levelled resources, and how sure the finish is.
package schedule

import (
	"math"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
)

// Times of one task, in quarter-days from the start of the project.
type Times struct {
	EarlyStart, EarlyFinish, LateStart, LateFinish int
	Slack                                          int // how long it can slip without moving the end
	FreeSlack                                      int // how long it can slip without moving any other task
}

// Critical tasks have no slack: a day lost on one is a day lost on the project.
func (t Times) Critical() bool { return t.Slack == 0 }

// CriticalPath is the result of the two passes.
type CriticalPath struct {
	Tasks    []Times
	Finish   int
	Expected float64 // length of the critical path in days, before durations were rounded up
	Variance float64 // of that path, in days²
}

// earliest start that a link allows, given when the earlier task starts and ends.
func earliest(l plan.Link, start, finish, duration int) int {
	switch l.Kind {
	case "SS":
		return start + l.Lag
	case "FF":
		return finish + l.Lag - duration
	case "SF":
		return start + l.Lag - duration
	default:
		return finish + l.Lag
	}
}

// Analyse runs the forward and backward passes. Tasks must be in dependency order, as plan.Read leaves them.
func Analyse(tasks []plan.Task) CriticalPath {
	n := len(tasks)
	out := CriticalPath{Tasks: make([]Times, n)}
	for i, t := range tasks {
		start := 0
		for _, l := range t.Links {
			from := out.Tasks[l.From]
			start = max(start, earliest(l, from.EarlyStart, from.EarlyFinish, t.Duration))
		}
		out.Tasks[i].EarlyStart = start
		out.Tasks[i].EarlyFinish = start + t.Duration
		out.Finish = max(out.Finish, start+t.Duration)
	}

	for i := range out.Tasks {
		out.Tasks[i].LateFinish = out.Finish
		out.Tasks[i].FreeSlack = out.Finish - out.Tasks[i].EarlyFinish
	}
	for i := n - 1; i >= 0; i-- {
		me := &out.Tasks[i]
		me.LateStart = me.LateFinish - tasks[i].Duration
		me.Slack = me.LateStart - me.EarlyStart
		for _, l := range tasks[i].Links {
			from := &out.Tasks[l.From]
			d := tasks[l.From].Duration
			// How late the earlier task may finish so that this one still starts by its late start.
			var latest int
			switch l.Kind {
			case "SS":
				latest = me.LateStart - l.Lag + d
			case "FF":
				latest = me.LateFinish - l.Lag
			case "SF":
				latest = me.LateFinish - l.Lag + d
			default:
				latest = me.LateStart - l.Lag
			}
			from.LateFinish = min(from.LateFinish, latest)
			gap := me.EarlyStart - earliest(l, from.EarlyStart, from.EarlyFinish, tasks[i].Duration)
			from.FreeSlack = min(from.FreeSlack, gap)
		}
	}
	out.Expected, out.Variance = spread(tasks, out)
	return out
}

// spread adds up the expected length and the uncertainty along the critical path. When several paths are critical, the
// most uncertain one is used, because it is the one most likely to run late.
func spread(tasks []plan.Task, c CriticalPath) (expected, variance float64) {
	type sum struct{ variance, rounding float64 }
	best := make([]sum, len(tasks))
	top := sum{variance: -1}
	for i, t := range tasks {
		if !c.Tasks[i].Critical() {
			continue
		}
		for _, l := range t.Links {
			from := c.Tasks[l.From]
			drives := earliest(l, from.EarlyStart, from.EarlyFinish, t.Duration) == c.Tasks[i].EarlyStart
			if from.Critical() && drives && best[l.From].variance > best[i].variance {
				best[i] = best[l.From]
			}
		}
		best[i].variance += t.Variance()
		best[i].rounding += plan.Days(t.Duration) - t.Expected()
		if c.Tasks[i].EarlyFinish == c.Finish && best[i].variance > top.variance {
			top = best[i]
		}
	}
	return plan.Days(c.Finish) - top.rounding, max(top.variance, 0)
}

// Chance of finishing within a number of days, by the usual PERT method: the length of the critical path is taken to
// follow a normal distribution. It looks at one path only, so it is optimistic; Simulate is not.
func (c CriticalPath) Chance(days float64) float64 {
	gap := days - c.Expected
	if c.Variance == 0 {
		if gap >= -1e-9 {
			return 1
		}
		return 0
	}
	return 0.5 * math.Erfc(-gap/math.Sqrt(2*c.Variance))
}
