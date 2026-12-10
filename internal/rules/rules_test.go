package rules

import (
	"slices"
	"strings"
	"testing"
)

const file1 = `
[server.1]
ping-groups = "on"
music = "stable"

[channel.10]
music = "beta"
hook = "on"

[channel.11]
ping-groups = "off"

[channel.20]
music = "off"
`

func TestMode(t *testing.T) {
	r, err := Parse([]byte(file1))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		mod  Module
		at   Place
		want Mode
	}{
		{"server rule reaches a channel", PingGroups, Place{Guild: 1, Channel: 12}, Stable},
		{"server music stable", Music, Place{Guild: 1, Channel: 12}, Stable},
		{"channel beats server", Music, Place{Guild: 1, Channel: 10}, Beta},
		{"channel off beats server on", PingGroups, Place{Guild: 1, Channel: 11}, Off},
		{"channel rule for one module leaves the others", PingGroups, Place{Guild: 1, Channel: 10}, Stable},
		{"thread inherits parent", Music, Place{Guild: 1, Channel: 99, Parent: 10}, Beta},
		{"thread rule beats parent", Music, Place{Guild: 1, Channel: 20, Parent: 10}, Off},
		{"thread inherits parent off", PingGroups, Place{Guild: 1, Channel: 99, Parent: 11}, Off},
		{"thread falls through to server", Music, Place{Guild: 1, Channel: 99, Parent: 12}, Stable},
		{"hook only where listed", Hook, Place{Guild: 1, Channel: 12}, Off},
		{"hook in listed channel", Hook, Place{Guild: 1, Channel: 10}, Stable},
		{"unknown server is off", PingGroups, Place{Guild: 2, Channel: 12}, Off},
		{"channel rule works without server rule", Music, Place{Guild: 2, Channel: 10}, Beta},
		{"unset module off", Suggestions, Place{Guild: 1, Channel: 10}, Off},
	}
	for _, tc := range tests {
		if got := r.Mode(tc.mod, tc.at); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestChimeInFileOnly(t *testing.T) {
	r, err := Parse([]byte("[channel.10]\nhook = \"on\"\nchime = \"on\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Mode(Chime, Place{Guild: 1, Channel: 10}).On() {
		t.Error("chime on in channel 10")
	}
	if slices.Contains(Panel, Chime) || len(Panel) != 4 {
		t.Errorf("panel %v: chime must stay out, four modules fit", Panel)
	}
}

func TestEmptyIsOff(t *testing.T) {
	for _, r := range []*Rules{nil, {}} {
		for _, m := range Modules {
			if r.Mode(m, Place{Guild: 1, Channel: 2}).On() || r.Uses(m) {
				t.Errorf("%s on with no rules", m)
			}
		}
	}
}

func TestParseErrors(t *testing.T) {
	for name, in := range map[string]string{
		"unknown module": "[server.1]\nchat = \"on\"",
		"beta on hook":   "[server.1]\nhook = \"beta\"",
		"stable on hook": "[server.1]\nhook = \"stable\"",
		"on for music":   "[server.1]\nmusic = \"on\"",
		"bad mode":       "[server.1]\nhook = \"yes\"",
		"bad id":         "[channel.abc]\nhook = \"on\"",
		"zero id":        "[channel.0]\nhook = \"on\"",
		"unknown table":  "[guild.1]\nhook = \"on\"",
		"not toml":       "[[[",
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestUsesAndDescribe(t *testing.T) {
	r, err := Parse([]byte(file1))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Uses(Music) || !r.Uses(Hook) || r.Uses(Suggestions) {
		t.Error("Uses wrong")
	}
	got := strings.Join(r.Describe(), "\n")
	want := "server 1: ping-groups=on music=stable\nchannel 10: music=beta hook=on\nchannel 11: ping-groups=off\nchannel 20: music=off"
	if got != want {
		t.Errorf("describe:\n%s\nwant:\n%s", got, want)
	}
}
