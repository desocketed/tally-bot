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

func TestMusicBetaChannels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("secret\n"), 0o600)
	none := filepath.Join(dir, "none.toml")
	t.Setenv("PING_GROUPS_MUSIC_BETA_CHANNELS", "7, 8")
	c, err := Load(none)
	if err != nil || len(c.MusicBetaIDs) != 2 || c.MusicBetaIDs[1] != 8 || len(c.MusicIDs) != 0 {
		t.Errorf("env: %v %v", c, err)
	}
	t.Setenv("PING_GROUPS_MUSIC_BETA_CHANNELS", "oops")
	if _, err := Load(none); err == nil {
		t.Error("bad beta id accepted")
	}
}

func TestMusicChannels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("secret\n"), 0o600)
	none := filepath.Join(dir, "none.toml")
	if c, err := Load(none); err != nil || len(c.MusicIDs) != 0 || len(c.Allowed) != 0 {
		t.Fatalf("empty by default: %+v, %v", c, err)
	}
	cfg := filepath.Join(dir, "c.toml")
	_ = os.WriteFile(cfg, []byte("music_channels = [\"5\", \"6\"]\n"), 0o600)
	c, err := Load(cfg)
	if err != nil || len(c.MusicIDs) != 2 || c.MusicIDs[1] != 6 || len(c.Allowed) != 0 {
		t.Fatalf("toml: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_MUSIC_CHANNELS", "7, 8")
	if c, err = Load(none); err != nil || len(c.MusicIDs) != 2 || c.MusicIDs[0] != 7 {
		t.Fatalf("env: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_MUSIC_CHANNELS", "oops")
	if _, err = Load(none); err == nil {
		t.Fatal("bad ID accepted")
	}
}

func TestHookChannels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("STATE_DIRECTORY", dir)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte("secret\n"), 0o600)
	none := filepath.Join(dir, "none.toml")
	if c, err := Load(none); err != nil || len(c.HookIDs) != 0 {
		t.Fatalf("empty by default: %+v, %v", c, err)
	}
	cfg := filepath.Join(dir, "c.toml")
	_ = os.WriteFile(cfg, []byte("hook_channels = [\"5\"]\n"), 0o600)
	if c, err := Load(cfg); err != nil || len(c.HookIDs) != 1 || c.HookIDs[0] != 5 {
		t.Fatalf("toml: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_HOOK_CHANNELS", "7, 8")
	if c, err := Load(none); err != nil || len(c.HookIDs) != 2 || c.HookIDs[1] != 8 {
		t.Fatalf("env: %+v, %v", c, err)
	}
	t.Setenv("PING_GROUPS_HOOK_CHANNELS", "oops")
	if _, err := Load(none); err == nil {
		t.Fatal("bad ID accepted")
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
