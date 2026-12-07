// Command ping-groups runs the Discord ping groups bot.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/config"
	"ping-groups/internal/group"
	"ping-groups/internal/logging"
	"ping-groups/internal/recover"
	"ping-groups/internal/scheduler"
	"ping-groups/internal/store"
	"ping-groups/internal/suggest"

	pg "ping-groups/internal/bot"
)

func main() {
	path := flag.String("config", "/etc/ping-groups/config.toml", "config file (optional)")
	flag.Parse()
	if err := run(*path); err != nil {
		slog.Error("exit", logging.KeyErr, err)
		os.Exit(1)
	}
}

func run(path string) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	logging.Setup(cfg.LogLevel)
	st, err := store.Open(cfg.DataPath)
	if err != nil {
		return err
	}

	// Message content is privileged: ask for it only when suggestions are on.
	intents := gateway.IntentGuilds
	if cfg.Suggest.Enabled {
		intents |= gateway.IntentGuildMessages | gateway.IntentMessageContent
	}
	var b *pg.Bot
	client, err := disgo.New(cfg.Token,
		bot.WithGatewayConfigOpts(gateway.WithIntents(intents)),
		bot.WithEventListenerFunc(func(e *events.GuildMessageCreate) { b.OnMessage(e) }),
		bot.WithEventListenerFunc(func(e *events.ApplicationCommandInteractionCreate) { b.OnCommand(e) }),
		bot.WithEventListenerFunc(func(e *events.ComponentInteractionCreate) { b.OnComponent(e) }),
		bot.WithEventListenerFunc(func(e *events.ModalSubmitInteractionCreate) { b.OnModal(e) }),
		// Startup sweep, per guild once the gateway knows who the bot is.
		bot.WithEventListenerFunc(func(e *events.GuildReady) { go b.Sweep(e.Client().ID(), e.GuildID) }),
	)
	if err != nil {
		return err
	}
	defer client.Close(context.Background())
	b = pg.New(client.Rest, st, scheduler.Real)
	b.Restrict(cfg.Allowed...)
	b.SetCommand(cfg.CommandPath)
	if len(cfg.Allowed) > 0 {
		slog.Info("test mode: restricted to channels", "channels", cfg.AllowedChannels)
	}

	if s := cfg.Suggest; s.Enabled {
		sg := suggest.New(s.Key, s.DailyCap)
		go sg.Warm(context.Background()) // TLS up before the first /ping create
		b.EnableSuggest(sg, suggest.NewBuffer(s.Messages), s.Messages)
		slog.Info("suggestions on", "messages", s.Messages, "daily_cap", s.DailyCap)
	}

	if err := handler.SyncCommands(client, cfg.CommandPath.Commands(), nil); err != nil {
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
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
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

// sweepEvery is how often roles are swept after the startup sweep.
const sweepEvery = 15 * time.Minute
