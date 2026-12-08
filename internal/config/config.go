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

	"ping-groups/internal/command"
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

	// MusicChannels is where music links are answered; empty means nowhere.
	// Default $PING_GROUPS_MUSIC_CHANNELS, comma separated.
	MusicChannels []string       `toml:"music_channels"`
	MusicIDs      []snowflake.ID `toml:"-"` // MusicChannels, parsed
	// MusicBetaChannels get the v2 music reply and interactions; they count
	// as music channels. Default $PING_GROUPS_MUSIC_BETA_CHANNELS.
	MusicBetaChannels []string       `toml:"music_beta_channels"`
	MusicBetaIDs      []snowflake.ID `toml:"-"` // MusicBetaChannels, parsed

	// HookChannels is where mentions of the bot are forwarded to the manager
	// (when $PING_GROUPS_HOOK_TO is set); empty means nowhere. Default
	// $PING_GROUPS_HOOK_CHANNELS, comma separated.
	HookChannels []string       `toml:"hook_channels"`
	HookIDs      []snowflake.ID `toml:"-"` // HookChannels, parsed

	// Command is the slash command's name: "name", or "name group" to nest
	// create under a subcommand group. Default $PING_GROUPS_COMMAND, else "ping".
	Command     string       `toml:"command"`
	CommandPath command.Path `toml:"-"` // Command, parsed

	Suggest Suggest `toml:"suggest"`

	// Music answers music links in MusicChannels with the track's official
	// YouTube video; it needs the Message Content intent and does nothing
	// while MusicChannels is empty. Default $PING_GROUPS_MUSIC=1.
	Music bool `toml:"music"`

	// PresenceFile is the optional JSON file supplying the bot's status text;
	// DenyFile lists substrings it may never contain. Without a deny file the
	// text file is ignored and only the built-in lines are used. Defaults
	// $CREDENTIALS_DIRECTORY/presence.json and $PING_GROUPS_DENY_FILE.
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
// PING_GROUPS_LOG_LEVEL sets the default log level.
func Load(path string) (*Config, error) {
	c := &Config{
		TokenFile: filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "token"),
		DataPath:  filepath.Join(os.Getenv("STATE_DIRECTORY"), "state.json"),
		LogLevel:  cmp.Or(os.Getenv("PING_GROUPS_LOG_LEVEL"), "info"),
		Command:   cmp.Or(os.Getenv("PING_GROUPS_COMMAND"), command.DefaultName),

		PresenceFile: filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "presence.json"),
		DenyFile:     os.Getenv("PING_GROUPS_DENY_FILE"),
		Music:        os.Getenv("PING_GROUPS_MUSIC") == "1",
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
	if env := strings.TrimSpace(os.Getenv("PING_GROUPS_MUSIC_CHANNELS")); env != "" {
		c.MusicChannels = strings.Split(env, ",")
	}
	if env := strings.TrimSpace(os.Getenv("PING_GROUPS_MUSIC_BETA_CHANNELS")); env != "" {
		c.MusicBetaChannels = strings.Split(env, ",")
	}
	if env := strings.TrimSpace(os.Getenv("PING_GROUPS_HOOK_CHANNELS")); env != "" {
		c.HookChannels = strings.Split(env, ",")
	}
	if _, err := toml.DecodeFile(path, c); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var err error
	if c.Allowed, err = parseIDs("allowed_channels", c.AllowedChannels); err != nil {
		return nil, err
	}
	if c.MusicIDs, err = parseIDs("music_channels", c.MusicChannels); err != nil {
		return nil, err
	}
	if c.MusicBetaIDs, err = parseIDs("music_beta_channels", c.MusicBetaChannels); err != nil {
		return nil, err
	}
	if c.HookIDs, err = parseIDs("hook_channels", c.HookChannels); err != nil {
		return nil, err
	}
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

func parseIDs(name string, in []string) ([]snowflake.ID, error) {
	var ids []snowflake.ID
	for _, s := range in {
		id, err := snowflake.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not a channel ID", name, s)
		}
		ids = append(ids, id)
	}
	return ids, nil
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
