# daily-digest

A service that shows the news JSON published by `ai-digest` as web pages. It
is one Go program with no dependencies beyond the standard library, keeps no
state and never writes a file. Each request reads the published data, so a new
issue appears without a restart.

## Run

```bash
go run . -config config.example.json
```

This serves the invented examples in `testdata/news` on port 8080.

## Configuration

`-config FILE` is required and names a JSON file; see
[`config.example.json`](config.example.json). An unknown key is an error. A
flag overrides the key beside it.

| Key | Flag | Meaning |
|---|---|---|
| `listen` | `-listen` | Address and port, such as `:8080` |
| `data_dir` | `-data` | Directory holding `index.json`: the `data` directory `ai-digest index` writes |
| `assets_dir` | `-assets` | Directory of templates, styles and locales |
| `language` | `-language` | A file name in `assets/locales`: `en` or `zh` |
| `remember` | | How long a browser keeps the person last chosen |
| `timeouts.read_header` | | How long a request's headers may take |
| `timeouts.write` | | How long an answer may take |
| `timeouts.idle` | | How long an unused connection stays open |
| `timeouts.shutdown` | | How long open requests may take to finish at the end; keep it below the 10 seconds Docker waits |
| `log.level` | `-log-level` | `debug`, `info` (when left out), `warn` or `error` |
| `log.format` | `-log-format` | `text` or `json` |

A time is written with its unit, such as `10s`, `2m` or `8760h`. Every key but
`log.level` must be set, in the file or by its flag. A relative
directory in the file is relative to the file; in a flag, to the working
directory. Configuration is read once, at start.

In a container, mount the configuration file and the data directory read-only.
Mount the directory that holds `index.json`, not the file: `ai-digest`
replaces the file, and a mount of the file itself would keep the old one.

## Addresses

A channel is a series of issues, today one per person. A switch on the front
page and on every issue changes the person; on an issue it keeps the date.

| Path | Shows |
|---|---|
| `/` | The newest day for the person last chosen, in blocks |
| `/home/CHANNEL` | The same for one person, who is then the one chosen |
| `/months` | Every month |
| `/months/MONTH` | The days of a month, everyone side by side |
| `/c/CHANNEL` | The months of a channel |
| `/c/CHANNEL/MONTH` | A channel's days in a month |
| `/c/CHANNEL/DATE` | The channel's issue of a day, or the issues around it |
| `/c/CHANNEL/DATE/ID` | One issue; this address lasts |
| `/data/...` | The published JSON, cached as its contract asks |

The choice is kept in a cookie, in the browser only. `assets/static/app.js`
marks the section being read and leads the keyboard through the front page; the
pages work without it. The front page is one screen with a block for the
headlines, the summary and each section, in the order of the issue. A block
shows as many stories as fit; a small screen scrolls through the blocks.

There is no login: whoever reaches the service reads every channel. Restrict
access in a reverse proxy.

## Data

`ai-digest` owns the format, its news data contract version 1. Data of another
version is refused with an error.

## Checks

```bash
test -z "$(gofmt -l .)" && go vet ./... && go test ./...
```
