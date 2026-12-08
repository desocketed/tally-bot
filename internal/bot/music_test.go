package bot

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/music"
)

// fakeResolver answers by track key; a missing key is not sure.
type fakeResolver map[string]music.Result

func (f fakeResolver) Resolve(_ context.Context, link string) (music.Result, error) {
	if link == "https://open.spotify.com/track/broken" {
		return music.Result{}, errors.New("lookup down")
	}
	return f[music.Key(link)], nil
}

// fakeSpotify accepts goodKey and finds every track at spotifyLink.
type fakeSpotify struct {
	down     bool // Validate cannot reach Spotify
	searched int
	forgot   int
}

var goodKey = music.Secret{"client_id": "client-id-777", "client_secret": "very-secret-888"}

const spotifyLink = "https://open.spotify.com/track/found"

func (f *fakeSpotify) Validate(_ context.Context, k music.Secret) error {
	switch {
	case f.down:
		return errors.New("spotify: connection refused")
	case !maps.Equal(k, goodKey):
		return music.ErrBadKey
	}
	return nil
}

func (f *fakeSpotify) Search(_ context.Context, k music.Secret, _ music.Track) (string, bool, error) {
	f.searched++
	return spotifyLink, maps.Equal(k, goodKey), nil
}

func (f *fakeSpotify) Forget() { f.forgot++ }

// allowed is a beta channel, plain a music channel outside the beta list.
const allowed, elsewhere, plain = snowflake.ID(10), snowflake.ID(11), snowflake.ID(12)

func found(key string, from music.Service, yt string, links map[music.Service]string) music.Result {
	return music.Result{Key: key, From: from, Track: music.Track{Title: "T", Artist: "A"},
		YouTube: music.Video{URL: yt}, Found: true, Links: links}
}

var tracks = fakeResolver{
	"sp:a": found("sp:a", music.Spotify, "https://www.youtube.com/watch?v=A", map[music.Service]string{
		music.Spotify:      "https://open.spotify.com/track/a",
		music.YouTubeMusic: "https://music.youtube.com/watch?v=A",
		music.Deezer:       "https://www.deezer.com/track/9",
	}),
	"td:1": found("td:1", music.Tidal, "https://www.youtube.com/watch?v=A", map[music.Service]string{
		music.Tidal: "https://tidal.com/track/1", music.YouTubeMusic: "https://music.youtube.com/watch?v=A",
	}),
	"dz:2": found("dz:2", music.Deezer, "https://www.youtube.com/watch?v=B", map[music.Service]string{
		music.Deezer: "https://www.deezer.com/track/2", music.YouTubeMusic: "https://music.youtube.com/watch?v=B",
		music.Apple: "https://music.apple.com/us/album/x/1?i=2",
	}),
}

func musicBot(t *testing.T) (*Bot, *fakeAPI) {
	b, api, _ := musicBotWith(t)
	return b, api
}

func musicBotWith(t *testing.T) (*Bot, *fakeAPI, *fakeSpotify) {
	api := &fakeAPI{}
	b := newBot(t, api)
	dir := t.TempDir()
	prefs, err := music.OpenPrefs(filepath.Join(dir, "prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := music.OpenKeys(filepath.Join(dir, "keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	requests, err := music.OpenRequests(filepath.Join(dir, "requests.json"))
	if err != nil {
		t.Fatal(err)
	}
	sp := &fakeSpotify{}
	b.EnableMusic(Music{Resolver: tracks, Keyed: map[music.Service]music.KeyedClient{music.Spotify: sp},
		Prefs: prefs, Keys: keys, Requests: requests, Beta: []snowflake.ID{allowed}}, plain)
	return b, api, sp
}

func msg(id snowflake.ID, text string) discord.Message {
	return discord.Message{ID: id, Content: text}
}

func TestMusicLinksGate(t *testing.T) {
	b, _ := musicBot(t)
	link := "https://open.spotify.com/track/a"
	if got := b.musicLinks(elsewhere, msg(1, link)); got != nil {
		t.Errorf("outside the allow-list: %v", got)
	}
	bot := msg(2, link)
	bot.Author.Bot = true
	if got := b.musicLinks(allowed, bot); got != nil {
		t.Errorf("bot author: %v", got)
	}
	if got := b.musicLinks(allowed, msg(3, "https://youtu.be/x")); got != nil {
		t.Errorf("youtube link: %v", got)
	}
	if got := b.musicLinks(allowed, msg(4, link)); len(got) != 1 {
		t.Errorf("allowed: %v", got)
	}
	if got := b.musicLinks(allowed, msg(4, link)); got != nil {
		t.Errorf("repeat of the same message: %v", got)
	}

	// The general allow-list neither enables nor limits music.
	b.Restrict(elsewhere)
	if got := b.musicLinks(allowed, msg(5, link)); len(got) != 1 {
		t.Errorf("music channel outside the general list: %v", got)
	}
	empty := newBot(t, &fakeAPI{})
	empty.EnableMusic(Music{Resolver: tracks})
	if got := empty.musicLinks(allowed, msg(6, link)); got != nil {
		t.Errorf("empty music list: %v", got)
	}
	off := New(&fakeAPI{}, nil, nil)
	off.Restrict(allowed)
	if got := off.musicLinks(allowed, msg(7, link)); got != nil {
		t.Errorf("music off: %v", got)
	}
}

func TestMusicBetaChannelsCountAsMusic(t *testing.T) {
	b := newBot(t, &fakeAPI{})
	b.EnableMusic(Music{Resolver: tracks, Beta: []snowflake.ID{allowed}})
	if got := b.musicLinks(allowed, msg(1, "https://open.spotify.com/track/a")); len(got) != 1 {
		t.Errorf("beta-only channel: %v", got)
	}
}

func TestReplyMusicPlainOutsideBeta(t *testing.T) {
	b, api := musicBot(t)
	if got := b.musicLinks(plain, msg(1, "https://open.spotify.com/track/a")); len(got) != 1 {
		t.Fatalf("plain music channel: %v", got)
	}
	if b.inBeta(plain) || !b.inBeta(allowed) {
		t.Fatal("beta membership wrong")
	}
	b.replyMusicV1(plain, msg(7, ""), []string{"https://open.spotify.com/track/a", "https://tidal.com/track/1",
		"https://open.spotify.com/track/broken", "https://deezer.com/track/2"})
	if len(api.sent) != 1 {
		t.Fatalf("%d messages, want one", len(api.sent))
	}
	s := api.sent[0]
	if s.channel != plain || s.msg.Content != "https://www.youtube.com/watch?v=A\nhttps://www.youtube.com/watch?v=B" {
		t.Errorf("sent %q to %v", s.msg.Content, s.channel)
	}
	if len(s.msg.Components) != 0 {
		t.Error("the plain reply has components")
	}
	if s.msg.MessageReference != nil {
		t.Error("the plain reply carries a reply header")
	}
}

func TestMusicInteractionsOnlyInBeta(t *testing.T) {
	b, _ := musicBot(t)
	var got []discord.MessageCreate
	reply := func(m discord.MessageCreate) error { got = append(got, m); return nil }
	for _, ch := range []snowflake.ID{plain, elsewhere} {
		if b.musicHere(ch, reply) {
			t.Errorf("channel %v let through", ch)
		}
	}
	if len(got) != 2 || !got[0].Flags.Has(discord.MessageFlagEphemeral) ||
		!strings.Contains(got[0].Content, "beta feature") {
		t.Errorf("answers %v", got)
	}
}

func TestMusicHere(t *testing.T) {
	b, _ := musicBot(t)
	var got []discord.MessageCreate
	reply := func(m discord.MessageCreate) error { got = append(got, m); return nil }
	if !b.musicHere(allowed, reply) || len(got) != 0 {
		t.Error("music channel refused")
	}
	if b.musicHere(elsewhere, reply) || len(got) != 1 {
		t.Fatal("other channel let through")
	}
	if got[0].Content != "This is a beta feature, not available in this channel." || !got[0].Flags.Has(discord.MessageFlagEphemeral) {
		t.Errorf("answer %q", got[0].Content)
	}
}

// buttons flattens rows into label → url (or custom_id for regular buttons).
func buttons(t *testing.T, rows []discord.LayoutComponent) ([]string, map[string]string) {
	var order []string
	to := map[string]string{}
	for _, r := range rows {
		row, ok := r.(discord.ActionRowComponent)
		if !ok {
			t.Fatalf("not an action row: %T", r)
		}
		if len(row.Components) > buttonsPerRow {
			t.Errorf("row of %d", len(row.Components))
		}
		for _, c := range row.Components {
			bc := c.(discord.ButtonComponent)
			order = append(order, bc.Label)
			if bc.Style == discord.ButtonStyleLink {
				to[bc.Label] = bc.URL
			} else {
				to[bc.Label] = bc.CustomID
			}
		}
	}
	return order, to
}

func TestReplyMusic(t *testing.T) {
	b, api := musicBot(t)
	m := msg(7, "")
	b.replyMusic(allowed, m, []string{"https://open.spotify.com/track/a", "https://tidal.com/track/1",
		"https://open.spotify.com/track/broken", "https://deezer.com/track/2"})
	if len(api.sent) != 2 {
		t.Fatalf("%d messages, want one per video", len(api.sent))
	}
	for i, want := range []string{"https://www.youtube.com/watch?v=A", "https://www.youtube.com/watch?v=B"} {
		s := api.sent[i]
		if s.channel != allowed || s.msg.Content != want {
			t.Errorf("sent %q to %v", s.msg.Content, s.channel)
		}
		if s.msg.MessageReference != nil {
			t.Error("the reply carries a reply header")
		}
		if am := s.msg.AllowedMentions; am == nil || am.RepliedUser || len(am.Parse) != 0 {
			t.Error("the reply may ping")
		}
		if s.msg.Flags.Has(discord.MessageFlagSuppressEmbeds) {
			t.Error("the YouTube link should embed")
		}
	}
	order, _ := buttons(t, api.sent[1].msg.Components)
	if strings.Join(order, ",") != "YouTube Music,Apple Music,Deezer,Spotify ⚙,🎧 Mine" {
		t.Errorf("buttons %v", order)
	}
}

func TestReplyMusicNothingSure(t *testing.T) {
	b, api := musicBot(t)
	b.replyMusic(allowed, msg(8, ""), []string{"https://soundcloud.com/x/fan-remix", "https://open.spotify.com/track/broken"})
	if len(api.sent) != 0 {
		t.Errorf("posted %d messages without an official video", len(api.sent))
	}
}

// sp is a Spotify link found with a key, for musicRows.
func sp(link string) map[music.Service]string { return map[music.Service]string{music.Spotify: link} }

// keyed is whether Spotify has a key, for musicRows.
func keyed(has bool) map[music.Service]bool { return map[music.Service]bool{music.Spotify: has} }

func TestMusicRows(t *testing.T) {
	cases := []struct {
		name    string
		r       music.Result
		spotify string
		keyed   bool
		want    string
	}{
		{"unmatched services left out, no key", tracks["td:1"], "", false,
			"YouTube Music,Spotify ⚙,Tidal,🎧 Mine"},
		{"key but no Spotify match: left out", tracks["td:1"], "", true,
			"YouTube Music,Tidal,🎧 Mine"},
		{"key and a Spotify match", tracks["dz:2"], spotifyLink, true,
			"YouTube Music,Apple Music,Deezer,Spotify,🎧 Mine"},
		{"posted Spotify link needs no key", tracks["sp:a"], "", false,
			"YouTube Music,Deezer,Spotify,🎧 Mine"},
	}
	for _, c := range cases {
		order, to := buttons(t, musicRows(c.r, sp(c.spotify), keyed(c.keyed)))
		if got := strings.Join(order, ","); got != c.want {
			t.Errorf("%s: %s", c.name, got)
		}
		if to["🎧 Mine"] != MusicID(MusicMine, c.r.Key) {
			t.Errorf("%s: mine id %q", c.name, to["🎧 Mine"])
		}
	}
	_, to := buttons(t, musicRows(tracks["dz:2"], sp(spotifyLink), keyed(true)))
	if to["Spotify"] != spotifyLink || to["Deezer"] != "https://www.deezer.com/track/2" {
		t.Errorf("links %v", to)
	}
	// Six buttons wrap into a second row.
	six := found("td:1", music.Tidal, "y", map[music.Service]string{music.Tidal: "t", music.YouTubeMusic: "y",
		music.Apple: "a", music.Deezer: "d"})
	if rows := musicRows(six, sp("s"), keyed(true)); len(rows) != 2 {
		t.Errorf("%d rows for six buttons", len(rows))
	}
}

func TestMusicIDRoundTrip(t *testing.T) {
	long := "sc:" + strings.Repeat("a", music.MaxKey-5) + "/b"
	for _, key := range []string{"sp:4PTG3Z6ehGkBFwjybzWkR8", "am:gb:1559885421", "sc:artist/track", long} {
		for _, a := range []MusicAction{MusicMine, MusicPick, MusicChange} {
			id := MusicID(a, key)
			got, err := ParseMusicID(id)
			if err != nil || got != (MusicRef{Action: a, Key: key}) {
				t.Errorf("%s: %+v %v", id, got, err)
			}
		}
		for _, a := range []MusicAction{MusicSetup, MusicAddKey, MusicKeyForm, MusicRmKey} {
			id := MusicKeyID(a, music.Spotify, key)
			if len(id) > 100 {
				t.Errorf("%s longer than Discord allows", id)
			}
			got, err := ParseMusicID(id)
			if err != nil || got != (MusicRef{Action: a, Service: music.Spotify, Key: key}) {
				t.Errorf("%s: %+v %v", id, got, err)
			}
			// Replies posted before keys were per service.
			if got, err := ParseMusicID(MusicID(a, key)); err != nil || got.Service != music.Spotify {
				t.Errorf("old %s: %+v %v", a, got, err)
			}
		}
	}
	for _, bad := range []string{"join:1", "mu:", "mu:mine:", "mu:nope:sp:a", "mu:mine:zz:1",
		"mu:mine/spotify:sp:a", "mu:setup/deezer:sp:a", "mu:addkey/nope:sp:a"} {
		if _, err := ParseMusicID(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestMine(t *testing.T) {
	b, _, sp := musicBotWith(t)
	ctx := context.Background()
	const user = 5
	a := b.mine(ctx, user, 0, "dz:2")
	if !strings.Contains(a.text, "Which service") {
		t.Errorf("no saved service: %q", a.text)
	}
	if err := b.music.Prefs.Set(user, music.Apple); err != nil {
		t.Fatal(err)
	}
	a = b.mine(ctx, user, 0, "dz:2")
	if _, to := buttons(t, a.comps); a.text != "https://music.apple.com/us/album/x/1?i=2" || to["Change service"] != MusicID(MusicChange, "dz:2") {
		t.Errorf("apple: %q %v", a.text, to)
	}
	a = b.mine(ctx, user, 0, "td:1")
	if a.text != "No confident Apple Music match for this track." {
		t.Errorf("unmatched: %q", a.text)
	}
	_ = b.music.Prefs.Set(user, music.Spotify)
	a = b.mine(ctx, user, 0, "td:1")
	if _, to := buttons(t, a.comps); a.text != "Spotify needs a developer key." || to["Add key"] != MusicKeyID(MusicAddKey, music.Spotify, "td:1") {
		t.Errorf("spotify without a key: %q %v", a.text, to)
	}
	if err := b.music.Keys.Set(music.Spotify, music.Contributed{Key: goodKey, By: 6}); err != nil {
		t.Fatal(err)
	}
	if a = b.mine(ctx, user, 0, "td:1"); a.text != spotifyLink || sp.searched != 1 {
		t.Errorf("spotify with a key: %q", a.text)
	}
}

func TestKeyPrompt(t *testing.T) {
	c := music.Contributed{Key: goodKey, By: 6}
	if _, comps := keyPrompt(music.Spotify, "td:1", c, true, 5, 0); comps != nil {
		t.Error("remove offered to someone else")
	}
	for _, who := range []struct {
		user  snowflake.ID
		perms discord.Permissions
	}{{6, 0}, {5, discord.PermissionAdministrator}, {5, discord.PermissionManageGuild}} {
		text, comps := keyPrompt(music.Spotify, "td:1", c, true, who.user, who.perms)
		if _, to := buttons(t, comps); to["Remove key"] != MusicKeyID(MusicRmKey, music.Spotify, "td:1") || !strings.Contains(text, "<@6>") {
			t.Errorf("%v: %q %v", who, text, to)
		}
	}
}

func TestPickMenuForget(t *testing.T) {
	values := func(comps []discord.LayoutComponent) []string {
		var vs []string
		for _, o := range comps[0].(discord.ActionRowComponent).Components[0].(discord.StringSelectMenuComponent).Options {
			vs = append(vs, o.Value)
		}
		return vs
	}
	if _, comps := pickMenu("dz:2", false); strings.Join(values(comps), ",") != "youtube_music,apple,deezer,spotify,"+otherChoice {
		t.Errorf("first pick: %v", values(comps))
	}
	if _, comps := pickMenu("dz:2", true); !strings.HasSuffix(strings.Join(values(comps), ","), ","+forgetChoice) {
		t.Errorf("change: %v", values(comps))
	}
}

// TestSpotifyKeyNeverLogged runs every key path with the default logger
// captured and checks neither the key nor the answers hold it.
func TestSpotifyKeyNeverLogged(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	b, _, sp := musicBotWith(t)
	ctx := context.Background()
	var answers []string
	bad := music.Secret{"client_id": "client-id-777", "client_secret": "wrong-secret-999"}
	answers = append(answers, b.saveKey(ctx, 5, music.Spotify, bad, "td:1").text)
	if _, ok := b.music.Keys.Get(music.Spotify); ok {
		t.Error("refused key stored")
	}
	sp.down = true
	answers = append(answers, b.saveKey(ctx, 5, music.Spotify, goodKey, "td:1").text)
	sp.down = false
	padded := music.Secret{"client_id": " " + goodKey["client_id"] + " ", "client_secret": goodKey["client_secret"] + "\n"}
	a := b.saveKey(ctx, 5, music.Spotify, padded, "td:1")
	answers = append(answers, a.text)
	if a.text != spotifyLink {
		t.Errorf("valid key answer %q", a.text)
	}
	if c, ok := b.music.Keys.Get(music.Spotify); !ok || !maps.Equal(c.Key, goodKey) || c.By != 5 {
		t.Error("valid key not stored with its contributor")
	}
	answers = append(answers, b.removeKey(7, 0, music.Spotify).text)
	if _, ok := b.music.Keys.Get(music.Spotify); !ok {
		t.Error("removed by someone else")
	}
	answers = append(answers, b.removeKey(5, 0, music.Spotify).text)
	if _, ok := b.music.Keys.Get(music.Spotify); ok {
		t.Error("contributor could not remove it")
	}

	out := logs.String() + strings.Join(answers, "\n")
	if !strings.Contains(logs.String(), "key contributed") {
		t.Errorf("nothing logged at all? %s", logs.String())
	}
	for _, secret := range []string{goodKey["client_id"], goodKey["client_secret"], bad["client_secret"]} {
		if strings.Contains(out, secret) {
			t.Errorf("%q leaked:\n%s", secret, out)
		}
	}
}
