package news

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// History is the past of every channel, or of one, month by month and newest
// first.
type History struct {
	Months []Month
}

// Month is the days of a calendar month with an issue, newest first. Channels
// are those with an issue in the month.
type Month struct {
	Month    string
	Channels []ChannelRef
	Days     []Day
}

// Day has one entry per channel of its month, without issues where the
// channel has none that day.
type Day struct {
	Date   string
	People []DayIssues
}

// DayIssues is what a channel published for one day.
type DayIssues struct {
	Channel ChannelRef
	Issues  []Entry
}

// Year is the months of one year.
type Year struct {
	Year   string
	Months []Month
}

// Years groups the months, newest first.
func (h History) Years() []Year {
	var years []Year
	for _, m := range h.Months {
		year := yearOf(m.Month)
		if len(years) == 0 || years[len(years)-1].Year != year {
			years = append(years, Year{Year: year})
		}
		last := &years[len(years)-1]
		last.Months = append(last.Months, m)
	}
	return years
}

// MonthView is a month with those around it.
type MonthView struct {
	Month        Month
	Newer, Older *Month
}

// Find returns one month of the history.
func (h History) Find(month string) (MonthView, error) {
	at := slices.IndexFunc(h.Months, func(m Month) bool { return m.Month == month })
	if at < 0 {
		return MonthView{}, fmt.Errorf("month %q: %w", month, ErrNotFound)
	}
	v := MonthView{Month: h.Months[at]}
	if at > 0 {
		v.Newer = &h.Months[at-1]
	}
	if at+1 < len(h.Months) {
		v.Older = &h.Months[at+1]
	}
	return v, nil
}

// PersonHistory is the past of one channel.
type PersonHistory struct {
	History
	Channel ChannelRef
}

// History returns the past of all channels.
func (s *Source) History() (History, error) {
	return consistent(s.log, func() (History, error) {
		refs, err := s.index()
		if err != nil {
			return History{}, err
		}
		return s.history(refs)
	})
}

// HistoryOf returns the past of one channel.
func (s *Source) HistoryOf(channel string) (PersonHistory, error) {
	return consistent(s.log, func() (PersonHistory, error) {
		refs, err := s.index()
		if err != nil {
			return PersonHistory{}, err
		}
		ref, err := find(refs, channel)
		if err != nil {
			return PersonHistory{}, err
		}
		h, err := s.history([]ChannelRef{ref})
		return PersonHistory{h, ref}, err
	})
}

// Front is the front page: one channel's issue of the newest day of all
// channels.
type Front struct {
	// Date is the newest day, empty when no channel has an issue.
	Date string
	// Zone is the producer's time zone on that day.
	Zone *time.Location
	IssueView
}

// IsToday tells whether the newest day is the producer's day at now.
func (f Front) IsToday(now time.Time) bool {
	return f.Zone != nil && now.In(f.Zone).Format(dayOnly) == f.Date
}

// Front returns the front page for a channel, or for the first one when
// there is no such channel.
func (s *Source) Front(channel string) (Front, error) {
	return consistent(s.log, func() (Front, error) {
		refs, err := s.index()
		if err != nil {
			return Front{}, err
		}
		var f Front
		for _, ref := range refs {
			c, err := load[Channel](s, ref.Href)
			if err != nil {
				return Front{}, err
			}
			if c.Latest != nil && c.Latest.Date > f.Date {
				f.Date, f.Zone = c.Latest.Date, c.Latest.GeneratedAt.Location()
			}
		}
		if len(refs) == 0 {
			return f, nil
		}
		ref, err := find(refs, channel)
		if err != nil {
			ref = refs[0]
		}
		p, err := s.channel(ref.ID)
		if err != nil {
			return Front{}, err
		}
		// Without any issue this is the channel alone: it has no archives.
		f.IssueView, err = s.view(p, f.Date, "")
		return f, err
	})
}

// history arranges the archives of the channels in of by month and day.
//
// ponytail: reads every archive on each request; keep parsed files by name,
// which never change, if years of issues make this slow.
func (s *Source) history(of []ChannelRef) (History, error) {
	days := map[string]map[string][]Entry{} // by date, then channel id
	for _, ref := range of {
		if err := s.collect(ref, days); err != nil {
			return History{}, err
		}
	}
	var h History
	for _, date := range slices.Backward(slices.Sorted(maps.Keys(days))) {
		month := monthOf(date)
		if len(h.Months) == 0 || h.Months[len(h.Months)-1].Month != month {
			h.Months = append(h.Months, Month{Month: month, Channels: active(of, days, month)})
		}
		m := &h.Months[len(h.Months)-1]
		day := Day{Date: date}
		for _, ref := range m.Channels {
			day.People = append(day.People, DayIssues{ref, days[date][ref.ID]})
		}
		m.Days = append(m.Days, day)
	}
	return h, nil
}

// collect adds every issue of a channel to days.
func (s *Source) collect(ref ChannelRef, days map[string]map[string][]Entry) error {
	c, err := load[Channel](s, ref.Href)
	if err != nil {
		return err
	}
	for _, a := range c.Archives {
		entries, _, err := s.entries(ref.Href, a)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if _, err := time.Parse(dayOnly, e.Date); err != nil {
				return fmt.Errorf("channel %s: %w", ref.ID, err)
			}
			if days[e.Date] == nil {
				days[e.Date] = map[string][]Entry{}
			}
			days[e.Date][ref.ID] = append(days[e.Date][ref.ID], e)
		}
	}
	return nil
}

// active returns the channels with an issue in month.
func active(of []ChannelRef, days map[string]map[string][]Entry, month string) []ChannelRef {
	var refs []ChannelRef
	for _, ref := range of {
		for date, issues := range days {
			if monthOf(date) == month && len(issues[ref.ID]) > 0 {
				refs = append(refs, ref)
				break
			}
		}
	}
	return refs
}
