package web

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/d0u9/daily-digest/internal/news"
)

var assets = os.DirFS("../../assets")

func site(t *testing.T, data, language string) http.Handler {
	t.Helper()
	source, err := news.Open(data, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })
	handler, err := New(source, assets, language, time.Hour, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// Every page renders in every language.
func TestPages(t *testing.T) {
	locales, err := fs.Glob(assets, "locales/*.json")
	if err != nil || len(locales) == 0 {
		t.Fatalf("locales %v, error %v", locales, err)
	}
	for _, locale := range locales {
		language := strings.TrimSuffix(filepath.Base(locale), ".json")
		h := site(t, "../../testdata/news", language)
		for path, want := range map[string]struct {
			status int
			text   string
		}{
			"/":                              {200, `href="/c/alice/2026-09-27/2026-09-27#section-1"`},
			"/home/bob":                      {200, "Science, weekly"},
			"/home/nobody":                   {404, ""},
			"/months":                        {200, `href="/months/2026-08"`},
			"/months/2026-09":                {200, `href="/c/alice/2026-09-27/2026-09-27"`},
			"/months/2020-01":                {404, ""},
			"/c/alice":                       {200, `href="/c/alice/2026-08"`},
			"/c/alice/2026-08":               {200, `href="/c/alice/2026-08-31/2026-08-31"`},
			"/c/alice/2020-01":               {404, ""},
			"/c/alice/2026-09-26/2026-09-26": {200, `href="/c/alice/2026-08-31/2026-08-31"`},
			"/c/bob/2026-09-27":              {200, `href="/c/bob/2026-09-26/2026-09-26"`},
			"/c/bob/yesterday":               {404, ""},
			"/c/carol":                       {200, "carol"},
			"/c/carol/2026-09-27":            {200, "carol"},
			"/static/app.js":                 {200, "followSections"},
			"/c/nobody":                      {404, ""},
			"/c/alice/2026-09-27/other":      {404, ""},
			"/elsewhere":                     {404, ""},
			"/static/style.css":              {200, "body"},
		} {
			w := get(h, path)
			if w.Code != want.status || !strings.Contains(w.Body.String(), want.text) {
				t.Errorf("%s %s: status %d, want %d with %q", language, path, w.Code, want.status, want.text)
			}
		}
	}
}

// Every locale has exactly the keys that the templates and this package use.
func TestLocales(t *testing.T) {
	want := map[string]bool{"script": true, "stops": true, "clock_format": true, "moment_format": true}
	for day := time.Sunday; day <= time.Saturday; day++ {
		want[strings.ToLower(day.String())] = true
	}
	templates, err := fs.Glob(assets, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range templates {
		raw, err := fs.ReadFile(assets, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range regexp.MustCompile(`\b(?:t|date) "(\w+)"`).FindAllSubmatch(raw, -1) {
			want[string(key[1])] = true
		}
	}
	locales, err := fs.Glob(assets, "locales/*.json")
	if err != nil || len(locales) == 0 {
		t.Fatalf("locales %v, error %v", locales, err)
	}
	for _, name := range locales {
		raw, err := fs.ReadFile(assets, name)
		if err != nil {
			t.Fatal(err)
		}
		var have map[string]string
		if err := json.Unmarshal(raw, &have); err != nil {
			t.Fatal(err)
		}
		for key := range want {
			if have[key] == "" {
				t.Errorf("%s has no %q", name, key)
			}
		}
		for key := range have {
			if !want[key] {
				t.Errorf("%s: %q is not used", name, key)
			}
		}
	}
}

// A channel exists before anyone has an issue.
func TestHomeWithoutIssues(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"index.json":   `{"version":1,"channels":[{"id":"alice","title":"alice","href":"channel.json"}]}`,
		"channel.json": `{"version":1,"id":"alice","title":"alice","latest":null,"archives":[]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := site(t, dir, "en")
	for path, want := range map[string]int{"/": 200, "/home/alice": 200, "/home/nobody": 404} {
		if w := get(h, path); w.Code != want {
			t.Errorf("%s: status %d, want %d", path, w.Code, want)
		}
	}
}

func TestAddress(t *testing.T) {
	for want, got := range map[string]string{
		"/c/alice":              address("alice"),
		"/c/alice/2026-09":      address("alice", "2026-09"),
		"/c/a%2Fb/2026-09-27/x": address("a/b", "2026-09-27", "x"),
	} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestDataCaching(t *testing.T) {
	h := site(t, "../../testdata/news", "en")
	for path, want := range map[string]string{
		"/data/index.json": "no-cache",
		"/data/channels/carol/channel.f526cd829ffc.json": "public, max-age=31536000, immutable",
	} {
		w := get(h, path)
		if w.Code != 200 || w.Header().Get("Cache-Control") != want || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %v", path, w.Code, w.Header())
		}
	}
	for _, path := range []string{"/data/", "/data/channels", "/data/none.json", "/data/%2e%2e/%2e%2e/config.example.json"} {
		if w := get(h, path); w.Code == 200 {
			t.Errorf("%s: served", path)
		}
	}
}

// A file that is there but cannot be read must not pass for a missing one.
func TestUnreadableFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.json")
	if err := os.WriteFile(file, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(file); err == nil {
		t.Skip("this user reads every file")
	}
	h := site(t, dir, "en")
	for path, want := range map[string]int{"/data/a.json": 500, "/data/b.json": 404, "/data/a.json/b.json": 404} {
		w := get(h, path)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: status %d, %v", path, w.Code, w.Header())
		}
	}
}

// Text comes from outside sites and a model; it must never become markup.
func TestOutsideTextStaysText(t *testing.T) {
	dir := t.TempDir()
	const head = `"id":"i","date":"2026-01-02","generated_at":"2026-01-02T07:00:00+02:00","summary":"<b>s</b>","stats":{"stories":1}`
	for name, content := range map[string]string{
		"index.json":   `{"version":1,"channels":[{"id":"a","title":"a","href":"channel.json"}]}`,
		"channel.json": `{"version":1,"id":"a","title":"a","latest":{` + head + `,"href":"issue.json"},"archives":[{"from":"2026-01-02","to":"2026-01-02","issues":1,"href":"archive.json"}]}`,
		"archive.json": `{"version":1,"issues":[{` + head + `,"href":"issue.json"}]}`,
		"issue.json": `{"version":1,` + head + `,"highlights":[],"sections":[{"title":"x","stories":["s"]}],"stories":{"s":{"articles":[
			{"title":"<script>alert(1)</script>","url":"javascript:alert(1)"}]}}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := get(site(t, dir, "en"), "/c/a/2026-01-02")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	for _, bad := range []string{"<script>", "<b>", "javascript:"} {
		if strings.Contains(body, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
}

func TestUnreadableDataIsAnError(t *testing.T) {
	if w := get(site(t, t.TempDir(), "en"), "/"); w.Code != 500 {
		t.Errorf("status %d", w.Code)
	}
}

func TestStats(t *testing.T) {
	h := site(t, "../../testdata/news", "en")
	for path, want := range map[string]string{
		"/":                   "3 picked, 214 read",
		"/c/alice/2026-09-27": "3 picked, 214 read",
	} {
		if body := get(h, path).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s: wrong counts", path)
		}
	}
}

// The front page keeps the person last chosen in the browser.
func TestChosenChannel(t *testing.T) {
	h := site(t, "../../testdata/news", "en")
	cookies := get(h, "/home/bob").Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != 3600 {
		t.Fatalf("cookies %v", cookies)
	}
	for value, want := range map[string]string{cookies[0].Value: "bob", "gone": "alice"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(&http.Cookie{Name: cookies[0].Name, Value: value})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), `aria-current="page" href="/home/`+want+`"`) {
			t.Errorf("%q does not show %s", value, want)
		}
	}
}

func TestClock(t *testing.T) {
	c := catalog{messages: map[string]string{"clock_format": "15:04", "moment_format": "2 Jan 15:04"}}
	issue := time.Date(2026, 9, 27, 7, 30, 0, 0, time.FixedZone("", 2*60*60))
	for at, want := range map[time.Time]string{
		time.Date(2026, 9, 26, 22, 5, 0, 0, time.UTC):  "00:05",
		time.Date(2026, 9, 26, 21, 59, 0, 0, time.UTC): "26 Sep 23:59",
	} {
		if got, err := c.clock(at, issue); err != nil || got != want {
			t.Errorf("clock(%v) = %q, %v; want %q", at, got, err, want)
		}
	}
}

func TestBrief(t *testing.T) {
	for _, c := range []struct{ script, title, summary, want string }{
		{"Han", "Council opens a bridge", "大桥通车", "大桥通车"},
		{"Han", "Linux 7.4 发布", "新版内核", "Linux 7.4 发布"},
		{"Han", "Council opens a bridge", "", "Council opens a bridge"},
		{"Latin", "Council opens a bridge", "It opened.", "Council opens a bridge"},
	} {
		story := news.Story{Title: c.title, Summary: c.summary}
		if got := (catalog{messages: map[string]string{"script": c.script}}).brief(story); got != c.want {
			t.Errorf("%s %q: got %q", c.script, c.title, got)
		}
	}
}

func TestSentences(t *testing.T) {
	pattern, err := sentencePattern("。！？!?")
	if err != nil {
		t.Fatal(err)
	}
	got := catalog{sentence: pattern}.sentences("涨至4.5%。他说：“好！”然后走了\nA line. Same line.")
	want := []string{"涨至4.5%。", "他说：“好！”", "然后走了", "A line. Same line."}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
