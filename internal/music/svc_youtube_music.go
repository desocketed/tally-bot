package music

// YouTubeMusic is found for every track by the YouTube Music search itself
// (see Client.lookup); its links carry no track key.
const YouTubeMusic Service = "youtube_music"

var youTubeMusicDef = Def{ID: YouTubeMusic, Name: "YouTube Music", Saveable: true}

// YouTubeMusicURL is a video's YouTube Music link.
func YouTubeMusicURL(videoID string) string { return "https://music.youtube.com/watch?v=" + videoID }
