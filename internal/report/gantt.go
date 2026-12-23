package report

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
	"github.com/LEONARD-CCNA/path-planner/internal/schedule"
)

//go:embed page.html
var files embed.FS

var page = template.Must(template.New("page.html").Funcs(template.FuncMap{
	"percent": func(f float64) string { return fmt.Sprintf("%.0f%%", 100*f) },
	"days":    days,
}).ParseFS(files, "page.html"))

const (
	labelWidth = 230
	chartWidth = 760
	rowHeight  = 28
	barHeight  = 16
)

func (r Result) scale() float64 {
	return chartWidth / float64(max(r.Level.Finish, r.Path.Finish, 1))
}

// Gantt draws the levelled schedule. A thin line before a bar shows how far levelling moved it.
func (r Result) Gantt() template.HTML {
	p, scale := r.Plan, r.scale()
	height := 34 + rowHeight*len(p.Tasks) + 6
	var b strings.Builder
	width := labelWidth + chartWidth + 10
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="Gantt chart">`, width, height)
	r.weeks(&b, scale, height)
	x := func(q int) float64 { return labelWidth + float64(q)*scale }
	middle := func(i int) int { return 34 + rowHeight*i + rowHeight/2 }
	for i, t := range p.Tasks {
		for _, l := range t.Links {
			from := r.Level.Start[l.From]
			if l.Kind == "FS" || l.Kind == "FF" {
				from += p.Tasks[l.From].Duration
			}
			to := r.Level.Start[i]
			if l.Kind == "FF" || l.Kind == "SF" {
				to += t.Duration
			}
			fmt.Fprintf(&b, `<path class="link" d="M%.1f %dV%d"/>`, x(from), middle(l.From)+barHeight/2, middle(i))
			if from != to {
				fmt.Fprintf(&b, `<path class="link" d="M%.1f %dH%.1f"/>`, x(from), middle(i), x(to))
			}
		}
	}
	for i, t := range p.Tasks {
		start, y := r.Level.Start[i], middle(i)
		class := "bar"
		if r.Path.Tasks[i].Critical() {
			class = "bar critical"
		}
		fmt.Fprintf(&b, `<text x="0" y="%d">%s</text>`, y+4, template.HTMLEscapeString(clip(t.ID+"  "+t.Name, 34)))
		if early := r.Path.Tasks[i].EarlyStart; early < start {
			fmt.Fprintf(&b, `<path class="moved" d="M%.1f %dH%.1f"/>`, x(early), y, x(start))
		}
		w := max(float64(t.Duration)*scale-1, 2)
		title := template.HTMLEscapeString(fmt.Sprintf("%s: %s days, %s to %s", t.Name, days(t.Duration), short(p.Date(start)), short(r.lastDay(start, start+t.Duration))))
		fmt.Fprintf(&b, `<g class="%s"><title>%s</title><rect x="%.1f" y="%d" width="%.1f" height="%d" rx="3"/>`, class, title, x(start), y-barHeight/2, w, barHeight)
		if t.Done > 0 {
			fmt.Fprintf(&b, `<rect class="done" x="%.1f" y="%d" width="%.1f" height="4"/>`, x(start), y+barHeight/2-4, w*t.Done/100)
		}
		b.WriteString(`</g>`)
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String()) //nolint:gosec // every piece of the user's text is escaped above
}

// Load draws how many people a schedule needs over time, against how many there are.
func (r Result) Load(name string) template.HTML {
	scale, have := r.scale(), r.Plan.Resources[name]
	early := make([]int, len(r.Path.Tasks))
	for i, t := range r.Path.Tasks {
		early[i] = t.EarlyStart
	}
	before := schedule.Usage(r.Plan, early, r.Path.Finish)[name]
	after := schedule.Usage(r.Plan, r.Level.Start, r.Level.Finish)[name]
	top := have
	for _, n := range before {
		top = max(top, n)
	}
	const height = 90
	unit := float64(height-10) / float64(top)
	outline := func(use []int) string {
		var d strings.Builder
		fmt.Fprintf(&d, "M%d %d", labelWidth, height)
		for q, n := range use {
			fmt.Fprintf(&d, "V%.1fH%.1f", height-float64(n)*unit, labelWidth+float64(q+1)*scale)
		}
		fmt.Fprintf(&d, "V%dZ", height)
		return d.String()
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="%s needed over time">`, labelWidth+chartWidth+10, height+4, template.HTMLEscapeString(name))
	fmt.Fprintf(&b, `<path class="after" d="%s"/><path class="before" d="%s"/>`, outline(after), outline(before))
	limit := height - float64(have)*unit
	fmt.Fprintf(&b, `<path class="limit" d="M%d %.1fH%d"/><text x="0" y="%.1f">%s: %d available</text></svg>`, labelWidth, limit, labelWidth+chartWidth, limit+4, template.HTMLEscapeString(clip(name, 18)), have)
	return template.HTML(b.String()) //nolint:gosec // the resource's name is escaped above
}

func (r Result) weeks(b *strings.Builder, scale float64, height int) {
	last := -1000.0
	for q := 0; q < r.Level.Finish; q += plan.Quarters {
		day := r.Plan.Date(q)
		if q > 0 && r.Plan.Date(q-plan.Quarters).Weekday() < day.Weekday() {
			continue // only the first working day of each week gets a line
		}
		x := labelWidth + float64(q)*scale
		fmt.Fprintf(b, `<path class="week" d="M%.1f 24V%d"/>`, x, height)
		if x-last >= 48 {
			fmt.Fprintf(b, `<text x="%.1f" y="16">%s</text>`, x, short(day))
			last = x
		}
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

type view struct {
	Result
	Source, Error string
	Editor        bool
}

func (v view) FinishDate() string {
	return v.lastDay(0, v.Level.Finish).Format("Monday 2 January 2006")
}
func (v view) Critical() string           { return v.critical() }
func (v view) Names() []string            { return v.resourceNames() }
func (v view) Late() int                  { return v.Level.Finish - v.Path.Finish }
func (v view) Sure(share float64) float64 { return v.Sim.Within(share) }
func (v view) OnTime() float64            { return v.Sim.Chance(plan.Days(v.Path.Finish)) }

// HTML writes a page that stands alone, with nothing to fetch.
func (r Result) HTML(w io.Writer) error { return page.Execute(w, view{Result: r}) }

// Editor writes the page with the project file beside it, for the browser version. r may be empty when there is a problem.
func Editor(w io.Writer, r Result, source string, problem error) error {
	v := view{Result: r, Source: source, Editor: true}
	if problem != nil {
		v.Error = problem.Error()
	}
	return page.Execute(w, v)
}
