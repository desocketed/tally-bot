package music

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

// KeySpec is what a service that needs a contributed developer key asks
// for: the modal's fields and the client that checks and uses the key.
type KeySpec struct {
	// Fields are the modal's inputs, at most five (Discord's limit); every
	// one is required.
	Fields []KeyField
	// NewClient builds the service's keyed client, once per bot.
	NewClient func() KeyedClient
}

// KeyField is one input of a key modal.
type KeyField struct {
	ID     string // the stored field name, also the input's custom_id
	Label  string
	MaxLen int
}

// KeyedClient looks a service up with a contributed key.
type KeyedClient interface {
	// Validate checks k with the service; ErrBadKey if it refuses.
	Validate(ctx context.Context, k Secret) error
	// Search is the service's link of t, if it is sure of one.
	Search(ctx context.Context, k Secret, t Track) (link string, ok bool, err error)
	// Forget drops what the client holds for a key, after it changes.
	Forget()
}

// Secret is a contributed key's fields by KeyField.ID. It prints, logs and
// marshals as "[redacted]" however it is formatted, so it cannot leak by a
// log line or an error.
type Secret map[string]string

func (Secret) String() string               { return redacted }
func (Secret) GoString() string             { return redacted }
func (Secret) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (Secret) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte(redacted)) }
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Complete is k trimmed and holding exactly spec's fields, each non-empty;
// false when one is missing or empty.
func (spec KeySpec) Complete(k Secret) (Secret, bool) {
	out := Secret{}
	for _, f := range spec.Fields {
		v := strings.TrimSpace(k[f.ID])
		if v == "" {
			return nil, false
		}
		out[f.ID] = v
	}
	return out, true
}

// NeedsKey reports whether looking s up takes a contributed developer key.
func (s Service) NeedsKey() bool {
	d, ok := Lookup(s)
	return ok && d.Key != nil
}

// NewKeyedClients builds the keyed client of every service that needs a key.
func NewKeyedClients() map[Service]KeyedClient {
	out := map[Service]KeyedClient{}
	for _, d := range services {
		if d.Key != nil {
			out[d.ID] = d.Key.NewClient()
		}
	}
	return out
}

// Register adds d to the known services until the returned func is called.
// The real services are the services list; this is for tests that need a
// service of their own.
func Register(d Def) (unregister func()) {
	services = append(services, d)
	return func() {
		services = slices.DeleteFunc(services, func(o Def) bool { return o.ID == d.ID })
	}
}
