package password

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Groups struct {
	Lower   bool `json:"lower"`
	Upper   bool `json:"upper"`
	Digits  bool `json:"digits"`
	Symbols bool `json:"symbols"`
}
type Generation struct {
	Length int    `json:"length"`
	Groups Groups `json:"groups"`
}
type PatternPolicy struct {
	Threshold     int  `json:"threshold"`
	MaskRunes     int  `json:"mask_runes"`
	Penalty       int  `json:"penalty"`
	NormalizeLeet bool `json:"normalize_leet"`
}
type Policy struct {
	MinLength           int                      `json:"min_length"`
	RecommendedLength   int                      `json:"recommended_length"`
	MaxInputRunes       int                      `json:"max_input_runes"`
	MinUniqueRunes      int                      `json:"min_unique_runes"`
	AllowedGroups       Groups                   `json:"allowed_groups"`
	LevelThresholds     map[string]int           `json:"level_thresholds"`
	CriticalLevel       string                   `json:"critical_level"`
	Patterns            map[string]PatternPolicy `json:"patterns"`
	MaxEvaluationMillis int                      `json:"max_evaluation_millis"`
}
type Finding struct {
	Rule           string `json:"rule"`
	MaskedFragment string `json:"masked_fragment"`
	Advice         string `json:"advice"`
	Penalty        int    `json:"penalty"`
	Critical       bool   `json:"critical"`
}
type Report struct {
	Level           string    `json:"level"`
	Score           int       `json:"score"`
	Length          int       `json:"length_runes"`
	UniqueRunes     int       `json:"unique_runes"`
	CharacterGroups int       `json:"character_groups"`
	Findings        []Finding `json:"findings"`
	Advice          []string  `json:"advice"`
}

//go:embed data/pwdb_top1000.txt
var dictionaryData string

var commonPasswords = strings.Fields(dictionaryData)
var normalizedCommonPasswords = normalizeDictionary(commonPasswords)

var ErrInputTooLong = errors.New("input exceeds configured rune limit")
var ErrInvalidUTF8 = errors.New("input is not valid UTF-8")

func DefaultPolicy() Policy {
	return Policy{MinLength: 8, RecommendedLength: 14, MaxInputRunes: 128, MinUniqueRunes: 6, AllowedGroups: Groups{true, true, true, true}, LevelThresholds: map[string]int{"weak": 0, "fair": 35, "good": 60, "strong": 80}, CriticalLevel: "weak", MaxEvaluationMillis: 50, Patterns: map[string]PatternPolicy{
		"dictionary": {4, 2, 30, true}, "repeat": {3, 3, 35, false}, "sequence": {3, 2, 20, false}, "keyboard": {3, 3, 25, true}, "year_date": {4, 2, 15, false}, "leet": {4, 3, 20, true},
	}}
}
func (p Policy) Validate() error {
	if p.MinLength < 1 || p.RecommendedLength < p.MinLength || p.MaxInputRunes < 1 || p.MaxInputRunes > 128 || p.MinUniqueRunes < 1 {
		return errors.New("invalid policy limits")
	}
	if p.MaxEvaluationMillis < 1 || p.MaxEvaluationMillis > 50 {
		return errors.New("invalid evaluation time budget")
	}
	if !p.AllowedGroups.Lower && !p.AllowedGroups.Upper && !p.AllowedGroups.Digits && !p.AllowedGroups.Symbols {
		return errors.New("policy must allow at least one character group")
	}
	if p.LevelThresholds["weak"] < 0 || p.LevelThresholds["fair"] < p.LevelThresholds["weak"] || p.LevelThresholds["good"] < p.LevelThresholds["fair"] || p.LevelThresholds["strong"] < p.LevelThresholds["good"] || p.LevelThresholds["strong"] > 100 {
		return errors.New("invalid level thresholds")
	}
	if p.CriticalLevel != "weak" && p.CriticalLevel != "fair" && p.CriticalLevel != "good" {
		return errors.New("invalid critical level")
	}
	for _, k := range []string{"dictionary", "repeat", "sequence", "keyboard", "year_date", "leet"} {
		v, ok := p.Patterns[k]
		if !ok || v.Threshold < 1 || v.Threshold > p.MaxInputRunes || v.MaskRunes < 0 || v.MaskRunes > p.MaxInputRunes || v.Penalty < 0 || v.Penalty > 100 {
			return fmt.Errorf("invalid pattern policy: %s", k)
		}
	}
	return nil
}
func ValidateGeneration(c Generation, allowed Groups) error {
	if c.Length < 8 || c.Length > 128 {
		return errors.New("length must be between 8 and 128")
	}
	if !c.Groups.Lower && !c.Groups.Upper && !c.Groups.Digits && !c.Groups.Symbols {
		return errors.New("select at least one character group")
	}
	if (c.Groups.Lower && !allowed.Lower) || (c.Groups.Upper && !allowed.Upper) || (c.Groups.Digits && !allowed.Digits) || (c.Groups.Symbols && !allowed.Symbols) {
		return errors.New("selected character group is disallowed by policy")
	}
	return nil
}
func Generate(c Generation) (string, error) {
	if err := ValidateGeneration(c, Groups{Lower: true, Upper: true, Digits: true, Symbols: true}); err != nil {
		return "", err
	}
	sets := []struct {
		on    bool
		chars string
	}{{c.Groups.Lower, "abcdefghijklmnopqrstuvwxyz"}, {c.Groups.Upper, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}, {c.Groups.Digits, "0123456789"}, {c.Groups.Symbols, "!@#$%^&*()-_=+[]{}:,.?/"}}
	alphabet := ""
	for _, group := range sets {
		if group.on {
			alphabet += group.chars
		}
	}
	out := make([]byte, c.Length)
	n := uint64(len(alphabet))
	limit := uint64(256) - uint64(256)%n
	filled := 0
	for filled < len(out) {
		batchSize := max(64, (len(out)-filled)*2)
		randomBytes := make([]byte, batchSize)
		if _, err := rand.Read(randomBytes); err != nil {
			return "", err
		}
		for _, value := range randomBytes {
			if uint64(value) >= limit {
				continue
			}
			index := uint64(value) % n
			if index >= uint64(len(alphabet)) {
				return "", errors.New("random index is outside alphabet")
			}
			out[filled] = alphabet[int(index)] // #nosec G115 -- index is checked against len(alphabet) immediately above
			filled++
			if filled == len(out) {
				break
			}
		}
	}
	return string(out), nil
}
func Evaluate(s string, p Policy) (Report, error) {
	if !utf8.ValidString(s) {
		return Report{}, ErrInvalidUTF8
	}
	r := []rune(s)
	if len(r) > p.MaxInputRunes {
		return Report{}, ErrInputTooLong
	}
	unique := map[rune]bool{}
	groups := map[int]bool{}
	for _, x := range r {
		unique[x] = true
		switch {
		case unicode.IsLower(x) && p.AllowedGroups.Lower:
			groups[0] = true
		case unicode.IsUpper(x) && p.AllowedGroups.Upper:
			groups[1] = true
		case unicode.IsDigit(x) && p.AllowedGroups.Digits:
			groups[2] = true
		case (unicode.IsPunct(x) || unicode.IsSymbol(x)) && p.AllowedGroups.Symbols:
			groups[3] = true
		}
	}
	rep := Report{Length: len(r), UniqueRunes: len(unique), CharacterGroups: len(groups), Findings: []Finding{}, Advice: []string{}}
	score := 0
	if len(r) >= p.MinLength {
		score += 20
	}
	if len(r) >= p.RecommendedLength {
		score += 20
	}
	score += len(groups) * 10
	if len(unique) >= p.MinUniqueRunes {
		score += 20
	}
	if score > 100 {
		score = 100
	}
	normalized := normalize(string(r))
	add := func(key, rule, fragment, advice string, critical bool) {
		pc := p.Patterns[key]
		rep.Findings = append(rep.Findings, Finding{rule, mask(fragment, pc.MaskRunes), advice, pc.Penalty, critical})
		score -= pc.Penalty
	}
	if len(r) < p.MinLength {
		rep.Advice = append(rep.Advice, fmt.Sprintf("Використайте щонайменше %d символів.", p.MinLength))
	}
	if len(r) < p.RecommendedLength {
		rep.Advice = append(rep.Advice, fmt.Sprintf("Для кращої стійкості оберіть %d або більше символів.", p.RecommendedLength))
	}
	if len(unique) < p.MinUniqueRunes {
		rep.Advice = append(rep.Advice, "Збільште кількість різних символів.")
	}
	dict := commonPasswords
	dictionaryInput := normalized
	if p.Patterns["dictionary"].NormalizeLeet {
		dictionaryInput = normalizeLeet(dictionaryInput)
	}
	if fragment, ok := dictionaryFragment(dictionaryInput, dict, p.Patterns["dictionary"].Threshold); ok {
		add("dictionary", "DictionaryMatch", fragment, "Замініть поширений пароль або його фрагмент унікальною комбінацією.", true)
	}
	repeatRunes := r
	if p.Patterns["repeat"].NormalizeLeet {
		repeatRunes = []rune(normalizeLeet(string(r)))
	}
	if block, ok := repeatedBlock(repeatRunes, p.Patterns["repeat"].Threshold); ok {
		add("repeat", "RepeatedBlock", block, "Уникайте повторення символів або коротких блоків.", true)
	}
	sequenceRunes := r
	if p.Patterns["sequence"].NormalizeLeet {
		sequenceRunes = []rune(normalizeLeet(string(r)))
	}
	if seq, ok := sequence(sequenceRunes, p.Patterns["sequence"].Threshold); ok {
		add("sequence", "SequentialChars", seq, "Не використовуйте очевидні зростальні чи спадні послідовності.", false)
	}
	keyboardInput := normalized
	if p.Patterns["keyboard"].NormalizeLeet {
		keyboardInput = normalizeLeet(keyboardInput)
	}
	if walk, ok := keyboardWalk(keyboardInput, p.Patterns["keyboard"].Threshold); ok {
		add("keyboard", "KeyboardWalk", walk, "Уникайте сусідніх клавішних послідовностей QWERTY/ЙЦУКЕН.", false)
	}
	yearDateInput := string(r)
	if p.Patterns["year_date"].NormalizeLeet {
		yearDateInput = normalizeLeet(yearDateInput)
	}
	if fragment, ok := yearOrDate(yearDateInput, p.Patterns["year_date"].Threshold); ok {
		add("year_date", "YearOrDate", fragment, "Не додавайте роки або календарні дати.", false)
	}
	leet := normalizeLeet(normalized)
	for i, nw := range normalizedCommonPasswords {
		w := dict[i]
		if len([]rune(w)) >= p.Patterns["leet"].Threshold && p.Patterns["leet"].NormalizeLeet && strings.Contains(leet, nw) && !strings.Contains(normalized, nw) {
			add("leet", "LeetSubstitution", w, "Заміна літер на цифри чи символи не робить шаблон непередбачуваним.", false)
			break
		}
	}
	if score < 0 {
		score = 0
	}
	rep.Score = score
	rep.Level = levelFor(score, p)
	for _, f := range rep.Findings {
		if f.Critical {
			capLevel := p.CriticalLevel
			if levelRank(rep.Level) > levelRank(capLevel) {
				rep.Level = capLevel
			}
		}
	}
	if len(rep.Findings) > 0 {
		for _, f := range rep.Findings {
			rep.Advice = append(rep.Advice, f.Advice)
		}
	} else {
		rep.Advice = append(rep.Advice, "Контрольовані шаблони не виявлено; це не гарантує захищеність пароля.")
	}
	return rep, nil
}
func normalizeDictionary(words []string) []string {
	normalized := make([]string, len(words))
	for i, word := range words {
		normalized[i] = normalize(word)
	}
	return normalized
}
func dictionaryFragment(input string, words []string, minRunes int) (string, bool) {
	inputRunes := []rune(input)
	var bestStart, bestLength int
	for _, word := range words {
		wordRunes := []rune(normalize(word))
		for inputStart := range inputRunes {
			for wordStart := range wordRunes {
				length := 0
				for inputStart+length < len(inputRunes) && wordStart+length < len(wordRunes) && inputRunes[inputStart+length] == wordRunes[wordStart+length] {
					length++
				}
				if length > bestLength {
					bestStart, bestLength = inputStart, length
				}
			}
		}
	}
	if bestLength < minRunes {
		return "", false
	}
	return string(inputRunes[bestStart : bestStart+bestLength]), true
}
func normalize(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s))
}
func normalizeLeet(s string) string {
	return strings.NewReplacer("@", "a", "4", "a", "0", "o", "3", "e", "1", "i", "!", "i", "$", "s", "5", "s", "7", "t").Replace(s)
}
func mask(s string, n int) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return "•••"
	}
	revealed := min(n, len(runes)-1)
	if revealed <= 0 {
		return strings.Repeat("•", min(3, len(runes)))
	}
	return string(runes[:revealed]) + strings.Repeat("•", min(4, len(runes)-revealed))
}
func repeatedBlock(r []rune, minRun int) (string, bool) {
	for size := 1; size <= 4 && size*minRun <= len(r); size++ {
		for i := 0; i+size*minRun <= len(r); i++ {
			block := string(r[i : i+size])
			count := 1
			for j := i + size; j+size <= len(r) && string(r[j:j+size]) == block; j += size {
				count++
			}
			if count >= minRun {
				return block, true
			}
		}
	}
	return "", false
}
func sequence(r []rune, min int) (string, bool) {
	for i := 0; i+min <= len(r); i++ {
		for _, step := range []rune{1, -1} {
			j := i + 1
			for j < len(r) && unicode.IsLetter(r[j]) == unicode.IsLetter(r[i]) && unicode.IsDigit(r[j]) == unicode.IsDigit(r[i]) && r[j] == r[j-1]+step {
				j++
			}
			if j-i >= min {
				return string(r[i:j]), true
			}
		}
	}
	return "", false
}

var keyboards = []string{"1234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm", "йцукенгшщзхї", "фівапролджє", "ячсмитьбю"}

func keyboardWalk(s string, min int) (string, bool) {
	s = strings.ToLower(s)
	for _, row := range keyboards {
		runes := []rune(row)
		for start := 0; start+min <= len(runes); start++ {
			for end := start + min; end <= len(runes); end++ {
				fragment := string(runes[start:end])
				if strings.Contains(s, fragment) {
					return fragment, true
				}
				reversed := []rune(fragment)
				for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
					reversed[left], reversed[right] = reversed[right], reversed[left]
				}
				if strings.Contains(s, string(reversed)) {
					return string(reversed), true
				}
			}
		}
	}
	return "", false
}
func yearOrDate(s string, threshold int) (string, bool) {
	runes := []rune(s)
	for i := 0; i+4 <= len(runes); i++ {
		candidate := string(runes[i : i+4])
		if threshold <= 4 && (strings.HasPrefix(candidate, "19") || strings.HasPrefix(candidate, "20")) && allDigits(candidate) {
			return candidate, true
		}
	}
	for start := 0; start < len(runes); start++ {
		if !unicode.IsDigit(runes[start]) {
			continue
		}
		end := start
		digits, separators := 0, 0
		separator := rune(0)
		for end < len(runes) && (unicode.IsDigit(runes[end]) || runes[end] == '/' || runes[end] == '-' || runes[end] == '.') {
			if unicode.IsDigit(runes[end]) {
				digits++
			} else if separator == 0 || separator == runes[end] {
				separator = runes[end]
				separators++
			} else {
				break
			}
			end++
		}
		if digits >= threshold && separators >= 2 {
			return string(runes[start:end]), true
		}
	}
	return "", false
}
func allDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
func levelFor(n int, p Policy) string {
	level := "weak"
	for _, l := range []string{"fair", "good", "strong"} {
		if n >= p.LevelThresholds[l] {
			level = l
		}
	}
	return level
}
func levelRank(s string) int {
	switch s {
	case "strong":
		return 3
	case "good":
		return 2
	case "fair":
		return 1
	}
	return 0
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
