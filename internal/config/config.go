// Package config reads the service's configuration file and command line.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// Config is the effective configuration: the file, with flags applied over it.
type Config struct {
	Listen    string `json:"listen"`
	DataDir   string `json:"data_dir"`
	AssetsDir string `json:"assets_dir"`
	Language  string `json:"language"`
	// Remember is how long a browser keeps the channel last chosen.
	Remember Duration `json:"remember"`
	Timeouts Timeouts `json:"timeouts"`
	Log      Log      `json:"log"`
}

// Timeouts limit how long the server waits.
type Timeouts struct {
	ReadHeader Duration `json:"read_header"`
	Write      Duration `json:"write"`
	Idle       Duration `json:"idle"`
	// Shutdown is the time open requests have to finish at the end.
	Shutdown Duration `json:"shutdown"`
}

// Duration is written as Go writes it, such as "10s" or "8760h".
type Duration struct{ time.Duration }

// UnmarshalText reads a duration.
func (d *Duration) UnmarshalText(text []byte) (err error) {
	d.Duration, err = time.ParseDuration(string(text))
	return err
}

// Log says which records are written and how.
type Log struct {
	Level  slog.Level `json:"level"`
	Format string     `json:"format"`
}

// Load parses the command line and the file it names. Usage goes to usage; a
// request for help returns flag.ErrHelp.
func Load(args []string, usage io.Writer) (Config, error) {
	var overrides []func(*Config) error
	flags := flag.NewFlagSet("daily-digest", flag.ContinueOnError)
	flags.SetOutput(usage)
	file := flags.String("config", "", "configuration `file` (required)")
	override := func(name, help string, set func(*Config, string) error) {
		flags.Func(name, help, func(value string) error {
			overrides = append(overrides, func(c *Config) error {
				if err := set(c, value); err != nil {
					return fmt.Errorf("-%s: %w", name, err)
				}
				return nil
			})
			return nil
		})
	}
	override("listen", "`address` to listen on; overrides listen",
		func(c *Config, v string) error { c.Listen = v; return nil })
	override("data", "`directory` holding index.json; overrides data_dir",
		func(c *Config, v string) error { c.DataDir = v; return nil })
	override("assets", "`directory` of templates, styles and locales; overrides assets_dir",
		func(c *Config, v string) error { c.AssetsDir = v; return nil })
	override("language", "`language` of the pages; overrides language",
		func(c *Config, v string) error { c.Language = v; return nil })
	override("log-level", "`level`: debug, info, warn or error; overrides log.level",
		func(c *Config, v string) error { return c.Log.Level.UnmarshalText([]byte(v)) })
	override("log-format", "`format`: text or json; overrides log.format",
		func(c *Config, v string) error { c.Log.Format = v; return nil })

	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *file == "" {
		return Config{}, errors.New("-config is required")
	}
	c, err := read(*file)
	if err != nil {
		return Config{}, err
	}
	for _, apply := range overrides {
		if err := apply(&c); err != nil {
			return Config{}, err
		}
	}
	return c, c.validate()
}

// read decodes the file. A relative directory in it is relative to the file.
func read(file string) (Config, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return Config{}, fmt.Errorf("read configuration: %w", err)
	}
	var c Config
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", file, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("%s: unexpected content after the configuration", file)
	}
	for _, dir := range []*string{&c.DataDir, &c.AssetsDir} {
		if *dir != "" && !filepath.IsAbs(*dir) {
			*dir = filepath.Join(filepath.Dir(file), *dir)
		}
	}
	return c, nil
}

func (c Config) validate() error {
	var problems []error
	for _, required := range []struct{ name, value string }{
		{"listen", c.Listen},
		{"data_dir", c.DataDir},
		{"assets_dir", c.AssetsDir},
		{"language", c.Language},
	} {
		if required.value == "" {
			problems = append(problems, fmt.Errorf("configuration: %s is not set", required.name))
		}
	}
	for _, required := range []struct {
		name  string
		value Duration
	}{
		{"remember", c.Remember},
		{"timeouts.read_header", c.Timeouts.ReadHeader},
		{"timeouts.write", c.Timeouts.Write},
		{"timeouts.idle", c.Timeouts.Idle},
		{"timeouts.shutdown", c.Timeouts.Shutdown},
	} {
		if required.value.Duration <= 0 {
			problems = append(problems, fmt.Errorf("configuration: %s is not set to a time above zero", required.name))
		}
	}
	if c.Log.Format != "text" && c.Log.Format != "json" {
		problems = append(problems, fmt.Errorf("configuration: log.format is %q, not text or json", c.Log.Format))
	}
	return errors.Join(problems...)
}
