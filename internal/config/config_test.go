package config

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const valid = `{"listen":":8080","data_dir":"news","assets_dir":"/assets","language":"en","remember":"24h",
	"timeouts":{"read_header":"1s","write":"2s","idle":"3s","shutdown":"4s"},"log":{"level":"warn","format":"json"}}`

func write(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestFlagsOverrideFile(t *testing.T) {
	file := write(t, valid)
	c, err := Load([]string{"-listen", ":9090", "-config", file, "-log-level", "debug"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Listen: ":9090", DataDir: filepath.Join(filepath.Dir(file), "news"), AssetsDir: "/assets",
		Language: "en", Remember: Duration{24 * time.Hour},
		Timeouts: Timeouts{Duration{time.Second}, Duration{2 * time.Second}, Duration{3 * time.Second}, Duration{4 * time.Second}},
		Log:      Log{Level: slog.LevelDebug, Format: "json"},
	}
	if c != want {
		t.Errorf("got %+v, want %+v", c, want)
	}
}

func TestRefuses(t *testing.T) {
	for name, args := range map[string][]string{
		"no file":        {},
		"missing file":   {"-config", filepath.Join(t.TempDir(), "none.json")},
		"unknown key":    {"-config", write(t, `{"port":1}`)},
		"missing keys":   {"-config", write(t, `{"log":{"format":"text"}}`)},
		"no unit":        {"-config", write(t, strings.Replace(valid, "24h", "24", 1))},
		"zero time":      {"-config", write(t, strings.Replace(valid, "4s", "0s", 1))},
		"trailing text":  {"-config", write(t, valid+"{}")},
		"bad log level":  {"-config", write(t, valid), "-log-level", "loud"},
		"bad log format": {"-config", write(t, valid), "-log-format", "xml"},
		"extra argument": {"-config", write(t, valid), "extra"},
	} {
		if _, err := Load(args, io.Discard); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
