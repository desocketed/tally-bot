package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"

	"ping-groups/internal/music"
)

const fakeRadio music.Service = "fakeradio"

// fakeKeyed is a keyed service's client taking a single API token.
type fakeKeyed struct{ forgot int }

const radioLink = "https://radio.example/t/1"

func (*fakeKeyed) Validate(_ context.Context, k music.Secret) error {
	if k["token"] != "tok-good" {
		return music.ErrBadKey
	}
	return nil
}

func (*fakeKeyed) Search(_ context.Context, k music.Secret, _ music.Track) (string, bool, error) {
	return radioLink, k["token"] == "tok-good", nil
}

func (f *fakeKeyed) Forget() { f.forgot++ }

// withFakeRadio registers fakeRadio, a saveable service needing a token, for
// the test, and gives b its client.
func withFakeRadio(t *testing.T, b *Bot) *fakeKeyed {
	c := &fakeKeyed{}
	t.Cleanup(music.Register(music.Def{ID: fakeRadio, Name: "FakeRadio", Saveable: true,
		Key: &music.KeySpec{Fields: []music.KeyField{{ID: "token", Label: "API token", MaxLen: 80}},
			NewClient: func() music.KeyedClient { return c }}}))
	b.music.Keyed[fakeRadio] = c
	return c
}

func TestKeyedServiceFlow(t *testing.T) {
	b, _, _ := musicBotWith(t)
	c := withFakeRadio(t, b)
	ctx := context.Background()
	const user, other = 5, 7

	// Without a key: "FakeRadio ⚙" on the reply, leading to the prompt.
	found, keyed := b.music.keyedLinks(ctx, tracks["dz:2"])
	order, to := buttons(t, musicRows(tracks["dz:2"], found, keyed))
	if !strings.Contains(strings.Join(order, ","), "Spotify ⚙,FakeRadio ⚙,🎧 Mine") ||
		to["FakeRadio ⚙"] != MusicKeyID(MusicSetup, fakeRadio, "dz:2") {
		t.Errorf("rows without a key: %v %v", order, to)
	}
	if r, err := ParseMusicID(to["FakeRadio ⚙"]); err != nil || r.Service != fakeRadio {
		t.Errorf("setup id: %+v %v", r, err)
	}

	// The modal asks for the service's own fields.
	form := keyForm(fakeRadio, "dz:2")
	if form.Title != "FakeRadio developer key" || len(form.Components) != 1 ||
		form.CustomID != MusicKeyID(MusicKeyForm, fakeRadio, "dz:2") {
		t.Errorf("form %+v", form)
	}
	in := form.Components[0].(discord.LabelComponent).Component.(discord.TextInputComponent)
	if in.CustomID != "token" || !in.Required {
		t.Errorf("input %+v", in)
	}

	// Mine on it asks for the key too.
	if err := b.music.Prefs.Set(user, fakeRadio); err != nil {
		t.Fatal(err)
	}
	a := b.mine(ctx, user, 0, "dz:2")
	if _, to := buttons(t, a.comps); a.text != "FakeRadio needs a developer key." ||
		to["Add key"] != MusicKeyID(MusicAddKey, fakeRadio, "dz:2") {
		t.Errorf("mine without a key: %q %v", a.text, to)
	}

	// Saving: refused, incomplete, then good.
	if a := b.saveKey(ctx, user, fakeRadio, music.Secret{"token": "nope"}, "dz:2"); !strings.Contains(a.text, "FakeRadio refused") {
		t.Errorf("bad token: %q", a.text)
	}
	if a := b.saveKey(ctx, user, fakeRadio, music.Secret{"token": "  "}, "dz:2"); !strings.Contains(a.text, "Every field") {
		t.Errorf("empty token: %q", a.text)
	}
	if a := b.saveKey(ctx, user, fakeRadio, music.Secret{"token": "tok-good"}, "dz:2"); a.text != radioLink || c.forgot != 1 {
		t.Errorf("good token: %q", a.text)
	}
	if _, ok := b.music.Keys.Get(music.Spotify); ok {
		t.Error("the key went to another service")
	}
	if a := b.mine(ctx, user, 0, "dz:2"); a.text != radioLink {
		t.Errorf("mine with a key: %q", a.text)
	}
	found, keyed = b.music.keyedLinks(ctx, tracks["dz:2"])
	if order, _ := buttons(t, musicRows(tracks["dz:2"], found, keyed)); !strings.Contains(strings.Join(order, ","), "Spotify ⚙,FakeRadio,🎧 Mine") {
		t.Errorf("rows with a key: %v", order)
	}

	// Removal: not by others, yes by an admin.
	if b.removeKey(other, 0, fakeRadio); !hasKey(b, fakeRadio) {
		t.Error("removed by someone else")
	}
	if a := b.removeKey(other, discord.PermissionAdministrator, fakeRadio); a.text != "FakeRadio key removed." || hasKey(b, fakeRadio) {
		t.Errorf("admin removal: %q", a.text)
	}
}

func hasKey(b *Bot, s music.Service) bool {
	_, ok := b.music.Keys.Get(s)
	return ok
}
