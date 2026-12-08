package bot

import (
	"errors"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/music"
)

// MusicAction is what a music component or modal does. Its custom_id is
// "mu:<action>:<track key>", so it works after a restart.
type MusicAction string

const (
	MusicMine    MusicAction = "mine"    // 🎧 Mine on the reply
	MusicPick    MusicAction = "pick"    // the service select
	MusicChange  MusicAction = "change"  // "Change service" under a Mine answer
	MusicSetup   MusicAction = "setup"   // "Spotify ⚙" on the reply
	MusicAddKey  MusicAction = "addkey"  // "Add key" in the key prompt
	MusicKeyForm MusicAction = "keyform" // the key modal
	MusicRmKey   MusicAction = "rmkey"   // "Remove key" in the key prompt
)

const musicPrefix = "mu:"

var errMusicID = errors.New("not a music custom id")

// MusicID is the custom_id of action on the track key.
func MusicID(a MusicAction, key string) string { return musicPrefix + string(a) + ":" + key }

// ParseMusicID splits a custom_id made by MusicID; the key must rebuild a link.
func ParseMusicID(id string) (MusicAction, string, error) {
	rest, ok := strings.CutPrefix(id, musicPrefix)
	if !ok {
		return "", "", errMusicID
	}
	a, key, _ := strings.Cut(rest, ":")
	switch MusicAction(a) {
	case MusicMine, MusicPick, MusicChange, MusicSetup, MusicAddKey, MusicKeyForm, MusicRmKey:
	default:
		return "", "", errMusicID
	}
	if _, _, ok := music.FromKey(key); !ok {
		return "", "", errMusicID
	}
	return MusicAction(a), key, nil
}

// buttonsPerRow is Discord's limit.
const buttonsPerRow = 5

// musicRows is the reply's buttons: a link to the track on each searchable
// service with a confident match (Spotify from spotify, its own search), the
// posted link's own service, then 🎧 Mine. Without a Spotify key Spotify is a
// "Spotify ⚙" button leading to the key prompt; with a key but no match it
// is left out, like any unmatched service.
func musicRows(r music.Result, spotify string, keyed bool) []discord.LayoutComponent {
	var bs []discord.InteractiveComponent
	for _, s := range music.Searchable() {
		l := r.Links[s]
		if s == music.Spotify && l == "" {
			l = spotify
		}
		switch {
		case l != "":
			bs = append(bs, discord.NewLinkButton(s.Name(), l))
		case s == music.Spotify && !keyed && r.Key != "":
			bs = append(bs, discord.NewSecondaryButton(s.Name()+" ⚙", MusicID(MusicSetup, r.Key)))
		}
	}
	if l := r.Links[r.From]; l != "" && !r.From.Searchable() {
		bs = append(bs, discord.NewLinkButton(r.From.Name(), l))
	}
	if r.Key != "" {
		bs = append(bs, discord.NewSecondaryButton("🎧 Mine", MusicID(MusicMine, r.Key)))
	}
	var rows []discord.LayoutComponent
	for len(bs) > 0 {
		n := min(len(bs), buttonsPerRow)
		rows = append(rows, discord.NewActionRow(bs[:n]...))
		bs = bs[n:]
	}
	return rows
}

// forgetChoice is the select value that clears a saved service.
const forgetChoice = "forget"

// pickMenu asks for a service; with forget it offers to forget the saved one.
func pickMenu(key string, forget bool) (string, []discord.LayoutComponent) {
	var opts []discord.StringSelectMenuOption
	for _, s := range music.Searchable() {
		opts = append(opts, discord.NewStringSelectMenuOption(s.Name(), string(s)))
	}
	if forget {
		opts = append(opts, discord.NewStringSelectMenuOption("Forget my choice", forgetChoice))
	}
	menu := discord.NewStringSelectMenu(MusicID(MusicPick, key), "Your music service", opts...)
	return "Which service do you listen on? I'll remember it.", []discord.LayoutComponent{discord.NewActionRow(menu)}
}

// changeRow is the small "Change service" button under a Mine answer.
func changeRow(key string) []discord.LayoutComponent {
	return []discord.LayoutComponent{discord.NewActionRow(
		discord.NewSecondaryButton("Change service", MusicID(MusicChange, key)))}
}

// keyPrompt explains the Spotify key: without one, an "Add key" button; with
// one, who gave it, and a "Remove key" button for them or a server admin.
func keyPrompt(key string, c music.Contributed, has bool, user snowflake.ID, perms discord.Permissions) (string, []discord.LayoutComponent) {
	if !has {
		return "Spotify needs a developer key.", []discord.LayoutComponent{discord.NewActionRow(
			discord.NewPrimaryButton("Add key", MusicID(MusicAddKey, key)))}
	}
	text := "Spotify has a developer key, contributed by " + discord.UserMention(c.By) + "."
	if !canRemoveKey(c, user, perms) {
		return text, nil
	}
	return text, []discord.LayoutComponent{discord.NewActionRow(
		discord.NewDangerButton("Remove key", MusicID(MusicRmKey, key)))}
}

// canRemoveKey is the contributor or a server admin.
func canRemoveKey(c music.Contributed, user snowflake.ID, perms discord.Permissions) bool {
	return user == c.By || perms.Has(discord.PermissionAdministrator) || perms.Has(discord.PermissionManageGuild)
}

const (
	inClientID     = "client_id"
	inClientSecret = "client_secret"
)

// keyForm is the modal asking for a Spotify app's client credentials.
func keyForm(key string) discord.ModalCreate {
	return discord.NewModalCreate(MusicID(MusicKeyForm, key), "Spotify developer key").
		AddLabel("Client ID", discord.NewShortTextInput(inClientID).WithRequired(true).WithMaxLength(64)).
		AddLabel("Client secret", discord.NewShortTextInput(inClientSecret).WithRequired(true).WithMaxLength(64))
}
