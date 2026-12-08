package bot

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/logging"
	"ping-groups/internal/music"
)

// isMusicID reports whether a custom_id belongs to the music feature.
func isMusicID(id string) bool { return strings.HasPrefix(id, musicPrefix) }

// musicHere reports whether music acts in channel; elsewhere it answers
// ephemerally where music lives and returns false.
func (b *Bot) musicHere(channel snowflake.ID, reply func(discord.MessageCreate) error) bool {
	if b.music != nil && b.listed(b.music.only, channel) {
		return true
	}
	text := "Music is off."
	if b.music != nil {
		text = "Music lives in " + discord.ChannelMention(b.music.only[0]) + "."
	}
	if err := reply(ephemeral(text)); err != nil {
		slog.Warn("music: answer outside music channels", logging.KeyErr, err)
	}
	return false
}

// answer is an ephemeral message's text and components.
type answer struct {
	text  string
	comps []discord.LayoutComponent
}

func (a answer) create() discord.MessageCreate {
	return discord.MessageCreate{Content: a.text, Components: a.comps, Flags: discord.MessageFlagEphemeral,
		AllowedMentions: &discord.AllowedMentions{}}
}

func (a answer) update() discord.MessageUpdate {
	comps := a.comps
	if comps == nil {
		comps = []discord.LayoutComponent{}
	}
	return discord.MessageUpdate{Content: &a.text, Components: &comps, AllowedMentions: &discord.AllowedMentions{}}
}

// onMusicComponent handles the music buttons and the service select.
func (b *Bot) onMusicComponent(e *events.ComponentInteractionCreate) {
	reply := func(m discord.MessageCreate) error { return e.CreateMessage(m) }
	if !b.musicHere(e.Channel().ID(), reply) {
		return
	}
	a, key, err := ParseMusicID(e.Data.CustomID())
	if err != nil {
		return
	}
	user, perms := e.User().ID, memberPerms(e.Member())
	m := b.music
	switch a {
	case MusicMine:
		if _, ok := m.Prefs.Get(user); !ok {
			text, comps := pickMenu(key, false)
			err = e.CreateMessage(answer{text, comps}.create())
			break
		}
		if err = e.DeferCreateMessage(true); err == nil {
			b.later(e, func(ctx context.Context) answer { return b.mine(ctx, user, perms, key) })
		}
	case MusicChange:
		text, comps := pickMenu(key, true)
		err = e.UpdateMessage(answer{text, comps}.update())
	case MusicPick:
		values := e.StringSelectMenuInteractionData().Values
		if len(values) == 0 {
			return
		}
		if values[0] == forgetChoice {
			if err = m.Prefs.Clear(user); err != nil {
				slog.Error("music: forget service", logging.KeyErr, err)
				err = e.UpdateMessage(answer{text: "Could not forget your choice. Try again."}.update())
				break
			}
			err = e.UpdateMessage(answer{text: "Forgot your service. 🎧 Mine will ask again."}.update())
			break
		}
		if err = m.Prefs.Set(user, music.Service(values[0])); err != nil {
			slog.Error("music: save service", logging.KeyErr, err)
			err = e.UpdateMessage(answer{text: "Could not save your choice. Try again."}.update())
			break
		}
		if err = e.DeferUpdateMessage(); err == nil {
			b.later(e, func(ctx context.Context) answer { return b.mine(ctx, user, perms, key) })
		}
	case MusicSetup:
		c, has := m.spotifyKey()
		text, comps := keyPrompt(key, c, has, user, perms)
		err = e.CreateMessage(answer{text, comps}.create())
	case MusicAddKey:
		err = e.Modal(keyForm(key))
	case MusicRmKey:
		err = e.UpdateMessage(b.removeSpotifyKey(user, perms).update())
	}
	if err != nil {
		slog.Warn("music: answer component", "action", a, logging.KeyErr, err)
	}
}

// onMusicModal handles the Spotify key modal.
func (b *Bot) onMusicModal(e *events.ModalSubmitInteractionCreate) {
	reply := func(m discord.MessageCreate) error { return e.CreateMessage(m) }
	if !b.musicHere(e.Channel().ID(), reply) {
		return
	}
	a, key, err := ParseMusicID(e.Data.CustomID)
	if err != nil || a != MusicKeyForm {
		return
	}
	user := e.User().ID
	k := music.SpotifyKey{ClientID: e.Data.Text(inClientID), Secret: e.Data.Text(inClientSecret)}
	if err := e.DeferCreateMessage(true); err != nil {
		slog.Warn("music: defer key answer", logging.KeyErr, err)
		return
	}
	b.later(e, func(ctx context.Context) answer { return b.saveSpotifyKey(ctx, user, k, key) })
}

// interaction is what later needs of an interaction event.
type interaction interface {
	ApplicationID() snowflake.ID
	Token() string
}

// later computes the answer within MusicBudget, off the event goroutine, and
// edits the deferred interaction response with it.
func (b *Bot) later(e interaction, f func(context.Context) answer) {
	go b.answerLater(e.ApplicationID(), e.Token(), f)
}

func (b *Bot) answerLater(app snowflake.ID, token string, f func(context.Context) answer) {
	ctx, cancel := context.WithTimeout(context.Background(), MusicBudget)
	defer cancel()
	if _, err := b.api.UpdateInteractionResponse(app, token, f(ctx).update()); err != nil {
		slog.Warn("music: answer interaction", logging.KeyErr, err)
	}
}

// mine is the answer to 🎧 Mine for user: the track on their service with a
// "Change service" button, the key prompt when it needs a missing key, the
// service menu when they have none.
func (b *Bot) mine(ctx context.Context, user snowflake.ID, perms discord.Permissions, key string) answer {
	m := b.music
	s, ok := m.Prefs.Get(user)
	if !ok {
		text, comps := pickMenu(key, false)
		return answer{text, comps}
	}
	link, _, _ := music.FromKey(key)
	r, err := m.Resolver.Resolve(ctx, link)
	if err != nil {
		slog.Warn("music: lookup", logging.KeyErr, err)
		return answer{"Could not look the track up just now. Try again in a minute.", changeRow(key)}
	}
	l, st := m.linkOn(ctx, r, s)
	switch st {
	case linkFound:
		return answer{l, changeRow(key)}
	case linkNeedKey:
		c, has := m.spotifyKey()
		text, comps := keyPrompt(key, c, has, user, perms)
		comps = append(comps, changeRow(key)...)
		return answer{text, comps}
	}
	return answer{"No confident " + s.Name() + " match for this track.", changeRow(key)}
}

// saveSpotifyKey validates k with a token request, stores it and answers
// with the track's Spotify link. The key is never logged, echoed or returned.
func (b *Bot) saveSpotifyKey(ctx context.Context, user snowflake.ID, k music.SpotifyKey, key string) answer {
	m := b.music
	k.ClientID, k.Secret = strings.TrimSpace(k.ClientID), strings.TrimSpace(k.Secret)
	retry := []discord.LayoutComponent{discord.NewActionRow(
		discord.NewPrimaryButton("Add key", MusicID(MusicAddKey, key)))}
	if err := m.Spotify.Validate(ctx, k); err != nil {
		if errors.Is(err, music.ErrBadKey) {
			return answer{"Spotify refused that key. Check the client ID and secret and try again.", retry}
		}
		slog.Warn("music: check spotify key", logging.KeyErr, err)
		return answer{"Could not reach Spotify to check the key. Try again later.", retry}
	}
	if err := m.Keys.SetSpotify(music.Contributed{Key: k, By: user, At: b.clock.Now()}); err != nil {
		slog.Error("music: store spotify key", logging.KeyErr, err)
		return answer{"The key works, but could not be saved. Try again later.", retry}
	}
	m.Spotify.Forget()
	slog.Info("music: spotify key contributed", logging.KeyUser, user)
	link, _, _ := music.FromKey(key)
	r, err := m.Resolver.Resolve(ctx, link)
	if err != nil {
		return answer{text: "Spotify key saved. Thanks!"}
	}
	if l, st := m.linkOn(ctx, r, music.Spotify); st == linkFound {
		return answer{l, changeRow(key)}
	}
	return answer{text: "Spotify key saved. Thanks! No confident Spotify match for this track, though."}
}

// removeSpotifyKey drops the Spotify key for its contributor or an admin.
func (b *Bot) removeSpotifyKey(user snowflake.ID, perms discord.Permissions) answer {
	m := b.music
	c, has := m.spotifyKey()
	switch {
	case !has:
		return answer{text: "There is no Spotify key."}
	case !canRemoveKey(c, user, perms):
		return answer{text: "Only the contributor or a server admin can remove the key."}
	}
	if err := m.Keys.RemoveSpotify(); err != nil {
		slog.Error("music: remove spotify key", logging.KeyErr, err)
		return answer{text: "Could not remove the key. Try again."}
	}
	m.Spotify.Forget()
	slog.Info("music: spotify key removed", logging.KeyUser, user)
	return answer{text: "Spotify key removed."}
}
