package music

import (
	"encoding/json"
	"net/url"
)

// searchQuery is the plain query sent to a search: main artist and base title.
func searchQuery(t Track) string { return artists(t.Artist)[0] + " " + baseTitle(t.Title) }

// ITunesSearchURL is the keyless iTunes Search API, songs only.
func ITunesSearchURL(t Track) string {
	return "https://itunes.apple.com/search?" + url.Values{
		"term": {searchQuery(t)}, "entity": {"song"}, "limit": {"5"}, "country": {"US"}}.Encode()
}

// ParseITunesSearch reads an iTunes Search answer as candidates, songs only,
// in order. The tracking parameter is dropped from each link.
func ParseITunesSearch(b []byte) ([]Candidate, error) {
	var r struct {
		Results []struct {
			Kind       string `json:"kind"`
			TrackName  string `json:"trackName"`
			ArtistName string `json:"artistName"`
			URL        string `json:"trackViewUrl"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, s := range r.Results {
		if s.Kind != "song" {
			continue
		}
		out = append(out, Candidate{Title: s.TrackName, Artists: []string{s.ArtistName}, URL: dropQuery(s.URL, "uo")})
	}
	return out, nil
}

// DeezerSearchURL is Deezer's keyless search with the plain query: its
// fielded artist:/track: search misses tracks the plain one finds first.
func DeezerSearchURL(t Track) string {
	return "https://api.deezer.com/search?" + url.Values{"q": {searchQuery(t)}, "limit": {"5"}}.Encode()
}

// ParseDeezerSearch reads a Deezer search answer as candidates, in order.
// The full title (with its version, like "(Live)") is the one compared.
func ParseDeezerSearch(b []byte) ([]Candidate, error) {
	var r struct {
		Data []struct {
			Type   string `json:"type"`
			Title  string `json:"title"`
			Link   string `json:"link"`
			Artist struct {
				Name string `json:"name"`
			} `json:"artist"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, d := range r.Data {
		if d.Type != "" && d.Type != "track" {
			continue
		}
		out = append(out, Candidate{Title: d.Title, Artists: []string{d.Artist.Name}, URL: d.Link})
	}
	return out, nil
}

// dropQuery removes one query parameter from link.
func dropQuery(link, param string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	q := u.Query()
	q.Del(param)
	u.RawQuery = q.Encode()
	return u.String()
}
