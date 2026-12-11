// Command tally-bot runs the Discord bot and its feature modules.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/cache"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/command"
	"tally-bot/internal/config"
	"tally-bot/internal/group"
	"tally-bot/internal/logging"
	"tally-bot/internal/music"
	"tally-bot/internal/presence"
	"tally-bot/internal/recover"
	"tally-bot/internal/rules"
	"tally-bot/internal/scheduler"
	"tally-bot/internal/session"
	"tally-bot/internal/store"
	"tally-bot/internal/suggest"
	"tally-bot/internal/watchdog"

	pg "tally-bot/internal/bot"
	"tally-bot/internal/hook"
)

func main() {
	path := flag.String("config", "/etc/tally-bot/config.toml", "config file (optional)")
	flag.Parse()
	if err := run(*path); err != nil {
		slog.Error("exit", logging.KeyErr, err)
		os.Exit(1)
	}
}

// rulesPoll is how often the rules file is checked for edits.
const rulesPoll = 3 * time.Second

func run(path string) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	logging.Setup(cfg.LogLevel)
	if cfg.RulesFile == "" {
		return errors.New("no rules file: set rules_file or $TALLY_BOT_RULES (without rules every module is off)")
	}
	rl, err := rules.Load(cfg.RulesFile)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataPath)
	if err != nil {
		return err
	}

	// Guild messages are needed to see mentions and replies; message content
	// is privileged, so ask for it only when suggestions or music are on.
	intents := gateway.IntentGuilds | gateway.IntentGuildMessages
	if cfg.Suggest.Enabled || cfg.Music {
		intents |= gateway.IntentMessageContent
	}
	gwOpts := []gateway.ConfigOpt{gateway.WithIntents(intents),
		// disgo calls this when it gives up reopening; the watchdog takes over.
		gateway.WithCloseHandler(func(_ gateway.Gateway, err error, reconnect bool) {
			slog.Warn("gateway closed by disgo, watchdog will reopen it", logging.KeyErr, err, "reconnect", reconnect)
		})}
	sessionPath := session.Path(filepath.Dir(cfg.DataPath))
	if s, ok := session.Take(sessionPath, time.Now()); ok {
		slog.Info("resuming saved gateway session")
		gwOpts = append(gwOpts, gateway.WithSessionID(s.ID),
			gateway.WithSequence(s.Sequence), gateway.WithResumeURL(s.ResumeURL))
	}
	var b *pg.Bot
	wd := watchdog.New(watchdog.RealClock{}, slog.Default())
	client, err := disgo.New(cfg.Token,
		// Any gateway event, heartbeat ACKs included, shows the gateway is alive.
		bot.WithEventListenerFunc(func(bot.Event) { wd.Touch() }),
		bot.WithGatewayConfigOpts(gwOpts...),
		// Permission checks read the cache: channels, roles and the bot's own
		// member. Other members are not kept, so the cache does not grow with
		// every author seen.
		bot.WithCacheConfigOpts(cache.WithCaches(cache.FlagGuilds|cache.FlagChannels|cache.FlagRoles|cache.FlagMembers),
			cache.WithMemberCachePolicy(onlyMember(selfFromToken(cfg.Token)))),
		bot.WithEventListenerFunc(func(e *events.GuildMessageCreate) { b.OnMessage(e) }),
		bot.WithEventListenerFunc(func(e *events.GuildMessageUpdate) { b.OnMessageUpdate(e) }),
		bot.WithEventListenerFunc(func(e *events.ApplicationCommandInteractionCreate) { b.OnCommand(e) }),
		bot.WithEventListenerFunc(func(e *events.ComponentInteractionCreate) { b.OnComponent(e) }),
		bot.WithEventListenerFunc(func(e *events.ModalSubmitInteractionCreate) { b.OnModal(e) }),
		// Startup sweep, per guild once the gateway knows who the bot is.
		bot.WithEventListenerFunc(func(e *events.GuildReady) {
			pg.CheckGuild(e.Client().Caches, e.GuildID)
			go b.Sweep(e.Client().ID(), e.GuildID)
		}),
	)
	if err != nil {
		return err
	}
	defer client.Close(context.Background())
	b = pg.New(client.Rest, st, scheduler.Real)
	b.SetRules(rl, pg.Places(client.Caches, client.Rest))
	b.SetPerms(pg.CachePerms(client.Caches))
	b.SetDirectory(pg.CacheDirectory(client.Caches, client.Rest))
	b.SetRulesFile(cfg.RulesFile)
	b.SetCommand(cfg.CommandPath)
	if to := config.Getenv("TALLY_BOT_HOOK_TO"); to != "" {
		b.UseHook(hook.Bus(to))
		if err := b.KeepBotAlarms(filepath.Join(filepath.Dir(cfg.DataPath), "bot-alarms.json")); err != nil {
			return err
		}
		if err := b.KeepTypingStop(filepath.Join(filepath.Dir(cfg.DataPath), "typing-stop")); err != nil {
			return err
		}
		slog.Info("mention hook wired", "to", to)
	}
	if path := config.Getenv("TALLY_BOT_CLEANROOM"); path != "" {
		b.UseCleanroom(pg.ExecCleanroom(path))
		slog.Info("cleanroom fast path on", "path", path)
	}

	switch {
	case cfg.Music && !rl.Uses(rules.Music):
		slog.Warn("music links stay off: no rule turns music on")
	case cfg.Music:
		dir := filepath.Dir(cfg.DataPath)
		prefs, err := music.OpenPrefs(filepath.Join(dir, "music-prefs.json"))
		if err != nil {
			return err
		}
		keys, err := music.OpenKeys(filepath.Join(dir, "music-keys.json"))
		if err != nil {
			return err
		}
		requests, err := music.OpenRequests(filepath.Join(dir, "music-requests.json"))
		if err != nil {
			return err
		}
		b.UseMusic(pg.Music{Resolver: music.NewClient(), Keyed: music.NewKeyedClients(),
			Prefs: prefs, Keys: keys, Requests: requests,
			NotMusic: music.OpenNotMusic(cfg.NotMusicFile)})
		slog.Info("music wired")
	}

	if s := cfg.Suggest; s.Enabled {
		sg := suggest.New(s.Key, s.DailyCap)
		go sg.Warm(context.Background()) // TLS up before the first /ping create
		b.EnableSuggest(sg, suggest.NewBuffer(s.Messages), s.Messages)
		slog.Info("suggestions on", "messages", s.Messages, "daily_cap", s.DailyCap)
	}

	logRules(rl, b.Modules())
	wctx, stopWatch := context.WithCancel(context.Background())
	defer stopWatch()
	go rules.Watch(wctx, cfg.RulesFile, rulesPoll, func(r *rules.Rules) {
		b.ReplaceRules(r)
		slog.Info("rules file changed, new rules in force", "file", cfg.RulesFile)
		logRules(r, b.Modules())
	}, func(err error) {
		slog.Warn("rules file changed but is invalid, keeping the old rules", "file", cfg.RulesFile, logging.KeyErr, err)
	})

	if err := syncCommands(client, cfg.CommandPath); err != nil {
		return err
	}
	recover.Run(st, client.Rest, scheduler.Real.Now(),
		func(g group.Group) { b.Expire(g.Role) }, b.Arm)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := client.OpenGateway(ctx); err != nil {
		return err
	}
	slog.Info("running")
	wd.Touch()
	go wd.Run(ctx, client.Gateway)
	go keepPresence(ctx, client, wd, cfg.PresenceFile, cfg.DenyFile)
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			saveSession(client.Gateway, sessionPath)
			return nil
		case <-tick.C:
			var guilds []snowflake.ID
			for g := range client.Caches.Guilds() {
				guilds = append(guilds, g.ID)
			}
			b.Sweep(client.ID(), guilds...)
		}
	}
}

// syncCommands registers the global commands: the create command and the
// launch entry point. The entry point is not essential, so when Discord
// refuses the set (the error is logged in full) the create command is
// registered alone and the bot still starts.
func syncCommands(client *bot.Client, path command.Path) error {
	all := append(path.Commands(), command.EntryPoint())
	err := handler.SyncCommands(client, all, nil)
	if err == nil {
		return nil
	}
	slog.Warn("launch entry point not registered, registering without it", logging.KeyErr, err)
	return handler.SyncCommands(client, path.Commands(), nil)
}

// selfFromToken is the bot's user id, the first dot-separated part of its
// token in base64; 0 when the token has another shape.
func selfFromToken(token string) snowflake.ID {
	first, _, _ := strings.Cut(token, ".")
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(first, "="))
	if err != nil {
		return 0
	}
	id, err := snowflake.Parse(string(raw))
	if err != nil {
		return 0
	}
	return id
}

// onlyMember is a cache policy that keeps just the member with user id self.
func onlyMember(self snowflake.ID) cache.Policy[discord.Member] {
	return func(m discord.Member) bool { return m.User.ID == self }
}

// logRules says at startup what is on where: each module's state, then every
// scope that has a rule. A module the rules turn on but that lacks what it
// needs is flagged, since it will stay off.
func logRules(rl *rules.Rules, mods []pg.Module) {
	for _, m := range mods {
		switch {
		case !rl.Uses(m.Name()):
			slog.Info("module off everywhere", "module", m.Name())
		case !m.Wired():
			slog.Warn("module has rules but is not wired up, so stays off", "module", m.Name())
		default:
			slog.Info("module on", "module", m.Name())
		}
	}
	for _, line := range rl.Describe() {
		slog.Info("rule " + line)
	}
}

// keepPresence sets the bot's custom status now and every presence.Every,
// sending only when the text changed. The file's text is used only when a deny
// list loaded, so an unreadable list can never let a name through. disgo
// accepts a send on a dead connection that still reports Ready, so nothing is
// sent (or logged as set) while the watchdog sees the gateway as quiet; the
// text is sent once it is live again.
func keepPresence(ctx context.Context, client *bot.Client, wd *watchdog.Watchdog, file, denyFile string) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		slog.Warn("presence: no time zone, using UTC", logging.KeyErr, err)
		loc = time.UTC
	}
	var deny presence.Deny
	denyOK := false
	if denyFile != "" {
		if deny, err = presence.LoadDeny(denyFile); err != nil {
			slog.Warn("presence: deny list unreadable, ignoring the text file", logging.KeyErr, err)
		} else {
			denyOK = true
		}
	}
	var last string
	tr := &presence.Tracker{Log: slog.Default()}
	tick := time.NewTicker(presence.Every)
	defer tick.Stop()
	for {
		now := time.Now()
		c := presence.Choice{Text: presence.Default(now, loc), Source: presence.FromRotation}
		if denyOK {
			var err error
			c, err = presence.Choose(file, deny, now, loc)
			tr.Observe(c, err, now)
		}
		switch {
		case c.Text == last:
		case !wd.Healthy():
			slog.Warn("presence: not sent, gateway quiet", "quiet", wd.Quiet().Round(time.Second))
		default:
			if err := client.SetPresence(ctx, gateway.WithCustomActivity(c.Text)); err != nil {
				slog.Warn("presence: not set", logging.KeyErr, err)
			} else {
				last = c.Text
				tr.Applied(c)
			}
		}
		// Also wake right when a file's until passes.
		var expiry <-chan time.Time
		var timer *time.Timer
		if !c.Until.IsZero() {
			timer = time.NewTimer(time.Until(c.Until))
			expiry = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-expiry:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

// closeResumable is a close code that is neither 1000 nor 1001, which would
// make disgo drop the session instead of keeping it for a resume.
const closeResumable = 4000

// saveSession records the gateway session and closes the connection so that
// Discord keeps the session. With nothing to resume it does nothing, and the
// deferred client.Close shuts down as usual.
func saveSession(gw gateway.Gateway, path string) {
	id, seq, url := gw.SessionID(), gw.LastSequenceReceived(), gw.ResumeURL()
	if id == nil || seq == nil || url == nil {
		return
	}
	s, err := session.New(*id, *seq, *url, time.Now())
	if err == nil {
		err = session.Save(path, s)
	}
	if err != nil {
		slog.Warn("gateway session not saved", logging.KeyErr, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw.CloseWithCode(ctx, closeResumable, "restarting")
}

// sweepEvery is how often roles are swept after the startup sweep.
const sweepEvery = 15 * time.Minute
