// Package news reads the news data that ai-digest publishes.
package news

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"time"
)

// IndexFile is the only file whose location is fixed, and the only one whose
// content changes.
const IndexFile = "index.json"

const version = 1

// ErrNotFound reports a channel, issue or archive the data does not have.
var ErrNotFound = errors.New("not found")

// Source answers questions about the published data. It keeps no copy: every
// question starts from the current index.
type Source struct {
	root *os.Root
	log  *slog.Logger
}

// Open returns the source in dir.
func Open(dir string, log *slog.Logger) (*Source, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open news data: %w", err)
	}
	return &Source{root, log}, nil
}

// Close releases the directory.
func (s *Source) Close() error { return s.root.Close() }

// Files gives the published files as they are.
func (s *Source) Files() fs.FS { return s.root.FS() }

// IssueView is an issue with its place in the channel.
type IssueView struct {
	Channels []ChannelRef
	Channel  Channel
	// Date is the day asked for.
	Date string
	// Issue is nil when the channel has none on Date.
	Issue        *Issue
	Newer, Older *Entry
}

// On returns a channel's first issue of date. A day without one is no error:
// the view then has only the issues around it.
func (s *Source) On(channel, date string) (IssueView, error) {
	if _, err := time.Parse(dayOnly, date); err != nil {
		return IssueView{}, fmt.Errorf("date %q: %w", date, ErrNotFound)
	}
	return consistent(s.log, func() (IssueView, error) {
		p, err := s.channel(channel)
		if err != nil {
			return IssueView{}, err
		}
		return s.view(p, date, "")
	})
}

// Issue returns one issue by its lasting address.
func (s *Source) Issue(channel, date, id string) (IssueView, error) {
	return consistent(s.log, func() (IssueView, error) {
		p, err := s.channel(channel)
		if err != nil {
			return IssueView{}, err
		}
		v, err := s.view(p, date, id)
		if err == nil && v.Issue == nil {
			err = fmt.Errorf("issue %s/%s/%s: %w", channel, date, id, ErrNotFound)
		}
		return v, err
	})
}

func (s *Source) index() ([]ChannelRef, error) {
	index, err := load[struct {
		Channels []ChannelRef `json:"channels"`
	}](s, IndexFile)
	return index.Channels, err
}

// place is a channel, the file it came from and the channels beside it.
type place struct {
	all     []ChannelRef
	channel Channel
	file    string
}

func (s *Source) channel(id string) (place, error) {
	refs, err := s.index()
	if err != nil {
		return place{}, err
	}
	ref, err := find(refs, id)
	if err != nil {
		return place{}, err
	}
	c, err := load[Channel](s, ref.Href)
	return place{refs, c, ref.Href}, err
}

func find(refs []ChannelRef, id string) (ChannelRef, error) {
	at := slices.IndexFunc(refs, func(r ChannelRef) bool { return r.ID == id })
	if at < 0 {
		return ChannelRef{}, fmt.Errorf("channel %q: %w", id, ErrNotFound)
	}
	return refs[at], nil
}

// entries returns the issues of an archive, at least one, and the name of its file.
func (s *Source) entries(base string, ref ArchiveRef) ([]Entry, string, error) {
	name, err := resolve(base, ref.Href)
	if err != nil {
		return nil, "", err
	}
	archive, err := load[struct {
		Issues []Entry `json:"issues"`
	}](s, name)
	if err == nil && len(archive.Issues) == 0 {
		err = fmt.Errorf("%s: archive lists no issues", name)
	}
	return archive.Issues, name, err
}

// view finds the issue of date with id, or the first of date for an empty id,
// and the issues before and after it or, without one, around date.
func (s *Source) view(p place, date, id string) (IssueView, error) {
	v := IssueView{Channels: p.all, Channel: p.channel, Date: date}
	archives := p.channel.Archives
	if len(archives) == 0 {
		return v, nil
	}
	// The newest archive reaching back to date, else the oldest there is.
	at := slices.IndexFunc(archives, func(a ArchiveRef) bool { return a.From <= date })
	if at < 0 {
		at = len(archives) - 1
	}
	entries, file, err := s.entries(p.file, archives[at])
	if err != nil {
		return v, err
	}
	i := slices.IndexFunc(entries, func(e Entry) bool {
		return e.Date < date || e.Date == date && (id == "" || e.ID == id)
	})
	if i < 0 { // every issue is newer than date
		v.Newer = &entries[len(entries)-1]
		return v, nil
	}
	if v.Newer, err = s.neighbour(p, entries, at, i, -1); err != nil {
		return v, err
	}
	if entries[i].Date != date {
		v.Older = &entries[i]
		return v, nil
	}
	name, err := resolve(file, entries[i].Href)
	if err != nil {
		return v, err
	}
	issue, err := load[Issue](s, name)
	if err != nil {
		return v, err
	}
	v.Issue = &issue
	v.Older, err = s.neighbour(p, entries, at, i, +1)
	return v, err
}

// neighbour returns the entry step (-1 newer, +1 older) away from entry i of
// archive at, crossing into the next archive when needed.
func (s *Source) neighbour(p place, entries []Entry, at, i, step int) (*Entry, error) {
	if j := i + step; j >= 0 && j < len(entries) {
		return &entries[j], nil
	}
	if at+step < 0 || at+step >= len(p.channel.Archives) {
		return nil, nil
	}
	next, _, err := s.entries(p.file, p.channel.Archives[at+step])
	if err != nil {
		return nil, err
	}
	if step < 0 {
		return &next[len(next)-1], nil
	}
	return &next[0], nil
}

// consistent runs a query again from the index when a file was missing: the
// data may have been replaced and swept meanwhile.
func consistent[T any](log *slog.Logger, query func() (T, error)) (T, error) {
	result, err := query()
	if errors.Is(err, fs.ErrNotExist) {
		log.Debug("file missing, reading again from the index", "error", err)
		return query()
	}
	return result, err
}

// resolve returns the file that href names in the file base.
func resolve(base, href string) (string, error) {
	if !fs.ValidPath(href) {
		return "", fmt.Errorf("%s: invalid href %q", base, href)
	}
	return path.Join(path.Dir(base), href), nil
}

func load[T any](s *Source, name string) (T, error) {
	var value T
	raw, err := s.root.ReadFile(name)
	if err != nil {
		return value, fmt.Errorf("read news data: %w", err)
	}
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return value, fmt.Errorf("%s: %w", name, err)
	}
	if head.Version != version {
		return value, fmt.Errorf("%s: data version %d is not supported, want %d", name, head.Version, version)
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, fmt.Errorf("%s: %w", name, err)
	}
	return value, nil
}
