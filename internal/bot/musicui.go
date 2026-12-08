package bot

import (
	"errors"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/music"
)

// MusicAction is what a music component or modal does. Its custom_id is
// "mu:<action>:<track key>", or "mu:<action>/<service>:<track key>" for the
// key actions, so it works after a restart.
type MusicAction string

const (
	MusicMine    MusicAction = "mine"    // 🎧 Mine on the reply
	MusicPick    MusicAction = "pick"    // the service select
	MusicChange  MusicAction = "change"  // "Change service" under a Mine answer
	MusicSetup   MusicAction = "setup"   // "<Service> ⚙" on the reply
	MusicAddKey  MusicAction = "addkey"  // "Add key" in the key prompt
	MusicKeyForm MusicAction = "keyform" // the key modal
	MusicRmKey   MusicAction = "rmkey"   // "Remove key" in the key prompt
	MusicRequest MusicAction = "request" // the "Other service…" modal
)

const musicPrefix = "mu:"

var errMusicID = errors.New("not a music custom id")

// MusicRef is a parsed music custom_id. Service is set for the key actions
// only, and always a service that needs a key.
type MusicRef struct {
	Action  MusicAction
	Service music.Service
	Key     string
}

// MusicID is the custom_id of action on the track key.
func MusicID(a MusicAction, key string) string { return musicPrefix + string(a) + ":" + key }

// MusicKeyID is the custom_id of a key action for service s on the track key.
func MusicKeyID(a MusicAction, s music.Service, key string) string {
	return musicPrefix + string(a) + "/" + string(s) + ":" + key
}

// ParseMusicID splits a custom_id made by MusicID or MusicKeyID; the key
// must rebuild a link. A key action without a service is Spotify's, as on
// replies posted before keys were per service.
func ParseMusicID(id string) (MusicRef, error) {
	rest, ok := strings.CutPrefix(id, musicPrefix)
	if !ok {
		return MusicRef{}, errMusicID
	}
	head, key, _ := strings.Cut(rest, ":")
	a, s, withService := strings.Cut(head, "/")
	r := MusicRef{Action: MusicAction(a), Service: music.Service(s), Key: key}
	switch r.Action {
	case MusicMine, MusicPick, MusicChange, MusicRequest:
		if withService {
			return MusicRef{}, errMusicID
		}
	case MusicSetup, MusicAddKey, MusicKeyForm, MusicRmKey:
		if !withService {
			r.Service = music.Spotify
		}
		if !r.Service.NeedsKey() {
			return MusicRef{}, errMusicID
		}
	default:
		return MusicRef{}, errMusicID
	}
	if _, _, ok := music.FromKey(key); !ok {
		return MusicRef{}, errMusicID
	}
	return r, nil
}

// buttonsPerRow is Discord's limit.
const buttonsPerRow = 5

// musicRows is the reply's buttons: a link to the track on each searchable
// service with a confident match (searched with its key for a keyed service,
// in found), the posted link's own service, then 🎧 Mine. A service that
// needs a key nobody gave is a "<Service> ⚙" button leading to the key
// prompt; with a key but no match it is left out, like any unmatched service.
func musicRows(r music.Result, found map[music.Service]string, keyed map[music.Service]bool) []discord.LayoutComponent {
	var bs []discord.InteractiveComponent
	for _, s := range music.Searchable() {
		l := r.Links[s]
		if l == "" {
			l = found[s]
		}
		switch {
		case l != "":
			bs = append(bs, discord.NewLinkButton(s.Name(), l))
		case s.NeedsKey() && !keyed[s] && r.Key != "":
			bs = append(bs, discord.NewSecondaryButton(s.Name()+" ⚙", MusicKeyID(MusicSetup, s, r.Key)))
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

// pickMenu asks for a service, or for a new one by "Other service…"; with
// forget it offers to forget the saved one.
func pickMenu(key string, forget bool) (string, []discord.LayoutComponent) {
	var opts []discord.StringSelectMenuOption
	for _, s := range music.Searchable() {
		opts = append(opts, discord.NewStringSelectMenuOption(s.Name(), string(s)))
	}
	opts = append(opts, discord.NewStringSelectMenuOption("Other service…", otherChoice))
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

// addKeyRow is the "Add key" button for s.
func addKeyRow(s music.Service, key string) []discord.LayoutComponent {
	return []discord.LayoutComponent{discord.NewActionRow(
		discord.NewPrimaryButton("Add key", MusicKeyID(MusicAddKey, s, key)))}
}

// keyPrompt explains the key of s: without one, an "Add key" button; with
// one, who gave it, and a "Remove key" button for them or a server admin.
func keyPrompt(s music.Service, key string, c music.Contributed, has bool, user snowflake.ID, perms discord.Permissions) (string, []discord.LayoutComponent) {
	if !has {
		return s.Name() + " needs a developer key.", addKeyRow(s, key)
	}
	text := s.Name() + " has a developer key, contributed by " + discord.UserMention(c.By) + "."
	if !canRemoveKey(c, user, perms) {
		return text, nil
	}
	return text, []discord.LayoutComponent{discord.NewActionRow(
		discord.NewDangerButton("Remove key", MusicKeyID(MusicRmKey, s, key)))}
}

// canRemoveKey is the contributor or a server admin.
func canRemoveKey(c music.Contributed, user snowflake.ID, perms discord.Permissions) bool {
	return user == c.By || perms.Has(discord.PermissionAdministrator) || perms.Has(discord.PermissionManageGuild)
}

// keyForm is the modal asking for the fields of a key for s, which needs one.
func keyForm(s music.Service, key string) discord.ModalCreate {
	d, _ := music.Lookup(s)
	m := discord.NewModalCreate(MusicKeyID(MusicKeyForm, s, key), s.Name()+" developer key")
	for _, f := range d.Key.Fields {
		m = m.AddLabel(f.Label, discord.NewShortTextInput(f.ID).WithRequired(true).WithMaxLength(f.MaxLen))
	}
	return m
}
