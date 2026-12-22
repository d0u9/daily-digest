# Ownership table

What to do, the owner to use, and what not to write instead. Add a row before
a second caller needs something that has none. `TestGuardOwnershipTable` checks
that every owner exists.

| To do | Use | Not |
|---|---|---|
| Read a setting | `config.Load` in `internal/config` | Reading the file, a flag or the environment elsewhere |
| Read published news | A query method of `news.Source` | Opening a data file or following an `href` elsewhere |
| Choose a story's title or article, or an article's link | `Story.Heading`, `Story.Lead`, `Story.Others`, `Article.Link` in `internal/news` | Choosing in a template |
| Choose the stories a section shows beside the highlights | `Issue.Preview` in `internal/news` | Filtering in a template |
| Group issues by month and day | `Source.History`, `Source.HistoryOf`, `History.Find` in `internal/news` | Reading archives or slicing dates in a handler |
| Tell whether the newest issue is of today | `Front.IsToday` in `internal/news` | Comparing dates in a handler |
| Read a day or a month, or take the month of a day | `ParseDate`, `IsMonth`, `Head.Month` in `internal/news` | Cutting or parsing a date elsewhere |
| Answer with a file | `file` in `internal/web` | `http.ServeFile`, `http.ServeFileFS` |
| Show a date, month, weekday or time | `date`, `weekday`, `clock` in `internal/web/pages.go` | A date layout in a template |
| Link to a channel, or its month, day or issue | `address` in `internal/web/pages.go` | Writing `/c/` in a template |
| Split a text into sentences | `sentences` in `internal/web/pages.go`, with `stops` in the locale | A list of stops in Go |
| Say in one line what a story is about | `brief` in `internal/web/pages.go`, with `script` in the locale | Checking letters in a template |
| Answer with a page | `respond` and `fail` in `internal/web` | Writing HTML in a handler |
| Show text to users | `t` in a template and a key in every `assets/locales` file | Text in a template or in Go |
| Write a diagnostic | The `*slog.Logger` passed in | `fmt.Print*`, `log`, the default logger |
