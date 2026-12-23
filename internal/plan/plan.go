// Package plan reads a project file and checks that it makes sense.
package plan

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Quarters is how finely time is divided: a working day is four quarter-days of about two hours.
// Whole numbers keep the passes exact.
const Quarters = 4

// Link says how one task depends on another.
type Link struct {
	From int    // index of the earlier task
	Kind string // FS, SS, FF or SF
	Lag  int    // in quarter-days; negative means an overlap
}

// Task is one piece of work. Durations are in quarter-days.
type Task struct {
	ID, Name                        string
	Optimistic, Likely, Pessimistic float64 // in days, as given
	Duration                        int
	Links                           []Link
	Needs                           map[string]int
	Budget, Spent                   float64
	Done                            float64 // percent
}

// Expected is the PERT estimate, (o + 4m + p) / 6, in days.
func (t Task) Expected() float64 { return (t.Optimistic + 4*t.Likely + t.Pessimistic) / 6 }

// Variance of the PERT estimate, ((p - o) / 6)², in days².
func (t Task) Variance() float64 {
	sd := (t.Pessimistic - t.Optimistic) / 6
	return sd * sd
}

// Plan is a checked project, with its tasks in an order where everything comes after what it depends on.
type Plan struct {
	Name      string
	Start     time.Time
	Status    time.Time // zero if there is none
	Resources map[string]int
	Tasks     []Task
	workdays  [7]bool
	holidays  map[string]bool
}

type file struct {
	Name      string         `yaml:"name"`
	Start     string         `yaml:"start"`
	Status    string         `yaml:"status_date"`
	Workdays  []string       `yaml:"workdays"`
	Holidays  []string       `yaml:"holidays"`
	Resources map[string]int `yaml:"resources"`
	Tasks     []struct {
		ID       string         `yaml:"id"`
		Name     string         `yaml:"name"`
		Days     *float64       `yaml:"days"`
		Estimate []float64      `yaml:"estimate"`
		After    []string       `yaml:"after"`
		Needs    map[string]int `yaml:"needs"`
		Budget   float64        `yaml:"budget"`
		Spent    float64        `yaml:"spent"`
		Done     float64        `yaml:"done"`
	} `yaml:"tasks"`
}

var linkPattern = regexp.MustCompile(`^([^\s:]+?)(?::(FS|SS|FF|SF))?(?:\s*([+-])\s*(\d+(?:\.\d+)?)d?)?$`)

// Read parses a project and reports every problem it finds, not only the first.
func Read(r io.Reader) (*Plan, error) {
	data, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return nil, err
	}
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the project file is empty")
		}
		return nil, fmt.Errorf("the project file can't be read: %w", err)
	}

	var problems []error
	bad := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	date := func(what, text string) time.Time {
		t, err := time.Parse(time.DateOnly, text)
		if err != nil {
			bad("%s: %q is not a date like 2026-02-28", what, text)
		}
		return t
	}

	p := &Plan{Name: f.Name, Resources: f.Resources, holidays: map[string]bool{}}
	p.Start = date("start", f.Start)
	if f.Status != "" {
		p.Status = date("status_date", f.Status)
	}
	for _, h := range f.Holidays {
		p.holidays[date("holidays", h).Format(time.DateOnly)] = true
	}
	if len(f.Workdays) == 0 {
		f.Workdays = []string{"mon", "tue", "wed", "thu", "fri"}
	}
	names := []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	for _, d := range f.Workdays {
		i := slices.Index(names, strings.ToLower(d))
		if i < 0 {
			bad("workdays: %q should be one of mon, tue, wed, thu, fri, sat, sun", d)
			continue
		}
		p.workdays[i] = true
	}
	for name, n := range f.Resources {
		if n < 1 {
			bad("resources: there must be at least one %s", name)
		}
	}
	if len(f.Tasks) == 0 {
		bad("the project has no tasks")
	}

	index := map[string]int{}
	for i, t := range f.Tasks {
		if t.ID == "" || strings.ContainsAny(t.ID, ": \t") {
			bad("task %d needs an id with no spaces or colons", i+1)
		} else if _, twice := index[t.ID]; twice {
			bad("two tasks have the id %s", t.ID)
		}
		index[t.ID] = i
	}
	tasks := make([]Task, len(f.Tasks))
	for i, t := range f.Tasks {
		out := Task{ID: t.ID, Name: t.Name, Needs: t.Needs, Budget: t.Budget, Spent: t.Spent, Done: t.Done}
		if out.Name == "" {
			out.Name = t.ID
		}
		switch {
		case t.Days != nil && t.Estimate != nil:
			bad("%s: give days or an estimate, not both", t.ID)
		case t.Days != nil:
			out.Optimistic, out.Likely, out.Pessimistic = *t.Days, *t.Days, *t.Days
		case len(t.Estimate) == 3:
			out.Optimistic, out.Likely, out.Pessimistic = t.Estimate[0], t.Estimate[1], t.Estimate[2]
		default:
			bad("%s: give days, or an estimate of [optimistic, likely, pessimistic]", t.ID)
		}
		if out.Optimistic < 0 || out.Optimistic > out.Likely || out.Likely > out.Pessimistic || out.Pessimistic > 10_000 {
			bad("%s: an estimate runs from optimistic to pessimistic, and none can be negative", t.ID)
		}
		// Rounded up to the next quarter-day. The small allowance stops 7.000000001 becoming 7.25.
		out.Duration = int(math.Ceil(out.Expected()*Quarters - 1e-6))
		if t.Done < 0 || t.Done > 100 {
			bad("%s: done is a percentage from 0 to 100", t.ID)
		}
		for name, n := range t.Needs {
			have, known := f.Resources[name]
			switch {
			case !known:
				bad("%s needs %s, which isn't listed under resources", t.ID, name)
			case n < 1 || n > have:
				bad("%s needs %d %s, but the project has %d", t.ID, n, name, have)
			}
		}
		for _, text := range t.After {
			m := linkPattern.FindStringSubmatch(strings.TrimSpace(text))
			if m == nil {
				bad("%s: %q is not a link. Write B, B:SS or B:FF+2", t.ID, text)
				continue
			}
			from, known := index[m[1]]
			if !known {
				bad("%s comes after %s, which doesn't exist", t.ID, m[1])
				continue
			}
			link := Link{From: from, Kind: "FS"}
			if m[2] != "" {
				link.Kind = m[2]
			}
			if m[4] != "" {
				days, _ := strconv.ParseFloat(m[4], 64)
				link.Lag = int(math.Round(days * Quarters))
				if m[3] == "-" {
					link.Lag = -link.Lag
				}
			}
			out.Links = append(out.Links, link)
		}
		tasks[i] = out
	}
	if len(problems) == 0 {
		p.Tasks, err = inOrder(tasks)
		if err != nil {
			problems = append(problems, err)
		}
	}
	return p, errors.Join(problems...)
}

// inOrder sorts tasks so that each follows everything it depends on, or names the loop that makes this impossible.
func inOrder(tasks []Task) ([]Task, error) {
	const (
		unseen = iota
		open
		closed
	)
	state := make([]int, len(tasks))
	var order, trail []int
	var visit func(i int) error
	visit = func(i int) error {
		switch state[i] {
		case closed:
			return nil
		case open:
			var loop []string
			for _, j := range trail[slices.Index(trail, i):] {
				loop = append(loop, tasks[j].ID)
			}
			slices.Reverse(loop)
			return fmt.Errorf("these tasks wait for each other in a loop: %s", strings.Join(append(loop, loop[0]), " -> "))
		}
		state[i] = open
		trail = append(trail, i)
		for _, l := range tasks[i].Links {
			if err := visit(l.From); err != nil {
				return err
			}
		}
		trail = trail[:len(trail)-1]
		state[i] = closed
		order = append(order, i)
		return nil
	}
	for i := range tasks {
		if err := visit(i); err != nil {
			return nil, err
		}
	}
	place := make([]int, len(tasks))
	for to, from := range order {
		place[from] = to
	}
	sorted := make([]Task, len(tasks))
	for from, t := range tasks {
		for k := range t.Links {
			t.Links[k].From = place[t.Links[k].From]
		}
		sorted[place[from]] = t
	}
	return sorted, nil
}

// Days turns quarter-days into days.
func Days(quarters int) float64 { return float64(quarters) / Quarters }

// Works reports whether people work on a day.
func (p *Plan) Works(day time.Time) bool {
	return p.workdays[day.Weekday()] && !p.holidays[day.Format(time.DateOnly)]
}

// Date is the calendar day that holds a quarter-day. For a finish, ask about the quarter before it.
func (p *Plan) Date(quarter int) time.Time {
	day := p.Start
	for !p.Works(day) {
		day = day.AddDate(0, 0, 1)
	}
	for range max(quarter, 0) / Quarters {
		day = day.AddDate(0, 0, 1)
		for !p.Works(day) {
			day = day.AddDate(0, 0, 1)
		}
	}
	return day
}

// Quarter is how many quarter-days of work fall before the end of a date.
func (p *Plan) Quarter(date time.Time) int {
	n := 0
	for day := p.Start; !day.After(date); day = day.AddDate(0, 0, 1) {
		if p.Works(day) {
			n += Quarters
		}
	}
	return n
}
