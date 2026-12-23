package main

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const example = "../../examples/clinic-app.yaml"

func TestTheExampleAsText(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{example}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Critical path: A -> B -> D -> F -> I -> J -> K, 30 working days", "needs up to 4 developer at once and there are 2", "Levelled, the project takes 39 days"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

func TestTheChartIsValidAndTheTableOpens(t *testing.T) {
	dir := t.TempDir()
	page, table := filepath.Join(dir, "p.html"), filepath.Join(dir, "t.csv")
	for _, f := range []string{page, table} {
		if err := run([]string{example, "-o", f}, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	html, _ := os.ReadFile(page)
	svg := string(html[bytes.Index(html, []byte("<svg")) : bytes.Index(html, []byte("</svg>"))+6])
	for d := xml.NewDecoder(strings.NewReader(svg)); ; {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	f, _ := os.Open(table)
	defer f.Close()
	if rows, err := csv.NewReader(f).ReadAll(); err != nil || len(rows) != 12 {
		t.Errorf("%d rows, %v", len(rows), err)
	}
	if err := run([]string{example, "-o", filepath.Join(dir, "x.pdf")}, io.Discard); err == nil {
		t.Error("an unknown kind of file was accepted")
	}
}

func post(t *testing.T, source string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"plan": {source}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	handler("").ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestTheBrowserVersion(t *testing.T) {
	data, _ := os.ReadFile(example)
	if code, body := post(t, string(data)); code != 200 || !strings.Contains(body, "Thursday 26 March 2026") {
		t.Errorf("got %d", code)
	}
	if code, body := post(t, "start: 2026-02-02\ntasks: [{id: A, days: 1, after: [Q]}]"); code != 422 || !strings.Contains(body, "comes after Q") {
		t.Errorf("a mistake gave %d", code)
	}
	if _, body := post(t, "name: <script>alert(1)</script>\nstart: 2026-02-02\ntasks: [{id: <b>, name: <img>, days: 1}]"); strings.Contains(body, "<script>") || strings.Contains(body, "<img>") {
		t.Error("text from the project file became markup")
	}
	if code, body := post(t, "start: 2026-02-02\ntasks: [{id: A, days: 9999}]"); code != 422 || !strings.Contains(body, "too big") {
		t.Errorf("a huge project gave %d", code)
	}
}
