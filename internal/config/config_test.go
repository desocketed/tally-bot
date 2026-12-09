package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRulesFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("secret\n"), 0o600)
	none := filepath.Join(dir, "none.toml")
	if c, err := Load(none); err != nil || c.RulesFile != "" {
		t.Fatalf("empty by default: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_RULES", "/r.toml")
	if c, err := Load(none); err != nil || c.RulesFile != "/r.toml" {
		t.Fatalf("env: %+v, %v", c, err)
	}
	cfg := filepath.Join(dir, "c.toml")
	_ = os.WriteFile(cfg, []byte("rules_file = \"/x.toml\"\n"), 0o600)
	if c, err := Load(cfg); err != nil || c.RulesFile != "/x.toml" {
		t.Fatalf("toml: %+v, %v", c, err)
	}
}

func TestSuggest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("t"), 0o600)
	none := filepath.Join(dir, "none.toml")
	if c, err := Load(none); err != nil || c.Suggest.Enabled {
		t.Fatalf("off by default: %+v, %v", c.Suggest, err)
	}
	cfg := filepath.Join(dir, "c.toml")
	_ = os.WriteFile(cfg, []byte("[suggest]\nenabled = true\n"), 0o600)
	if _, err := Load(cfg); err == nil {
		t.Fatal("enabled without key accepted")
	}
	_ = os.WriteFile(filepath.Join(dir, "anthropic-key"), []byte("k\n"), 0o600)
	c, err := Load(cfg)
	if err != nil || c.Suggest.Key != "k" || c.Suggest.Messages != 25 || c.Suggest.DailyCap != 50 {
		t.Fatalf("%+v, %v", c.Suggest, err)
	}
	_ = os.WriteFile(cfg, []byte("[suggest]\nenabled = true\nmessages = 500\n"), 0o600)
	if _, err := Load(cfg); err != ErrSuggest {
		t.Fatalf("messages 500: %v", err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	t.Setenv("PING_GROUPS_LOG_LEVEL", "debug")
	if _, err := Load(filepath.Join(dir, "none.toml")); err == nil {
		t.Fatal("missing token accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(dir, "none.toml")); err != ErrToken {
		t.Fatalf("empty token: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("secret\n"), 0o600)
	c, err := Load(filepath.Join(dir, "none.toml"))
	if err != nil || c.Token != "secret" || c.LogLevel != "debug" || c.DataPath != filepath.Join(dir, "state.json") {
		t.Fatalf("config = %+v, %v", c, err)
	}
}
