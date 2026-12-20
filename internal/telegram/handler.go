package telegram

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"sync"
	"time"

	"passwordbot/internal/password"
	"passwordbot/internal/settings"
)

type Handler struct {
	API     *Client
	Store   *settings.Store
	Policy  password.Policy
	states  map[int64]string
	pending map[int64]MessageRef
	mu      sync.Mutex
	Logger  *slog.Logger
}

type MessageRef struct {
	ChatID int64
	ID     int64
}

func NewHandler(api *Client, store *settings.Store, p password.Policy, l *slog.Logger) *Handler {
	return &Handler{API: api, Store: store, Policy: p, states: make(map[int64]string), pending: make(map[int64]MessageRef), Logger: l}
}
func (h *Handler) Handle(ctx context.Context, u Update) {
	if u.Callback != nil {
		h.handleCallback(ctx, u.Callback)
		return
	}
	if u.Message == nil {
		return
	}
	m := u.Message
	if m.Chat.ID != m.From.ID || m.From.ID <= 0 {
		h.send(ctx, m.Chat.ID, "Команди доступні лише у приватному чаті.")
		return
	}
	cmd, arg := command(m.Text)
	if strings.HasPrefix(m.Text, "/") {
		h.route(ctx, m, cmd, arg)
		return
	}
	if h.state(m.From.ID) == "length" {
		n, ok := integer(strings.TrimSpace(m.Text))
		if !ok || n < 8 || n > 128 {
			h.editLengthPrompt(ctx, m.From.ID, "Це має бути ціле число від 8 до 128. Спробуйте ще раз.")
			return
		}
		v := h.Store.Get(m.From.ID)
		v.Length = n
		if err := h.Store.Set(m.From.ID, v); err != nil {
			ref := h.clear(m.From.ID)
			h.send(ctx, m.Chat.ID, "Не вдалося зберегти довжину.")
			if ref.ID != 0 {
				h.editSettings(ctx, ref, m.From.ID, "")
			}
			return
		}
		ref := h.clear(m.From.ID)
		if ref.ID != 0 {
			h.editSettings(ctx, ref, m.From.ID, "Довжину збережено.")
		} else {
			h.showSettings(ctx, m.Chat.ID, m.From.ID, "Довжину збережено.")
		}
		return
	}
	if h.state(m.From.ID) == "evaluate" {
		h.clear(m.From.ID)
		h.evaluate(ctx, m.Chat.ID, m.Text)
		return
	}
	h.send(ctx, m.Chat.ID, "Скористайтеся /start для довідки.")
}
func (h *Handler) route(ctx context.Context, m *Message, cmd, arg string) {
	h.clear(m.From.ID)
	switch cmd {
	case "start", "help":
		h.send(ctx, m.Chat.ID, "<b>Генератор і навчальна оцінка паролів</b>\n/generate — згенерувати пароль\n/settings — налаштувати генерацію\n/evaluate — оцінити тестовий пароль\n/reset — скинути налаштування\n\nНе надсилайте справжні паролі. Оцінювання виконується локально, пароль не зберігається.")
	case "generate":
		v := h.Store.Get(m.From.ID)
		if e := password.ValidateGeneration(v, h.Policy.AllowedGroups); e != nil {
			h.send(ctx, m.Chat.ID, "Збережені групи не дозволені поточною політикою. Оновіть /groups.")
			return
		}
		s, e := password.Generate(v)
		if e != nil {
			h.send(ctx, m.Chat.ID, "Не вдалося згенерувати пароль.")
			return
		}
		h.send(ctx, m.Chat.ID, "<code>"+html.EscapeString(s)+"</code>\nЗгенеровано локально. Збережіть його у своєму менеджері паролів.")
		clear([]byte(s))
	case "settings":
		h.showSettings(ctx, m.Chat.ID, m.From.ID, "")
	case "setlength":
		if arg != "" {
			n, ok := integer(arg)
			if !ok || n < 8 || n > 128 {
				h.send(ctx, m.Chat.ID, "Довжина має бути цілим числом від 8 до 128.")
				return
			}
			v := h.Store.Get(m.From.ID)
			v.Length = n
			if e := h.Store.Set(m.From.ID, v); e != nil {
				h.send(ctx, m.Chat.ID, "Не вдалося зберегти довжину.")
				return
			}
			h.showSettings(ctx, m.Chat.ID, m.From.ID, "Довжину збережено.")
			return
		}
		h.set(m.From.ID, "length", MessageRef{})
		ref, err := h.API.SendKeyboardMessage(ctx, m.Chat.ID, "Надішліть бажану довжину пароля (8–128).", cancelLengthKeyboard())
		if err == nil {
			h.setPending(m.From.ID, MessageRef{ChatID: m.Chat.ID, ID: ref.MessageID})
		}
	case "groups":
		v := h.Store.Get(m.From.ID)
		v.Groups = password.Groups{}
		for _, g := range strings.Fields(strings.ToLower(arg)) {
			switch g {
			case "lower":
				v.Groups.Lower = true
			case "upper":
				v.Groups.Upper = true
			case "digits":
				v.Groups.Digits = true
			case "symbols":
				v.Groups.Symbols = true
			default:
				h.send(ctx, m.Chat.ID, "Невідома група. Виберіть: малі літери, великі літери, цифри або символи.")
				return
			}
		}
		if e := password.ValidateGeneration(v, h.Policy.AllowedGroups); e != nil {
			h.send(ctx, m.Chat.ID, "Не вдалося зберегти: має бути ввімкнена хоча б одна дозволена група символів.")
			return
		}
		if e := h.Store.Set(m.From.ID, v); e != nil {
			h.send(ctx, m.Chat.ID, "Не вдалося зберегти групи.")
			return
		}
		h.showSettings(ctx, m.Chat.ID, m.From.ID, "Групи збережено.")
	case "evaluate":
		if arg != "" {
			h.evaluate(ctx, m.Chat.ID, arg)
			return
		}
		message, err := h.API.SendKeyboardMessage(ctx, m.Chat.ID, "Надішліть лише вигаданий навчальний пароль для перевірки. Він не буде збережений.", evaluateCancelKeyboard())
		if err != nil {
			if h.Logger != nil {
				h.Logger.Warn("telegram evaluation prompt delivery failed", "error", err)
			}
			return
		}
		h.set(m.From.ID, "evaluate", MessageRef{ChatID: m.Chat.ID, ID: message.MessageID})
	case "reset":
		if e := h.Store.Delete(m.From.ID); e != nil {
			h.send(ctx, m.Chat.ID, "Не вдалося скинути налаштування.")
			return
		}
		h.clear(m.From.ID)
		h.send(ctx, m.Chat.ID, "Налаштування скинуто.")
	default:
		h.send(ctx, m.Chat.ID, "Невідома команда. /start — довідка.")
	}
}
func (h *Handler) evaluate(ctx context.Context, chat int64, s string) {
	started := time.Now()
	defer clear([]byte(s))
	r, e := password.Evaluate(s, h.Policy)
	if e != nil {
		h.send(ctx, chat, "Не вдалося оцінити ввід: перевірте, що він не довший за 128 Unicode-символів.")
		return
	}
	if time.Since(started) > time.Duration(h.Policy.MaxEvaluationMillis)*time.Millisecond {
		h.send(ctx, chat, "Перевірка перевищила встановлений ліміт часу.")
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<b>Рівень: %s</b> · бал %d/100\nДовжина: %d кодових точок · різних символів: %d · груп: %d\n", html.EscapeString(r.Level), r.Score, r.Length, r.UniqueRunes, r.CharacterGroups)
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "• %s: <code>%s</code> — %s (−%d)\n", html.EscapeString(f.Rule), html.EscapeString(f.MaskedFragment), html.EscapeString(f.Advice), f.Penalty)
	}
	for _, a := range r.Advice {
		fmt.Fprintf(&b, "• %s\n", html.EscapeString(a))
	}
	b.WriteString("Оцінка пояснювана, але не є гарантією захищеності.")
	h.send(ctx, chat, b.String())
}
func (h *Handler) handleCallback(ctx context.Context, callback *Callback) {
	if callback.Message == nil {
		_ = h.API.AnswerCallback(ctx, callback.ID, "Меню недоступне.")
		return
	}
	userID := callback.From.ID
	chatID := callback.Message.Chat.ID
	if chatID != userID || userID <= 0 {
		_ = h.API.AnswerCallback(ctx, callback.ID, "Меню недоступне.")
		return
	}
	if callback.Data == "evaluate:cancel" || callback.Data == "settings:cancel_length" {
		h.mu.Lock()
		ref := h.pending[userID]
		state := h.states[userID]
		h.mu.Unlock()
		expected := "evaluate"
		if callback.Data == "settings:cancel_length" {
			expected = "length"
		}
		if state != expected || ref.ChatID != chatID || ref.ID != callback.Message.MessageID {
			_ = h.API.AnswerCallback(ctx, callback.ID, "Меню недоступне.")
			return
		}
	}
	switch callback.Data {
	case "settings:lower", "settings:upper", "settings:digits", "settings:symbols":
		v := h.Store.Get(userID)
		switch callback.Data {
		case "settings:lower":
			v.Groups.Lower = !v.Groups.Lower
		case "settings:upper":
			v.Groups.Upper = !v.Groups.Upper
		case "settings:digits":
			v.Groups.Digits = !v.Groups.Digits
		case "settings:symbols":
			v.Groups.Symbols = !v.Groups.Symbols
		}
		if err := password.ValidateGeneration(v, h.Policy.AllowedGroups); err != nil {
			_ = h.API.AnswerCallback(ctx, callback.ID, "Залиште ввімкненою хоча б одну дозволену групу.")
			return
		}
		if err := h.Store.Set(userID, v); err != nil {
			_ = h.API.AnswerCallback(ctx, callback.ID, "Не вдалося зберегти налаштування.")
			return
		}
		_ = h.API.AnswerCallback(ctx, callback.ID, "Налаштування збережено.")
		h.editSettings(ctx, MessageRef{ChatID: chatID, ID: callback.Message.MessageID}, userID, "")
	case "settings:length":
		ref := MessageRef{ChatID: chatID, ID: callback.Message.MessageID}
		h.set(userID, "length", ref)
		_ = h.API.AnswerCallback(ctx, callback.ID, "Введіть довжину повідомленням.")
		h.API.EditMessage(ctx, chatID, ref.ID, "Надішліть бажану довжину пароля (8–128).", cancelLengthKeyboard())
	case "settings:cancel_length":
		ref := h.clear(userID)
		_ = h.API.AnswerCallback(ctx, callback.ID, "Введення скасовано.")
		if ref.ID == 0 {
			ref = MessageRef{ChatID: chatID, ID: callback.Message.MessageID}
		}
		h.editSettings(ctx, ref, userID, "Введення довжини скасовано.")
	case "evaluate:cancel":
		ref := h.clear(userID)
		_ = h.API.AnswerCallback(ctx, callback.ID, "")
		if ref.ID != 0 {
			if err := h.API.EditMessage(ctx, ref.ChatID, ref.ID, "Операцію скасовано.", nil); err != nil && h.Logger != nil {
				h.Logger.Warn("telegram evaluation prompt edit failed", "error", err)
			}
		}
	default:
		_ = h.API.AnswerCallback(ctx, callback.ID, "Невідома дія.")
	}
}

func (h *Handler) showSettings(ctx context.Context, chatID, userID int64, notice string) {
	text, keyboard := h.settingsView(userID, notice)
	if err := h.API.SendKeyboard(ctx, chatID, text, keyboard); err != nil && h.Logger != nil {
		h.Logger.Warn("telegram settings menu delivery failed", "error", err)
	}
}

func (h *Handler) editSettings(ctx context.Context, ref MessageRef, userID int64, notice string) {
	if ref.ID == 0 {
		h.showSettings(ctx, ref.ChatID, userID, notice)
		return
	}
	text, keyboard := h.settingsView(userID, notice)
	if err := h.API.EditMessage(ctx, ref.ChatID, ref.ID, text, keyboard); err != nil && h.Logger != nil {
		h.Logger.Warn("telegram settings menu edit failed", "error", err)
	}
}

func (h *Handler) settingsView(userID int64, notice string) (string, [][]Button) {
	v := h.Store.Get(userID)
	text := fmt.Sprintf("<b>Налаштування генерації</b>\nДовжина: %d\nУвімкнені групи: %s", v.Length, groupNames(v.Groups))
	if notice != "" {
		text = html.EscapeString(notice) + "\n\n" + text
	}
	keyboard := [][]Button{
		{{Text: toggleLabel(v.Groups.Lower, "Малі літери"), Data: "settings:lower"}, {Text: toggleLabel(v.Groups.Upper, "Великі літери"), Data: "settings:upper"}},
		{{Text: toggleLabel(v.Groups.Digits, "Цифри"), Data: "settings:digits"}, {Text: toggleLabel(v.Groups.Symbols, "Символи"), Data: "settings:symbols"}},
		{{Text: fmt.Sprintf("Довжина: %d · змінити", v.Length), Data: "settings:length"}},
	}
	return text, keyboard
}

func toggleLabel(enabled bool, name string) string {
	mark := "❌"
	if enabled {
		mark = "✅"
	}
	return mark + " " + name
}

func cancelLengthKeyboard() [][]Button {
	return [][]Button{{{Text: "Скасувати введення", Data: "settings:cancel_length"}}}
}

func evaluateCancelKeyboard() [][]Button {
	return [][]Button{{{Text: "Скасувати", Data: "evaluate:cancel"}}}
}

func (h *Handler) send(ctx context.Context, chat int64, s string) {
	if e := h.API.Send(ctx, chat, s); e != nil && h.Logger != nil {
		h.Logger.Warn("telegram message delivery failed", "error", e)
	}
}
func (h *Handler) set(id int64, s string, ref MessageRef) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.states[id] = s
	if ref.ID != 0 {
		h.pending[id] = ref
	} else {
		delete(h.pending, id)
	}
}
func (h *Handler) state(id int64) string { h.mu.Lock(); defer h.mu.Unlock(); return h.states[id] }
func (h *Handler) setPending(id int64, ref MessageRef) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending[id] = ref
}
func (h *Handler) clear(id int64) MessageRef {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.states, id)
	ref := h.pending[id]
	delete(h.pending, id)
	return ref
}
func (h *Handler) editLengthPrompt(ctx context.Context, userID int64, text string) {
	h.mu.Lock()
	ref := h.pending[userID]
	h.mu.Unlock()
	if ref.ID == 0 {
		return
	}
	if err := h.API.EditMessage(ctx, ref.ChatID, ref.ID, text, cancelLengthKeyboard()); err != nil && h.Logger != nil {
		h.Logger.Warn("telegram length prompt edit failed", "error", err)
	}
}
func groupNames(g password.Groups) string {
	var a []string
	if g.Lower {
		a = append(a, "малі літери")
	}
	if g.Upper {
		a = append(a, "великі літери")
	}
	if g.Digits {
		a = append(a, "цифри")
	}
	if g.Symbols {
		a = append(a, "символи")
	}
	return strings.Join(a, ", ")
}
func clear(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
