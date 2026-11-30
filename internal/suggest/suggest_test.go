package suggest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func sse(w http.ResponseWriter, parts ...string) {
	w.Header().Set("content-type", "text/event-stream")
	for _, p := range parts {
		fmt.Fprintf(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":%q}}\n\n", p)
		w.(http.Flusher).Flush()
	}
}

var chat = []Message{
	{Author: 7, Name: "ann", Text: "movie night?", Verified: true},
	{Author: 8, Name: "bot", Text: "hi"},
}

func TestSuggest(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("x-api-key") + "|" + r.Header.Get("anthropic-version")
		time.Sleep(5 * time.Millisecond)
		sse(w, `Sure {"name":"Movie night","desc":"film","dur`, `ation":"3h","users":["7","8","99"]}`, ` trailing`)
	}))
	defer srv.Close()
	c := New("k", 3)
	c.URL = srv.URL
	var lat []time.Duration
	for range 3 {
		s := time.Now()
		r, err := c.Suggest(context.Background(), chat)
		lat = append(lat, time.Since(s))
		// The bot (8) and the unknown ID (99) are dropped.
		if err != nil || r.Name != "Movie night" || r.Duration != "3h" || len(r.Users) != 1 || r.Users[0] != 7 {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if got != "k|2023-06-01" {
		t.Fatal(got)
	}
	slices.Sort(lat)
	t.Logf("median %v over %d calls", lat[len(lat)/2], len(lat))
	if _, err := c.Suggest(context.Background(), chat); err != ErrCap {
		t.Fatalf("cap: %v", err)
	}
}

func TestFailures(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer slow.Close()
	c := New("k", 9)
	c.URL = slow.URL
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Suggest(ctx, chat); err == nil {
		t.Fatal("timeout not an error")
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	c.URL = bad.URL
	if _, err := c.Suggest(context.Background(), chat); err == nil {
		t.Fatal("500 not an error")
	}
	if _, err := c.Suggest(context.Background(), nil); err == nil {
		t.Fatal("empty chat accepted")
	}
}

func TestBufferAndTranscript(t *testing.T) {
	b := NewBuffer(2)
	for i := range 3 {
		b.Add(1, Message{Text: fmt.Sprint(i)})
	}
	if r := b.Recent(1); len(r) != 2 || r[0].Text != "1" {
		t.Fatalf("%+v", r)
	}
	b.Seed(1, []Message{{Text: "old"}})
	if b.Recent(1)[0].Text != "1" {
		t.Fatal("seed overwrote a live buffer")
	}
	if l := transcript([]Message{{Author: 1, Text: strings.Repeat("x", 500)}}); len(l) > 260 {
		t.Fatalf("not trimmed: %d", len(l))
	}
}
