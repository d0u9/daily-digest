package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/d0u9/daily-digest/internal/news"
)

// parsePages returns one template set per page, each with the layout, with
// its text and dates in the given language.
func parsePages(assets fs.FS, language string) (map[string]*template.Template, error) {
	raw, err := fs.ReadFile(assets, path.Join("locales", language+".json"))
	if err != nil {
		return nil, fmt.Errorf("read locale: %w", err)
	}
	c := catalog{language: language}
	if err := json.Unmarshal(raw, &c.messages); err != nil {
		return nil, fmt.Errorf("locale %s: %w", language, err)
	}
	if unicode.Scripts[c.messages["script"]] == nil {
		return nil, fmt.Errorf("locale %s: unknown script %q", language, c.messages["script"])
	}
	if c.sentence, err = sentencePattern(c.messages["stops"]); err != nil {
		return nil, fmt.Errorf("locale %s: sentence stops: %w", language, err)
	}
	funcs := template.FuncMap{
		"language":  func() string { return language },
		"t":         c.text,
		"date":      c.date,
		"titled":    func(class string, arrow bool, s news.Story) titled { return titled{class, s.Heading(), arrow, s} },
		"brief":     func(class string, s news.Story) titled { return titled{class, c.brief(s), false, s} },
		"sourced":   func(i *news.Issue, a news.Article) sourced { return sourced{i, a} },
		"weekday":   c.weekday,
		"clock":     c.clock,
		"sentences": c.sentences,
		"address":   address,
		"add":       func(a, b int) int { return a + b },
	}
	pages := make(map[string]*template.Template)
	for _, name := range []string{"home", "issue", "months", "month", "person", "person-month", "error"} {
		page, err := template.New("layout.html").Funcs(funcs).
			ParseFS(assets, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("parse page: %w", err)
		}
		pages[name] = page
	}
	return pages, nil
}

// titled is a story as a link in a style, with or without the arrow that marks
// an outside page.
type titled struct {
	Class string
	Text  string
	Arrow bool
	Story news.Story
}

// sourced is an article with the issue that shows it.
type sourced struct {
	Issue   *news.Issue
	Article news.Article
}

// catalog is the text of one language. A key ending in _format is a layout of
// package time.
type catalog struct {
	language string
	messages map[string]string
	sentence *regexp.Regexp
}

func (c catalog) text(key string, values ...any) (string, error) {
	text, ok := c.messages[key]
	if !ok {
		return "", fmt.Errorf("locale %s has no %q", c.language, key)
	}
	for i, v := range values {
		// A template hands over an optional number as its pointer.
		if n, ok := v.(*int); ok {
			values[i] = *n
		}
	}
	if len(values) > 0 {
		return fmt.Sprintf(text, values...), nil
	}
	return text, nil
}

// date shows a day (2026-09-27) or a month (2026-09) in the layout key names.
func (c catalog) date(key, date string) (string, error) {
	layout, err := c.text(key)
	if err != nil {
		return "", err
	}
	day, err := news.ParseDate(date)
	if err != nil {
		return "", err
	}
	return day.Format(layout), nil
}

func (c catalog) weekday(date string) (string, error) {
	day, err := news.ParseDate(date)
	if err != nil {
		return "", err
	}
	return c.text(strings.ToLower(day.Weekday().String()))
}

// brief is the one line that says what a story is about: its title or, when
// that has nothing in the script of the language, its summary.
func (c catalog) brief(s news.Story) string {
	script := unicode.Scripts[c.messages["script"]]
	readable := strings.ContainsFunc(s.Heading(), func(r rune) bool { return unicode.Is(script, r) })
	if readable || s.Summary == "" {
		return s.Heading()
	}
	return s.Summary
}

// clock shows a time in the zone of the issue it belongs to: the time of day,
// with its date when that is not the day the issue was generated.
func (c catalog) clock(at, issue time.Time) (string, error) {
	at = at.In(issue.Location())
	key := "moment_format"
	if at.Format(time.DateOnly) == issue.Format(time.DateOnly) {
		key = "clock_format"
	}
	layout, err := c.text(key)
	return at.Format(layout), err
}

// sentencePattern matches one sentence, given the stops of a locale: the text up to
// a line break or stops, with the closing quotes and brackets after them.
func sentencePattern(stops string) (*regexp.Regexp, error) {
	if stops == "" {
		return nil, errors.New("no stops")
	}
	class := regexp.QuoteMeta(stops)
	return regexp.Compile(`[^` + class + `\n]+[` + class + `]*[\p{Pf}\p{Pe}]*`)
}

// sentences splits a text at its line breaks and the stops of the locale, so
// that a long summary is not one block.
func (c catalog) sentences(text string) []string {
	var out []string
	for _, s := range c.sentence.FindAllString(text, -1) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// address is where a channel is shown or, with a month, a day or a day and an
// issue's id after it, that part of the channel.
func address(channel string, parts ...string) string {
	path := "/c/" + url.PathEscape(channel)
	for _, part := range parts {
		path += "/" + url.PathEscape(part)
	}
	return path
}
