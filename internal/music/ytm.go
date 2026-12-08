package music

import (
	"encoding/json"
	"strings"
)

// The YouTube Music web client's search, as ytmusicapi sends it: the
// WEB_REMIX client and the params that filter to the "Songs" shelf.
const (
	searchURL     = "https://music.youtube.com/youtubei/v1/search?prettyPrint=false"
	clientName    = "WEB_REMIX"
	clientVersion = "1.20251201.01.00"
	songsParams   = "EgWKAQIIAWoMEA4QChADEAQQCRAF"
	songsShelf    = "Songs" // the shelf title with hl=en
)

// Song is one result of the songs search.
type Song struct {
	VideoID   string
	Title     string
	Artists   []string
	Album     string
	VideoType string // MUSIC_VIDEO_TYPE_ATV for catalog audio, _OMV for official videos
}

func searchBody(query string) []byte {
	b, _ := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]string{
			"clientName": clientName, "clientVersion": clientVersion, "hl": "en", "gl": "US"}},
		"query":  query,
		"params": songsParams,
	})
	return b
}

type runs struct {
	Runs []struct {
		Text               string `json:"text"`
		NavigationEndpoint struct {
			WatchEndpoint struct {
				VideoID string `json:"videoId"`
				Config  struct {
					Music struct {
						VideoType string `json:"musicVideoType"`
					} `json:"watchEndpointMusicConfig"`
				} `json:"watchEndpointMusicSupportedConfigs"`
			} `json:"watchEndpoint"`
			BrowseEndpoint struct {
				Config struct {
					Music struct {
						PageType string `json:"pageType"`
					} `json:"browseEndpointContextMusicConfig"`
				} `json:"browseEndpointContextSupportedConfigs"`
			} `json:"browseEndpoint"`
		} `json:"navigationEndpoint"`
	} `json:"runs"`
}

type flexColumn struct {
	Column struct {
		Text runs `json:"text"`
	} `json:"musicResponsiveListItemFlexColumnRenderer"`
}

type searchResponse struct {
	Contents struct {
		Tabbed struct {
			Tabs []struct {
				Tab struct {
					Content struct {
						Sections struct {
							Contents []struct {
								Shelf *struct {
									Title    runs `json:"title"`
									Contents []struct {
										Item struct {
											FlexColumns      []flexColumn `json:"flexColumns"`
											PlaylistItemData struct {
												VideoID string `json:"videoId"`
											} `json:"playlistItemData"`
										} `json:"musicResponsiveListItemRenderer"`
									} `json:"contents"`
								} `json:"musicShelfRenderer"`
							} `json:"contents"`
						} `json:"sectionListRenderer"`
					} `json:"content"`
				} `json:"tabRenderer"`
			} `json:"tabs"`
		} `json:"tabbedSearchResultsRenderer"`
	} `json:"contents"`
}

// ParseSearch reads the "Songs" shelf of a search answer, in order. Results
// outside that shelf are never returned: only it holds catalog tracks.
func ParseSearch(b []byte) ([]Song, error) {
	var r searchResponse
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Song
	for _, tab := range r.Contents.Tabbed.Tabs {
		for _, sec := range tab.Tab.Content.Sections.Contents {
			sh := sec.Shelf
			if sh == nil || len(sh.Title.Runs) == 0 || sh.Title.Runs[0].Text != songsShelf {
				continue
			}
			for _, c := range sh.Contents {
				if s, ok := song(c.Item.FlexColumns, c.Item.PlaylistItemData.VideoID); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
}

// song reads a result row: column 0 is the title, column 1 is
// "artists • album • duration".
func song(cols []flexColumn, videoID string) (Song, bool) {
	if len(cols) < 2 || len(cols[0].Column.Text.Runs) == 0 {
		return Song{}, false
	}
	t := cols[0].Column.Text.Runs[0]
	w := t.NavigationEndpoint.WatchEndpoint
	s := Song{VideoID: w.VideoID, Title: t.Text, VideoType: w.Config.Music.VideoType}
	if s.VideoID == "" {
		s.VideoID = videoID
	}
	inArtists := true
	for _, r := range cols[1].Column.Text.Runs {
		switch {
		case r.Text == " • ":
			inArtists = false
		case r.NavigationEndpoint.BrowseEndpoint.Config.Music.PageType == "MUSIC_PAGE_TYPE_ALBUM":
			s.Album = r.Text
		case inArtists && !isJoiner(r.Text):
			s.Artists = append(s.Artists, strings.TrimSpace(r.Text))
		}
	}
	return s, s.VideoID != "" && s.Title != "" && len(s.Artists) > 0
}

// isJoiner is the text between two artist runs.
func isJoiner(t string) bool {
	switch strings.TrimSpace(t) {
	case "", ",", "&", "and", "x", "feat.":
		return true
	}
	return false
}
