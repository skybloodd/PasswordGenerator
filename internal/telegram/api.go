package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	token string
	http  *http.Client
	base  string
}

func New(token string) *Client {
	return &Client{token: token, http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}, base: "https://api.telegram.org"}
}

// NewLocal accepts only an explicit loopback test transport; no production token is used.
func NewLocal(base string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("test transport must be http://127.0.0.1:PORT")
	}
	c := New("local-test-token")
	c.base = base
	c.http.Transport = &http.Transport{Proxy: nil}
	return c, nil
}

type Update struct {
	UpdateID int64     `json:"update_id"`
	Message  *Message  `json:"message"`
	Callback *Callback `json:"callback_query"`
}
type Message struct {
	MessageID int64  `json:"message_id"`
	From      User   `json:"from"`
	Chat      Chat   `json:"chat"`
	Text      string `json:"text"`
}
type User struct {
	ID int64 `json:"id"`
}
type Chat struct {
	ID int64 `json:"id"`
}
type Callback struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}
type result[T any] struct {
	OK          bool   `json:"ok"`
	Result      T      `json:"result"`
	Description string `json:"description"`
}

func (c *Client) call(ctx context.Context, method string, data any, out any) error {
	b, e := json.Marshal(data)
	if e != nil {
		return e
	}
	if method != "getUpdates" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/bot"+c.token+"/"+method, bytes.NewReader(b))
	if e != nil {
		return errors.New("could not construct Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := c.http.Do(req)
	if e != nil {
		return errors.New("Telegram request failed")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("telegram returned HTTP %d", res.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil {
		return errors.New("could not read Telegram response")
	}
	var parsed result[json.RawMessage]
	if e = json.Unmarshal(raw, &parsed); e != nil {
		return errors.New("invalid Telegram response")
	}
	if !parsed.OK {
		return errors.New("Telegram API rejected request")
	}
	if out != nil {
		if err := json.Unmarshal(parsed.Result, out); err != nil {
			return errors.New("invalid Telegram response payload")
		}
	}
	return nil
}
func (c *Client) Poll(ctx context.Context, offset int64) ([]Update, error) {
	var updates []Update
	e := c.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"message", "callback_query"}}, &updates)
	return updates, e
}
func (c *Client) Send(ctx context.Context, chat int64, text string) error {
	return c.call(ctx, "sendMessage", map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true}, nil)
}
func (c *Client) SendKeyboard(ctx context.Context, chat int64, text string, keyboard [][]Button) error {
	return c.call(ctx, "sendMessage", map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true, "reply_markup": InlineKeyboard{InlineKeyboard: keyboard}}, nil)
}
func (c *Client) SendKeyboardMessage(ctx context.Context, chat int64, text string, keyboard [][]Button) (Message, error) {
	var message Message
	err := c.call(ctx, "sendMessage", map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true, "reply_markup": InlineKeyboard{InlineKeyboard: keyboard}}, &message)
	return message, err
}
func (c *Client) EditMessage(ctx context.Context, chat int64, messageID int64, text string, keyboard [][]Button) error {
	if keyboard == nil {
		keyboard = [][]Button{}
	}
	return c.call(ctx, "editMessageText", map[string]any{"chat_id": chat, "message_id": messageID, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true, "reply_markup": InlineKeyboard{InlineKeyboard: keyboard}}, nil)
}

type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}
type InlineKeyboard struct {
	InlineKeyboard [][]Button `json:"inline_keyboard"`
}

func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]string{"callback_query_id": id, "text": text}, nil)
}
func (c *Client) SetCommands(ctx context.Context) error {
	return c.call(ctx, "setMyCommands", map[string]any{"commands": []map[string]string{{"command": "start", "description": "Довідка"}, {"command": "generate", "description": "Згенерувати пароль"}, {"command": "settings", "description": "Налаштувати генерацію"}, {"command": "evaluate", "description": "Оцінити тестовий пароль"}, {"command": "reset", "description": "Скинути налаштування"}}}, nil)
}
func command(text string) (string, string) {
	s := strings.TrimSpace(text)
	if s == "" || s[0] != '/' {
		return "", s
	}
	parts := strings.SplitN(s, " ", 2)
	c := strings.SplitN(strings.TrimPrefix(parts[0], "/"), "@", 2)[0]
	arg := ""
	if len(parts) > 1 {
		arg = strings.TrimSpace(parts[1])
	}
	return strings.ToLower(c), arg
}
func integer(s string) (int, bool) { n, e := strconv.Atoi(s); return n, e == nil }
