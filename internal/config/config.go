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

	"tally-bot/internal/command"
)

type Config struct {
	Token     string `toml:"-"`
	TokenFile string `toml:"token_file"` // default $CREDENTIALS_DIRECTORY/token
	DataPath  string `toml:"data_path"`  // default $STATE_DIRECTORY/state.json
	LogLevel  string `toml:"log_level"`  // debug|info|warn|error

	// RulesFile says which module is on where (see package rules). Required:
	// without rules every module would be off. Default $TALLY_BOT_RULES.
	RulesFile string `toml:"rules_file"`

	// Command is the slash command's name: "name", or "name group" to nest
	// create under a subcommand group. Default $TALLY_BOT_COMMAND, else "ping".
	Command     string       `toml:"command"`
	CommandPath command.Path `toml:"-"` // Command, parsed

	Suggest Suggest `toml:"suggest"`

	// Music lets the music module run at all (it needs the Message Content
	// intent); the rules say where. Default $TALLY_BOT_MUSIC=1.
	Music bool `toml:"music"`

	// NotMusicFile lists link hosts judged not music (see music.NotMusic).
	// Default $TALLY_BOT_MUSIC_NOT_MUSIC.
	NotMusicFile string `toml:"not_music_file"`

	// PresenceFile is the optional JSON file supplying the bot's status text;
	// DenyFile lists substrings it may never contain. Without a deny file the
	// text file is ignored and only the built-in lines are used. Defaults
	// $CREDENTIALS_DIRECTORY/presence.json and $TALLY_BOT_DENY_FILE.
	PresenceFile string `toml:"presence_file"`
	DenyFile     string `toml:"deny_file"`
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
// TALLY_BOT_LOG_LEVEL sets the default log level.
func Load(path string) (*Config, error) {
	c := &Config{
		TokenFile: filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "token"),
		DataPath:  filepath.Join(os.Getenv("STATE_DIRECTORY"), "state.json"),
		LogLevel:  cmp.Or(Getenv("TALLY_BOT_LOG_LEVEL"), "info"),
		RulesFile: Getenv("TALLY_BOT_RULES"),
		Command:   cmp.Or(Getenv("TALLY_BOT_COMMAND"), command.DefaultName),

		PresenceFile: filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "presence.json"),
		DenyFile:     Getenv("TALLY_BOT_DENY_FILE"),
		Music:        Getenv("TALLY_BOT_MUSIC") == "1",
		NotMusicFile: Getenv("TALLY_BOT_MUSIC_NOT_MUSIC"),
	}
	c.Suggest = Suggest{
		Enabled:  Getenv("TALLY_BOT_SUGGEST") == "1",
		Messages: envInt("TALLY_BOT_SUGGEST_MESSAGES", 25),
		DailyCap: envInt("TALLY_BOT_SUGGEST_DAILY_CAP", 50),
		KeyFile:  filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "anthropic-key"),
	}
	if _, err := toml.DecodeFile(path, c); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var err error
	if c.CommandPath, err = command.ParsePath(c.Command); err != nil {
		return nil, fmt.Errorf("command %q: %w", c.Command, err)
	}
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
	if n, err := strconv.Atoi(Getenv(name)); err == nil {
		return n
	}
	return def
}
