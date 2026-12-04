package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drs/gre-panel/internal/db"
	"github.com/drs/gre-panel/internal/settings"
)

func newStore(t *testing.T) (context.Context, *settings.Store) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("opening the test database failed: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Init(ctx, database); err != nil {
		t.Fatalf("initialising the test database failed: %v", err)
	}
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatalf("creating the settings store failed: %v", err)
	}
	return ctx, store
}

func setSettings(t *testing.T, ctx context.Context, store *settings.Store, kv map[string]any) {
	t.Helper()
	if _, err := store.Update(ctx, kv, nil); err != nil {
		t.Fatalf("updating settings failed: %v", err)
	}
}

func TestRenderSubstitutesAndKeepsUnknown(t *testing.T) {
	out := Render("Tunnel {tunnel} is {state} ({missing})", map[string]string{
		"tunnel": "gre-a-1", "state": "Down",
	})
	if out != "Tunnel gre-a-1 is Down ({missing})" {
		t.Errorf("Render = %q", out)
	}
	if got := Render("", nil); got != "{event}: {detail}" {
		t.Errorf("empty template default = %q", got)
	}
}

func TestNotifyNeverBlocksAndDropsWhenFull(t *testing.T) {
	ctx, store := newStore(t)
	setSettings(t, ctx, store, map[string]any{"notifications.telegram.enabled": true})

	n := New(Deps{Settings: store})
	// The worker is not started, so nothing drains the queue.
	for i := 0; i < queueDepth*2; i++ {
		n.Notify(Message{Event: EventTunnelDown, Vars: map[string]string{"tunnel": "x"}})
	}
	if got := len(n.queue); got != queueDepth {
		t.Errorf("queue length = %d, want it capped at %d", got, queueDepth)
	}
}

func TestNotifyRespectsToggleAndEnabled(t *testing.T) {
	ctx, store := newStore(t)
	setSettings(t, ctx, store, map[string]any{
		"notifications.telegram.enabled":         true,
		"notifications.telegram.on_tunnel_down":  false,
	})

	n := New(Deps{Settings: store})
	n.Notify(Message{Event: EventTunnelDown})
	if got := len(n.queue); got != 0 {
		t.Errorf("a disabled event enqueued %d messages, want 0", got)
	}

	n.Notify(Message{Event: EventQuota})
	if got := len(n.queue); got != 1 {
		t.Errorf("an enabled event enqueued %d messages, want 1", got)
	}

	setSettings(t, ctx, store, map[string]any{"notifications.telegram.enabled": false})
	n.Notify(Message{Event: EventQuota})
	if got := len(n.queue); got != 1 {
		t.Errorf("a message got through while disabled: queue = %d", got)
	}
}

func TestSendPostsToConfiguredBase(t *testing.T) {
	ctx, store := newStore(t)
	setSettings(t, ctx, store, map[string]any{
		"notifications.telegram.bot_token": "SECRET123",
		"notifications.telegram.chat_id":   "42",
	})

	var gotPath, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		gotBody = string(buf)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer server.Close()

	n := New(Deps{
		Settings:   store,
		HTTPClient: server.Client(),
		ValidateBase: func(ctx context.Context, raw string) (string, error) {
			return server.URL, nil
		},
	})

	if err := n.Send(ctx, "hello"); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if !strings.HasSuffix(gotPath, "/botSECRET123/sendMessage") {
		t.Errorf("path = %q, want the token in it", gotPath)
	}
	if !strings.Contains(gotBody, `"chat_id":"42"`) || !strings.Contains(gotBody, `"text":"hello"`) {
		t.Errorf("body = %q", gotBody)
	}
}

func TestSendFailureDoesNotLeakToken(t *testing.T) {
	ctx, store := newStore(t)
	setSettings(t, ctx, store, map[string]any{
		"notifications.telegram.bot_token": "SECRET123",
		"notifications.telegram.chat_id":   "42",
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	base := server.URL
	server.Close() // nothing is listening now, so the request fails at dial time

	n := New(Deps{
		Settings:   store,
		HTTPClient: server.Client(),
		ValidateBase: func(ctx context.Context, raw string) (string, error) {
			return base, nil
		},
	})

	err := n.Send(ctx, "hello")
	if err == nil {
		t.Fatal("Send reported success against a closed server")
	}
	if strings.Contains(err.Error(), "SECRET123") {
		t.Errorf("the error leaked the token: %q", err.Error())
	}
}

func TestSendRefusesUpstreamRejection(t *testing.T) {
	ctx, store := newStore(t)
	setSettings(t, ctx, store, map[string]any{
		"notifications.telegram.bot_token": "SECRET123",
		"notifications.telegram.chat_id":   "42",
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "description": "chat not found"})
	}))
	defer server.Close()

	n := New(Deps{
		Settings:   store,
		HTTPClient: server.Client(),
		ValidateBase: func(ctx context.Context, raw string) (string, error) {
			return server.URL, nil
		},
	})

	err := n.Send(ctx, "hello")
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Errorf("error = %v, want it to carry the API description", err)
	}
}