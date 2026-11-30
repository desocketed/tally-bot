// Package config loads the TOML config and the token credential.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/disgoorg/snowflake/v2"
)

type Config struct {
	Token     string `toml:"-"`
	TokenFile string `toml:"token_file"` // default $CREDENTIALS_DIRECTORY/token
	DataPath  string `toml:"data_path"`  // default $STATE_DIRECTORY/state.json
	LogLevel  string `toml:"log_level"`  // debug|info|warn|error

	// AllowedChannels limits the bot to these channel or thread IDs (test
	// mode); empty means everywhere. Default $PING_GROUPS_ALLOWED_CHANNELS,
	// comma separated.
	AllowedChannels []string       `toml:"allowed_channels"`
	Allowed         []snowflake.ID `toml:"-"` // AllowedChannels, parsed

	Suggest Suggest `toml:"suggest"`
}

// Suggest is the optional model-assisted create modal; off by default.
type Suggest struct {
	Enabled  bool   `toml:"enabled"`
	Messages int    `toml:"messages"`  // recent messages read, 1-100
	DailyCap int    `toml:"daily_cap"` // model calls per UTC day
	KeyFile  string `toml:"key_file"`  // default $CREDENTIALS_DIRECTORY/anthropic-key
	Key      string `toml:"-"`
}

var ErrSuggest = errors.New("suggest.messages must be 1-100 and suggest.daily_cap at least 1")

var ErrToken = errors.New("token file is empty")

// Load reads path (a missing file means defaults) and then the token.
// PING_GROUPS_LOG_LEVEL sets the default log level.
func Load(path string) (*Config, error) {
	c := &Config{
		TokenFile: filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "token"),
		DataPath:  filepath.Join(os.Getenv("STATE_DIRECTORY"), "state.json"),
		LogLevel:  cmp.Or(os.Getenv("PING_GROUPS_LOG_LEVEL"), "info"),
	}
	c.Suggest = Suggest{
		Enabled:  os.Getenv("PING_GROUPS_SUGGEST") == "1",
		Messages: envInt("PING_GROUPS_SUGGEST_MESSAGES", 25),
		DailyCap: envInt("PING_GROUPS_SUGGEST_DAILY_CAP", 50),
		KeyFile:  filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "anthropic-key"),
	}
	if env := strings.TrimSpace(os.Getenv("PING_GROUPS_ALLOWED_CHANNELS")); env != "" {
		c.AllowedChannels = strings.Split(env, ",")
	}
	if _, err := toml.DecodeFile(path, c); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, s := range c.AllowedChannels {
		id, err := snowflake.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("allowed_channels: %q is not a channel ID", s)
		}
		c.Allowed = append(c.Allowed, id)
	}
	var err error
	if c.Token, err = readSecret(c.TokenFile, ErrToken); err != nil {
		return nil, err
	}
	if s := &c.Suggest; s.Enabled {
		if s.Messages < 1 || s.Messages > 100 || s.DailyCap < 1 {
			return nil, ErrSuggest
		}
		if s.Key, err = readSecret(s.KeyFile, ErrKey); err != nil {
			return nil, err
		}
	}
	return c, nil
}

var ErrKey = errors.New("anthropic key file is empty")

func readSecret(path string, empty error) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return s, nil
	}
	return "", empty
}

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return def
}
