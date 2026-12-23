// Command path-planner schedules a project from a YAML file.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LEONARD-CCNA/path-planner/internal/plan"
	"github.com/LEONARD-CCNA/path-planner/internal/report"
)

const usage = `Usage:
  path-planner <project.yaml> [-o report.html|tasks.csv]
  path-planner serve [-addr localhost:8080] [project.yaml]
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(out, usage)
		return nil
	}
	if args[0] == "serve" {
		return serve(args[1:], out)
	}
	flags := flag.NewFlagSet("path-planner", flag.ContinueOnError)
	output := flags.String("o", "", "write a page (.html) or a table (.csv)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	p, err := plan.Read(f)
	if err != nil {
		return err
	}
	result := report.Work(p)
	if *output == "" {
		return result.Text(out)
	}
	write := map[string]func(io.Writer) error{".html": result.HTML, ".csv": result.CSV}[strings.ToLower(filepath.Ext(*output))]
	if write == nil {
		return errors.New("the output file must end in .html or .csv")
	}
	target, err := os.Create(*output)
	if err != nil {
		return err
	}
	if err := errors.Join(write(target), target.Close()); err != nil {
		return err
	}
	fmt.Fprintln(out, "Saved", *output)
	return nil
}

func serve(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := flags.String("addr", "localhost:8080", "where to listen")
	if err := flags.Parse(args); err != nil {
		return err
	}
	first := "name: My project\nstart: 2026-02-02\ntasks:\n  - {id: A, name: First, estimate: [1, 2, 4]}\n  - {id: B, name: Second, days: 3, after: [A]}\n"
	if flags.NArg() > 0 {
		data, err := os.ReadFile(flags.Arg(0))
		if err != nil {
			return err
		}
		first = string(data)
	}
	fmt.Fprintf(out, "Open http://%s\n", *addr)
	server := http.Server{Addr: *addr, Handler: handler(first), ReadHeaderTimeout: 5 * time.Second}
	return server.ListenAndServe()
}

func handler(first string) http.Handler {
	mux := http.NewServeMux()
	show := func(w http.ResponseWriter, source string) {
		p, err := plan.Read(strings.NewReader(source))
		var result report.Result
		if err == nil {
			err = tooBig(p)
		}
		if err == nil {
			result = report.Work(p)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
		}
		_ = report.Editor(w, result, source, err)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { show(w, first) })
	mux.HandleFunc("POST /{$}", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		show(w, strings.ReplaceAll(r.FormValue("plan"), "\r\n", "\n"))
	})
	return mux
}

// tooBig keeps one request from tying the server up.
func tooBig(p *plan.Plan) error {
	total := 0
	for _, t := range p.Tasks {
		total += t.Duration
	}
	if len(p.Tasks) > 300 || total > 5000*plan.Quarters {
		return errors.New("that project is too big for the browser version; use the command line")
	}
	return nil
}
