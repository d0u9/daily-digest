package news

import (
	"net/url"
	"slices"
	"time"
)

// The types declare only the fields this service uses. The format belongs to
// ai-digest's news data contract.

// ChannelRef names a channel in the index.
type ChannelRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Href  string `json:"href"`
}

// Channel is a series of issues.
type Channel struct {
	ID       string       `json:"id"`
	Title    string       `json:"title"`
	Latest   *Entry       `json:"latest"`
	Archives []ArchiveRef `json:"archives"`
}

// ArchiveRef names an archive in its channel.
type ArchiveRef struct {
	From string `json:"from"`
	Href string `json:"href"`
}

// Head is what an issue says about itself wherever it appears.
type Head struct {
	ID          string    `json:"id"`
	Date        string    `json:"date"`
	GeneratedAt time.Time `json:"generated_at"`
	Headline    string    `json:"headline"`
	Summary     string    `json:"summary"`
	Stats       struct {
		Stories          int  `json:"stories"`
		ArticlesReceived *int `json:"articles_received"`
	} `json:"stats"`
}

// Entry is an issue as an archive lists it.
type Entry struct {
	Head
	Href string `json:"href"`
}

// Issue is one edition of a channel.
type Issue struct {
	Head
	Channel    string           `json:"channel"`
	Highlights []Highlight      `json:"highlights"`
	Sections   []Section        `json:"sections"`
	Stories    map[string]Story `json:"stories"`
}

// Highlight is a story worth reading in full, and why.
type Highlight struct {
	Story string `json:"story"`
	Why   string `json:"why"`
}

// Section is a group of an issue's stories.
type Section struct {
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Stories []string `json:"stories"`
}

// Preview returns the stories of a section to show beside the highlights:
// those not among them, or all when that leaves none.
func (i Issue) Preview(section Section) []Story {
	var rest, all []Story
	for _, id := range section.Stories {
		story := i.Stories[id]
		all = append(all, story)
		if !slices.ContainsFunc(i.Highlights, func(h Highlight) bool { return h.Story == id }) {
			rest = append(rest, story)
		}
	}
	if len(rest) == 0 {
		return all
	}
	return rest
}

// Story is one thing that happened and the articles that report it.
type Story struct {
	Title    string    `json:"title"`
	Summary  string    `json:"summary"`
	Articles []Article `json:"articles"`
}

// Lead is the article to open for the story: the first with a link, else the
// first.
func (s Story) Lead() Article {
	if len(s.Articles) == 0 {
		return Article{}
	}
	return s.Articles[s.lead()]
}

// Others are the articles beside the lead, without those at its address.
func (s Story) Others() []Article {
	var others []Article
	for i, a := range s.Articles {
		if i != s.lead() && (a.URL == "" || a.URL != s.Lead().URL) {
			others = append(others, a)
		}
	}
	return others
}

// lead is the place of the lead among the articles.
func (s Story) lead() int {
	return max(0, slices.IndexFunc(s.Articles, func(a Article) bool { return a.Link() != "" }))
}

// Heading is the title to show: the story's own, else its first article's.
func (s Story) Heading() string {
	if s.Title == "" && len(s.Articles) > 0 {
		return s.Articles[0].Title
	}
	return s.Title
}

// Article is one report of a story.
type Article struct {
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"published_at"`
	Source      struct {
		Name string `json:"name"`
	} `json:"source"`
}

// Link is the article's address, or empty when it is not safe to follow.
func (a Article) Link() string {
	u, err := url.Parse(a.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return a.URL
}
