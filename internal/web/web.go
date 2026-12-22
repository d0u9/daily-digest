// Package web serves the news as pages and as the published files.
package web

import (
	"bytes"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"syscall"
	"time"

	"github.com/d0u9/daily-digest/internal/news"
)

type server struct {
	source   *news.Source
	pages    map[string]*template.Template
	remember time.Duration
	log      *slog.Logger
}

// New returns the handler of the whole site. assets holds templates/, static/
// and locales/. A browser remembers the channel last chosen for as long as
// remember says.
func New(source *news.Source, assets fs.FS, language string, remember time.Duration, log *slog.Logger) (http.Handler, error) {
	pages, err := parsePages(assets, language)
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, err
	}
	s := &server{source, pages, remember, log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /home/{channel}", s.home)
	mux.HandleFunc("GET /months", s.months)
	mux.HandleFunc("GET /months/{month}", s.month)
	mux.HandleFunc("GET /c/{channel}", s.person)
	mux.HandleFunc("GET /c/{channel}/{period}", s.period)
	mux.HandleFunc("GET /c/{channel}/{date}/{id}", s.issue)
	mux.HandleFunc("GET /data/{file...}", s.data)
	mux.HandleFunc("GET /static/{file}", func(w http.ResponseWriter, r *http.Request) {
		s.file(w, r, static, r.PathValue("file"), "no-cache")
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, r, news.ErrNotFound)
	})
	return secured(mux), nil
}

// secured adds the headers that keep outside text from doing anything.
func secured(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// chosen is the cookie with the channel last chosen on the front page.
const chosen = "channel"

// home shows the channel the address names, else the one last chosen in this
// browser, else the first.
func (s *server) home(w http.ResponseWriter, r *http.Request) {
	channel := r.PathValue("channel")
	if c, err := r.Cookie(chosen); err == nil && channel == "" {
		channel = c.Value
	}
	front, err := s.source.Front(channel)
	if err == nil && r.PathValue("channel") != "" {
		if front.Channel.ID != channel {
			s.fail(w, r, news.ErrNotFound)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: chosen, Value: channel, Path: "/", MaxAge: int(s.remember.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
	}
	s.respond(w, r, "home", struct {
		news.Front
		Today bool
	}{front, front.IsToday(time.Now())}, err)
}

func (s *server) months(w http.ResponseWriter, r *http.Request) {
	history, err := s.source.History()
	s.respond(w, r, "months", history, err)
}

func (s *server) month(w http.ResponseWriter, r *http.Request) {
	history, err := s.source.History()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	view, err := history.Find(r.PathValue("month"))
	s.respond(w, r, "month", view, err)
}

func (s *server) person(w http.ResponseWriter, r *http.Request) {
	history, err := s.source.HistoryOf(r.PathValue("channel"))
	s.respond(w, r, "person", history, err)
}

// period shows a channel's month (2026-09) or day (2026-09-27).
func (s *server) period(w http.ResponseWriter, r *http.Request) {
	channel, period := r.PathValue("channel"), r.PathValue("period")
	if !news.IsMonth(period) {
		view, err := s.source.On(channel, period)
		s.respond(w, r, "issue", view, err)
		return
	}
	history, err := s.source.HistoryOf(channel)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	view, err := history.Find(period)
	s.respond(w, r, "person-month", struct {
		news.MonthView
		Channel news.ChannelRef
	}{view, history.Channel}, err)
}

func (s *server) issue(w http.ResponseWriter, r *http.Request) {
	view, err := s.source.Issue(r.PathValue("channel"), r.PathValue("date"), r.PathValue("id"))
	s.respond(w, r, "issue", view, err)
}

// data serves the published files with the caching their contract asks for.
func (s *server) data(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if path.Ext(name) != ".json" {
		s.fail(w, r, news.ErrNotFound)
		return
	}
	cache := "public, max-age=31536000, immutable"
	if name == news.IndexFile {
		cache = "no-cache"
	}
	s.file(w, r, s.source.Files(), name, cache)
}

// file answers with a file of files. One that is there but cannot be read is
// a failure, not a missing page.
func (s *server) file(w http.ResponseWriter, r *http.Request, files fs.FS, name, cache string) {
	f, err := files.Open(name)
	if err != nil {
		for _, missing := range []error{fs.ErrNotExist, fs.ErrInvalid, syscall.ENOTDIR, syscall.ENAMETOOLONG} {
			if errors.Is(err, missing) {
				err = news.ErrNotFound
			}
		}
		s.fail(w, r, err)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			// It was only read, so nothing is lost.
			s.log.Debug("file not closed", "path", r.URL.Path, "error", err)
		}
	}()
	info, err := f.Stat()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	content, ok := f.(io.ReadSeeker)
	if !ok || !info.Mode().IsRegular() {
		s.fail(w, r, news.ErrNotFound)
		return
	}
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, name, info.ModTime(), content)
}

func (s *server) respond(w http.ResponseWriter, r *http.Request, page string, data any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, page, data)
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusNotFound
	if !errors.Is(err, news.ErrNotFound) {
		status = http.StatusInternalServerError
		s.log.Error("request failed", "path", r.URL.Path, "error", err)
	}
	s.render(w, r, status, "error", status)
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	var body bytes.Buffer
	if err := s.pages[page].Execute(&body, data); err != nil {
		s.log.Error("render failed", "path", r.URL.Path, "page", page, "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	if _, err := body.WriteTo(w); err != nil {
		// The client went away; there is nobody left to answer.
		s.log.Debug("response not delivered", "path", r.URL.Path, "error", err)
	}
}
