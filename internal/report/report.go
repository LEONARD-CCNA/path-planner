// Package report turns a worked-out project into text, a table for spreadsheets, or a page with a Gantt chart.
package report

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
	"github.com/LEONARD-CCNA/path-planner/internal/schedule"
)

const (
	levelTries = 400
	runs       = 5000
)

// Result is everything worked out about a project.
type Result struct {
	Plan     *plan.Plan
	Path     schedule.CriticalPath
	Level    schedule.Levelled
	Sim      schedule.Simulation
	Value    schedule.Value // only when the plan has a status date
	HasValue bool
}

// Work does all the sums.
func Work(p *plan.Plan) Result {
	r := Result{Plan: p, Path: schedule.Analyse(p.Tasks)}
	r.Level = schedule.Level(p, r.Path, levelTries)
	r.Sim = schedule.Simulate(p.Tasks, runs, 1)
	if !p.Status.IsZero() {
		r.HasValue = true
		r.Value = schedule.Measure(p.Tasks, r.Level.Start, p.Quarter(p.Status))
	}
	return r
}

func days(q int) string { return strconv.FormatFloat(plan.Days(q), 'f', -1, 64) }

func short(t time.Time) string { return t.Format("2 Jan") }

// lastDay is the day on which a task that ends at a quarter-day finishes.
func (r Result) lastDay(start, finish int) time.Time { return r.Plan.Date(max(finish-1, start)) }

func (r Result) critical() string {
	var ids []string
	for i, t := range r.Path.Tasks {
		if t.Critical() {
			ids = append(ids, r.Plan.Tasks[i].ID)
		}
	}
	return strings.Join(ids, " -> ")
}

// Text writes the report for a terminal.
func (r Result) Text(w io.Writer) error {
	p := r.Plan
	fmt.Fprintf(w, "%s\n\n", p.Name)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TASK\tESTIMATE\tEXPECTED\tEARLY START\tEARLY FINISH\tLATE START\tLATE FINISH\tSLACK\t")
	for i, t := range p.Tasks {
		c := r.Path.Tasks[i]
		mark := days(c.Slack)
		if c.Critical() {
			mark = "critical"
		}
		est := fmt.Sprintf("%g/%g/%g", t.Optimistic, t.Likely, t.Pessimistic)
		if t.Optimistic == t.Pessimistic {
			est = "fixed"
		}
		fmt.Fprintf(tw, "%s %s\t%s\t%.4g\t%s\t%s\t%s\t%s\t%s\t\n", t.ID, t.Name, est, t.Expected(), days(c.EarlyStart), days(c.EarlyFinish), days(c.LateStart), days(c.LateFinish), mark)
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	finish := plan.Days(r.Path.Finish)
	fmt.Fprintf(w, "\nCritical path: %s, %g working days, to %s\n", r.critical(), finish, r.lastDay(0, r.Path.Finish).Format("Mon 2 Jan 2006"))
	fmt.Fprintf(w, "Chance of making that: %.0f%% by the PERT formula, %.0f%% when every path is simulated\n", 100*r.Path.Chance(finish), 100*r.Sim.Chance(finish))
	fmt.Fprintf(w, "Allow %g days to be 80%% sure, %g to be 95%% sure\n", r.Sim.Within(0.8), r.Sim.Within(0.95))
	for i, share := range r.Sim.Critical {
		if !r.Path.Tasks[i].Critical() && share >= 0.1 {
			fmt.Fprintf(w, "Watch %s %s: it became critical in %.0f%% of the simulations\n", p.Tasks[i].ID, p.Tasks[i].Name, 100*share)
		}
	}

	if len(p.Resources) > 0 {
		fmt.Fprintln(w, "\nWith the people you have:")
		r.clashes(w)
		if extra := r.Level.Finish - r.Path.Finish; extra > 0 {
			fmt.Fprintf(w, "Levelled, the project takes %s days (%s more) and ends on %s\n", days(r.Level.Finish), days(extra), r.lastDay(0, r.Level.Finish).Format("Mon 2 Jan 2006"))
		} else {
			fmt.Fprintf(w, "Levelled, it still takes %s days\n", days(r.Level.Finish))
		}
		for i, t := range p.Tasks {
			if moved := r.Level.Start[i] - r.Path.Tasks[i].EarlyStart; moved > 0 {
				fmt.Fprintf(w, "  %s %s waits %s days, to %s\n", t.ID, t.Name, days(moved), short(p.Date(r.Level.Start[i])))
			}
		}
	}
	if r.HasValue {
		v := r.Value
		fmt.Fprintf(w, "\nAt %s: planned %.0f, earned %.0f, spent %.0f\n", p.Status.Format("2 Jan 2006"), v.Planned, v.Earned, v.Spent)
		fmt.Fprintf(w, "Schedule index %.2f (%s), cost index %.2f (%s)\n", v.SPI(), word(v.SPI(), "behind", "on time", "ahead"), v.CPI(), word(v.CPI(), "over budget", "on budget", "under budget"))
		fmt.Fprintf(w, "At this rate it will cost %.0f against a budget of %.0f\n", v.Forecast(), v.Budget)
	}
	return nil
}

func word(index float64, below, at, above string) string {
	switch {
	case index < 0.995:
		return below
	case index > 1.005:
		return above
	}
	return at
}

// clashes says where the early schedule asks for more people than there are.
func (r Result) clashes(w io.Writer) {
	starts := make([]int, len(r.Path.Tasks))
	for i, t := range r.Path.Tasks {
		starts[i] = t.EarlyStart
	}
	use := schedule.Usage(r.Plan, starts, r.Path.Finish)
	for _, name := range r.resourceNames() {
		have := r.Plan.Resources[name]
		over, peak := 0, 0
		for _, n := range use[name] {
			peak = max(peak, n)
			if n > have {
				over++
			}
		}
		if over > 0 {
			fmt.Fprintf(w, "The early schedule needs up to %d %s at once and there are %d, for %s days\n", peak, name, have, days(over))
		}
	}
}

func (r Result) resourceNames() []string {
	var names []string
	for name := range r.Plan.Resources {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// CSV writes one row for each task, with dates from the levelled schedule.
func (r Result) CSV(w io.Writer) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"id", "name", "days", "start", "finish", "slack_days", "critical"})
	for i, t := range r.Plan.Tasks {
		from, to := r.Level.Start[i], r.Level.Start[i]+t.Duration
		name := t.Name
		if strings.ContainsAny(name[:1], "=+-@") {
			name = "'" + name // so a spreadsheet doesn't run it as a formula
		}
		_ = out.Write([]string{t.ID, name, days(t.Duration), r.Plan.Date(from).Format(time.DateOnly), r.lastDay(from, to).Format(time.DateOnly), days(r.Path.Tasks[i].Slack), strconv.FormatBool(r.Path.Tasks[i].Critical())})
	}
	out.Flush()
	return out.Error()
}
