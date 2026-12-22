package news

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const examples = "../../testdata/news"

func open(t *testing.T, dir string) *Source {
	t.Helper()
	s, err := Open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func date(e *Entry) string {
	if e == nil {
		return ""
	}
	return e.Date
}

func TestNeighboursCrossArchives(t *testing.T) {
	s := open(t, examples)
	for _, c := range []struct{ date, newer, older string }{
		{"2026-09-27", "", "2026-09-26"},
		{"2026-09-26", "2026-09-27", "2026-08-31"},
		{"2026-08-31", "2026-09-26", ""},
	} {
		v, err := s.Issue("alice", c.date, c.date)
		if err != nil {
			t.Fatal(err)
		}
		if date(v.Newer) != c.newer || date(v.Older) != c.older {
			t.Errorf("%s: newer %q, older %q", c.date, date(v.Newer), date(v.Older))
		}
	}
}

func TestDayWithoutIssue(t *testing.T) {
	s := open(t, examples)
	for _, c := range []struct{ channel, date, newer, older string }{
		{"alice", "2026-10-01", "", "2026-09-27"},
		{"alice", "2026-09-10", "2026-09-26", "2026-08-31"},
		{"alice", "2026-01-01", "2026-08-31", ""},
		{"carol", "2026-09-27", "", ""},
	} {
		v, err := s.On(c.channel, c.date)
		if err != nil {
			t.Fatal(err)
		}
		if v.Issue != nil || date(v.Newer) != c.newer || date(v.Older) != c.older {
			t.Errorf("%s %s: issue %v, newer %q, older %q", c.channel, c.date, v.Issue, date(v.Newer), date(v.Older))
		}
	}
	if v, err := s.On("alice", "2026-09-26"); err != nil || v.Issue == nil {
		t.Errorf("got %v, %v", v.Issue, err)
	}
}

func TestHistory(t *testing.T) {
	h, err := open(t, examples).History()
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Find("2026-09")
	if err != nil {
		t.Fatal(err)
	}
	if v.Older == nil || v.Older.Month != "2026-08" || len(h.Years()) != 1 {
		t.Errorf("older %v, years %v", v.Older, h.Years())
	}
	// bob has issues in the month but none on its last day; carol has none.
	day := v.Month.Days[0]
	if day.Date != "2026-09-27" || day.People[0].Channel.ID != "alice" || len(day.People[0].Issues) != 1 ||
		day.People[1].Channel.ID != "bob" || len(day.People[1].Issues) != 0 {
		t.Errorf("got %+v", day)
	}
	for _, c := range v.Month.Channels {
		if c.ID == "carol" {
			t.Error("carol has no issue")
		}
	}
}

func TestFront(t *testing.T) {
	s := open(t, examples)
	for channel, want := range map[string]struct {
		id    string
		issue bool
	}{"": {"alice", true}, "nobody": {"alice", true}, "bob": {"bob", false}} {
		f, err := s.Front(channel)
		if err != nil {
			t.Fatal(err)
		}
		if f.Date != "2026-09-27" || f.Channel.ID != want.id || (f.Issue != nil) != want.issue {
			t.Errorf("%q: %s of %s", channel, f.Date, f.Channel.ID)
		}
	}
}

func TestIsToday(t *testing.T) {
	f := Front{Date: "2026-09-27", Zone: time.FixedZone("", 2*60*60)}
	for now, want := range map[time.Time]bool{
		time.Date(2026, 9, 26, 22, 0, 0, 0, time.UTC): true,
		time.Date(2026, 9, 27, 22, 0, 0, 0, time.UTC): false,
	} {
		if f.IsToday(now) != want {
			t.Errorf("%v: want %v", now, want)
		}
	}
	if (Front{}).IsToday(time.Time{}) {
		t.Error("no issue is of today")
	}
}

func TestOthers(t *testing.T) {
	const a, b = "https://news.example.com/a", "https://news.example.com/b"
	for _, c := range []struct {
		articles []Article
		want     string
	}{
		{nil, ""},
		{[]Article{{Title: "1"}, {Title: "2"}, {Title: "3"}}, "23"},
		{[]Article{{Title: "1"}, {Title: "2", URL: a}, {Title: "3", URL: b}}, "13"},
		{[]Article{{Title: "1", URL: a}, {Title: "2", URL: a}}, ""},
	} {
		var got string
		for _, o := range (Story{Articles: c.articles}).Others() {
			got += o.Title
		}
		if got != c.want {
			t.Errorf("%v: got %q, want %q", c.articles, got, c.want)
		}
	}
}

func TestPreviewLeavesOutHighlights(t *testing.T) {
	issue := Issue{
		Highlights: []Highlight{{Story: "a"}, {Story: "c"}},
		Stories:    map[string]Story{"a": {Title: "A"}, "b": {Title: "B"}, "c": {Title: "C"}},
	}
	for want, ids := range map[string][]string{"B": {"a", "b"}, "AC": {"a", "c"}} {
		var got string
		for _, s := range issue.Preview(Section{Stories: ids}) {
			got += s.Title
		}
		if got != want {
			t.Errorf("%v: got %s, want %s", ids, got, want)
		}
	}
}

func TestNotFound(t *testing.T) {
	s := open(t, examples)
	_, channel := s.HistoryOf("nobody")
	_, period := History{}.Find("2020-01")
	_, issue := s.Issue("alice", "2026-09-27", "other")
	_, day := s.On("alice", "yesterday")
	for _, err := range []error{channel, period, issue, day} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
}

func TestRefusesOtherVersion(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, IndexFile), []byte(`{"version":2,"channels":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := open(t, dir).History(); err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Errorf("got %v", err)
	}
}

func TestStartsAgainWhenAFileIsGone(t *testing.T) {
	calls := 0
	var log strings.Builder
	debug := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, err := consistent(debug, func() (int, error) {
		calls++
		if calls == 1 {
			return 0, fs.ErrNotExist
		}
		return calls, nil
	})
	if err != nil || calls != 2 {
		t.Errorf("%d calls, error %v", calls, err)
	}
	if !strings.Contains(log.String(), "level=DEBUG") {
		t.Errorf("the first failure is not logged: %q", log.String())
	}
}

func TestDates(t *testing.T) {
	for text, want := range map[string]struct {
		month bool
		day   string
	}{"2026-09": {true, "2026-09-01"}, "2026-09-27": {false, "2026-09-27"}, "2026-13": {false, ""}, "": {false, ""}} {
		day, err := ParseDate(text)
		if IsMonth(text) != want.month || (err == nil) != (want.day != "") || err == nil && day.Format(dayOnly) != want.day {
			t.Errorf("%q: %v, %v, %v", text, IsMonth(text), day, err)
		}
	}
	if got := (Head{Date: "2026-09-27"}).Month(); got != "2026-09" {
		t.Errorf("month %q", got)
	}
}

func TestResolve(t *testing.T) {
	if got, err := resolve("channels/a/channel.json", "issues/x.json"); err != nil || got != "channels/a/issues/x.json" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, href := range []string{"", "../x.json", "/x.json", "a/../../x.json"} {
		if _, err := resolve("channels/a/channel.json", href); err == nil {
			t.Errorf("%q accepted", href)
		}
	}
}

func TestLink(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://news.example.com/a":    true,
		"http://news.example.com":       true,
		"javascript:alert(1)":           false,
		"https://bob@news.example.com/": false,
		"//news.example.com/a":          false,
		"":                              false,
	} {
		if got := (Article{URL: url}).Link(); (got != "") != ok {
			t.Errorf("%q: got %q", url, got)
		}
	}
}
