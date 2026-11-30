package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAllowedChannels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("secret\n"), 0o600)
	cfg := filepath.Join(dir, "c.toml")
	_ = os.WriteFile(cfg, []byte("allowed_channels = [\"123\", \"456\"]\n"), 0o600)
	c, err := Load(cfg)
	if err != nil || len(c.Allowed) != 2 || c.Allowed[1] != 456 {
		t.Fatalf("toml: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_ALLOWED_CHANNELS", "7, 8")
	if c, err = Load(filepath.Join(dir, "none.toml")); err != nil || len(c.Allowed) != 2 || c.Allowed[0] != 7 {
		t.Fatalf("env: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_ALLOWED_CHANNELS", "oops")
	if _, err = Load(filepath.Join(dir, "none.toml")); err == nil {
		t.Fatal("bad ID accepted")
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
