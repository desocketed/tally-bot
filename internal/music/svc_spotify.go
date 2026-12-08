package music

import (
	"context"
	"net/url"
)

const Spotify Service = "spotify"

// spotifyDef keys "sp:<id>"; looking it up takes a contributed app's client
// credentials.
var spotifyDef = Def{
	ID: Spotify, Name: "Spotify", Saveable: true,
	Short: "sp", Hosts: []string{"open.spotify.com"},
	TrackID: func(_ *url.URL, seg []string) string { return after(seg, "track") },
	Link:    prefixed("https://open.spotify.com/track/"),
	Key: &KeySpec{
		Fields: []KeyField{
			{ID: "client_id", Label: "Client ID", MaxLen: 64},
			{ID: "client_secret", Label: "Client secret", MaxLen: 64},
		},
		NewClient: func() KeyedClient { return spotifyKeyed{NewSpotifyClient()} },
	},
}

// spotifyKeyed is SpotifyClient as a KeyedClient.
type spotifyKeyed struct{ *SpotifyClient }

func spotifyKeyOf(k Secret) SpotifyKey {
	return SpotifyKey{ClientID: k["client_id"], Secret: k["client_secret"]}
}

func (c spotifyKeyed) Validate(ctx context.Context, k Secret) error {
	return c.SpotifyClient.Validate(ctx, spotifyKeyOf(k))
}

func (c spotifyKeyed) Search(ctx context.Context, k Secret, t Track) (string, bool, error) {
	return c.SpotifyClient.Search(ctx, spotifyKeyOf(k), t)
}
