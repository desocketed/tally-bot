package bot

import (
	"errors"
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/hook"
	"ping-groups/internal/logging"
	"ping-groups/internal/music"
)

// otherChoice is the service select's value that asks for a new service.
const otherChoice = "other"

const (
	inRequestService = "service"
	inRequestNote    = "note"
)

// requestForm is the modal asking for a service the bot lacks.
func requestForm(key string) discord.ModalCreate {
	return discord.NewModalCreate(MusicID(MusicRequest, key), "Request a music service").
		AddLabel("Service name", discord.NewShortTextInput(inRequestService).
			WithRequired(true).WithMaxLength(100).WithPlaceholder("e.g. Qobuz")).
		AddLabel("Note (optional)", discord.NewParagraphTextInput(inRequestNote).
			WithRequired(false).WithMaxLength(music.MaxNote))
}

// request stores user's request for the service called name, made in
// channel, and forwards it to the manager as a music-request alarm: ids and
// the name cut down by hook.ServiceName, never the note, which only the
// request file holds.
func (b *Bot) request(user, channel snowflake.ID, name, note string) answer {
	m := b.music
	r, ok := hook.NewMusicRequest(user, channel, name)
	if !ok {
		return answer{text: "That name has nothing I can use. Try again with letters or digits."}
	}
	if m.Requests == nil {
		return answer{text: "Requests are off."}
	}
	err := m.Requests.Add(music.Request{Service: r.Service(), By: user, Channel: channel, At: b.clock.Now(), Note: note})
	switch {
	case errors.Is(err, music.ErrTooManyRequests):
		return answer{text: "You have sent 3 requests today. Try again tomorrow."}
	case errors.Is(err, music.ErrRequested):
		return answer{text: "Thanks, that service is already requested."}
	case err != nil:
		slog.Error("music: store request", logging.KeyErr, err)
		return answer{text: "Could not send the request. Try again later."}
	}
	slog.Info("music: service requested", logging.KeyUser, user)
	if send := b.hook; send != nil {
		go func() {
			if err := send(r); err != nil {
				slog.Warn("hook: request not delivered", logging.KeyErr, err)
			}
		}()
	} else {
		slog.Warn("music: request stored, not forwarded: the hook is off")
	}
	return answer{text: "Thanks, request sent."}
}

// supportedNotice is, once per request, the answer telling user a service
// they asked for is now supported but needs a developer key; false when
// there is nothing to tell.
func (b *Bot) supportedNotice(user snowflake.ID, key string) (answer, bool) {
	m := b.music
	if m.Requests == nil {
		return answer{}, false
	}
	s, ok := m.Requests.Supported(user, m.Keys)
	if !ok {
		return answer{}, false
	}
	if err := m.Requests.Notified(user, s); err != nil {
		slog.Error("music: mark request told", logging.KeyErr, err)
	}
	return answer{s.Name() + " is now supported but needs a developer key.", []discord.LayoutComponent{discord.NewActionRow(
		discord.NewPrimaryButton("Add key", MusicKeyID(MusicAddKey, s, key)),
		discord.NewSecondaryButton("🎧 Mine", MusicID(MusicMine, key)))}}, true
}
