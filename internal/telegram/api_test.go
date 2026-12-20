package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"passwordbot/internal/password"
	"passwordbot/internal/settings"
	"testing"
)

func TestTelegramAPIRequestAndCommandParsing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
	}))
	defer server.Close()
	c := New("test-token")
	c.base = server.URL
	if _, e := c.Poll(context.Background(), 3); e != nil {
		t.Fatal(e)
	}
	name, arg := command("/generate@samplebot")
	if name != "generate" || arg != "" {
		t.Fatalf("%q %q", name, arg)
	}
}

func TestEditMessageIncludesInlineKeyboard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/editMessageText") {
			t.Errorf("unexpected method path %s", r.URL.Path)
		}
		var payload struct {
			ChatID    int64  `json:"chat_id"`
			MessageID int64  `json:"message_id"`
			Text      string `json:"text"`
			Markup    struct {
				Rows [][]Button `json:"inline_keyboard"`
			} `json:"reply_markup"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.ChatID != 12 || payload.MessageID != 34 || payload.Text != "Меню" || len(payload.Markup.Rows) != 1 || payload.Markup.Rows[0][0].Text != "✅ Малі літери" {
			t.Errorf("unexpected edit payload: %+v", payload)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()
	api := New("test-token")
	api.base = server.URL
	if err := api.EditMessage(context.Background(), 12, 34, "Меню", [][]Button{{{Text: "✅ Малі літери", Data: "settings:lower"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestEditMessageRemovesInlineKeyboard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Markup struct {
				Rows [][]Button `json:"inline_keyboard"`
			} `json:"reply_markup"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Markup.Rows == nil || len(payload.Markup.Rows) != 0 {
			t.Errorf("expected an empty inline keyboard, got %+v", payload.Markup.Rows)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()
	api := New("test-token")
	api.base = server.URL
	if err := api.EditMessage(context.Background(), 12, 34, "Операцію скасовано.", nil); err != nil {
		t.Fatal(err)
	}
}

func TestEvaluateDoesNotPersistOrReturnInput(t *testing.T) {
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottest-token/sendMessage" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		var payload struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		sent = payload.Text
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	api := New("test-token")
	api.base = server.URL
	settingsPath := filepath.Join(t.TempDir(), "users.json")
	store, err := settings.Open(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	preferences := password.Generation{Length: 16, Groups: password.Groups{Lower: true}}
	if err := store.Set(77, preferences); err != nil {
		t.Fatal(err)
	}
	policy := password.DefaultPolicy()
	handler := NewHandler(api, store, policy, slog.New(slog.NewTextHandler(io.Discard, nil)))
	secret := "Secret-Value<>&-739!"
	handler.Handle(context.Background(), Update{Message: &Message{From: User{ID: 77}, Chat: Chat{ID: 77}, Text: "/evaluate " + secret}})
	if strings.Contains(sent, secret) {
		t.Fatal("evaluation response contains full input")
	}
	persisted, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), secret) {
		t.Fatal("settings file contains evaluation input")
	}
}

func TestWorkerPoolPreservesUserOrder(t *testing.T) {
	received := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		received <- payload.Text
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	api := New("test-token")
	api.base = server.URL
	store, err := settings.Open(filepath.Join(t.TempDir(), "users.json"))
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(api, store, password.DefaultPolicy(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	pool, err := NewWorkerPool(handler, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx)
	for _, commandText := range []string{"/start", "/settings"} {
		if err := pool.Dispatch(ctx, Update{UpdateID: 1, Message: &Message{From: User{ID: 17}, Chat: Chat{ID: 17}, Text: commandText}}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := <-received, <-received
	if !strings.HasPrefix(first, "<b>Генератор") || !strings.HasPrefix(second, "<b>Налаштування генерації") {
		t.Fatalf("updates reordered: %q then %q", first, second)
	}
}

func TestTelegramErrorsDoNotExposeToken(t *testing.T) {
	api := New("sensitive-test-token")
	api.base = "http://127.0.0.1:1"
	err := api.Send(context.Background(), 1, "test")
	if err == nil {
		t.Fatal("expected request failure")
	}
	if strings.Contains(err.Error(), api.token) {
		t.Fatal("request error exposed Telegram token")
	}
}
