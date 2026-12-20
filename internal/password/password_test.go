package password

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestGenerateLengthAndGroups(t *testing.T) {
	for _, tc := range []struct {
		n    int
		g    Groups
		want string
	}{{8, Groups{Lower: true}, "abcdefghijklmnopqrstuvwxyz"}, {128, Groups{Digits: true}, "0123456789"}} {
		s, e := Generate(Generation{tc.n, tc.g})
		if e != nil {
			t.Fatal(e)
		}
		if len(s) != tc.n {
			t.Fatalf("length=%d", len(s))
		}
		for _, r := range s {
			if !strings.ContainsRune(tc.want, r) {
				t.Fatalf("unexpected rune %q", r)
			}
		}
	}
}
func TestGeneratorDistribution(t *testing.T) {
	counts := make(map[rune]int)
	const samples = 10000
	for i := 0; i < samples; i++ {
		generated, err := Generate(Generation{Length: 8, Groups: Groups{Lower: true}})
		if err != nil {
			t.Fatal(err)
		}
		for _, character := range generated {
			counts[character]++
		}
	}
	expected := float64(samples*8) / 26
	chiSquare := 0.0
	for _, character := range "abcdefghijklmnopqrstuvwxyz" {
		delta := float64(counts[character]) - expected
		chiSquare += delta * delta / expected
	}
	if chiSquare > 80 {
		t.Fatalf("character distribution chi-square %.2f exceeds 80", chiSquare)
	}
}
func TestGenerationPolicyRejectsDisallowedGroup(t *testing.T) {
	if err := ValidateGeneration(Generation{Length: 16, Groups: Groups{Symbols: true}}, Groups{Lower: true}); err == nil {
		t.Fatal("accepted disallowed symbol group")
	}
}
func TestGenerateRejectsInvalidOptions(t *testing.T) {
	for _, c := range []Generation{{7, Groups{Lower: true}}, {129, Groups{Lower: true}}, {16, Groups{}}} {
		if _, e := Generate(c); e == nil {
			t.Fatalf("accepted invalid options: %+v", c)
		}
	}
}
func TestEvaluationPatternsAndHardCap(t *testing.T) {
	p := DefaultPolicy()
	for _, tc := range []struct{ input, rule string }{{"xxpassword42!", "DictionaryMatch"}, {"aaaaaaA1!", "RepeatedBlock"}, {"abcXYZ!7", "SequentialChars"}, {"qwertyAB12!", "KeyboardWalk"}, {"safeWord2024!", "YearOrDate"}, {"code-12/31/2024!", "YearOrDate"}, {"p@ssw0rd", "LeetSubstitution"}} {
		r, e := Evaluate(tc.input, p)
		if e != nil {
			t.Fatal(e)
		}
		found := false
		for _, f := range r.Findings {
			if f.Rule == tc.rule {
				found = true
				if !strings.Contains(f.MaskedFragment, "•") {
					t.Fatalf("finding fragment is not masked: %q", f.MaskedFragment)
				}
			}
		}
		if !found {
			t.Errorf("%q lacks %s: %+v", tc.input, tc.rule, r.Findings)
		}
		if r.Level != "weak" && tc.rule == "DictionaryMatch" && strings.Contains(tc.input, "password") {
			t.Errorf("critical finding did not cap level: %s", r.Level)
		}
	}
}
func TestUnicodeRunesAndInputLimit(t *testing.T) {
	p := DefaultPolicy()
	r, e := Evaluate("А😀é123", p)
	if e != nil {
		t.Fatal(e)
	}
	if r.Length != 7 {
		t.Fatalf("got %d runes", r.Length)
	}
	if _, e = Evaluate(strings.Repeat("я", 129), p); e != ErrInputTooLong {
		t.Fatalf("got %v", e)
	}
}
func TestDeterminismAndPolicyThreshold(t *testing.T) {
	p := DefaultPolicy()
	a, _ := Evaluate("Very-Unique-Thing!879", p)
	for i := 0; i < 10000; i++ {
		b, _ := Evaluate("Very-Unique-Thing!879", p)
		if !reflect.DeepEqual(a, b) {
			t.Fatal("evaluation changed for same input")
		}
	}
	p.Patterns["repeat"] = PatternPolicy{Threshold: 5, MaskRunes: 2, Penalty: 1}
	r, _ := Evaluate("aaaaaA1!", p)
	for _, f := range r.Findings {
		if f.Rule == "RepeatedBlock" {
			return
		}
	}
	t.Fatal("configured repeat threshold did not affect matching")
}
func TestPatternNormalizationIsConfigurable(t *testing.T) {
	policy := DefaultPolicy()
	policy.Patterns["dictionary"] = PatternPolicy{Threshold: 4, MaskRunes: 2, Penalty: 30, NormalizeLeet: true}
	report, err := Evaluate("p@ssw0rd", policy)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range report.Findings {
		if finding.Rule == "DictionaryMatch" {
			return
		}
	}
	t.Fatal("configured leet normalization did not affect dictionary matching")
}
func TestConfiguredPolicy(t *testing.T) {
	data, err := os.ReadFile("../../config/policy.json")
	if err != nil {
		t.Fatal(err)
	}
	policy := DefaultPolicy()
	if err := json.Unmarshal(data, &policy); err != nil {
		t.Fatal(err)
	}
	if err := policy.Validate(); err != nil {
		t.Fatalf("configured policy is invalid: %v", err)
	}
}
func TestPolicyValidation(t *testing.T) {
	p := DefaultPolicy()
	p.LevelThresholds["strong"] = 101
	if p.Validate() == nil {
		t.Fatal("accepted invalid threshold")
	}
}
func FuzzEvaluate(f *testing.F) {
	for _, s := range []string{"hello", "p@ssw0rd2024", "😀🍎", strings.Repeat("x", 128)} {
		f.Add(s)
	}
	p := DefaultPolicy()
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 512 {
			return
		}
		_, _ = Evaluate(s, p)
	})
}
func BenchmarkEvaluate(b *testing.B) {
	p := DefaultPolicy()
	s := "A-unique-sample-password-42!"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = Evaluate(s, p)
	}
}

func TestEmptyInput(t *testing.T) {
	report, err := Evaluate("", DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if report.Length != 0 || report.Level != "weak" {
		t.Fatalf("unexpected report for empty input: %+v", report)
	}
}
func TestOverlappingPatterns(t *testing.T) {
	report, err := Evaluate("qwerty123!!!", DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) < 3 {
		t.Fatalf("expected overlapping findings, got %+v", report.Findings)
	}
	if report.Level != "weak" {
		t.Fatalf("critical rules did not cap level: %s", report.Level)
	}
}

func TestEvaluationBoundaryAndOracle(t *testing.T) {
	p := DefaultPolicy()
	for _, n := range []int{127, 128, 129} {
		r, e := Evaluate(strings.Repeat("я", n), p)
		if n == 129 {
			if e != ErrInputTooLong {
				t.Fatal("expected limit error")
			}
			continue
		}
		if e != nil || r.Length != n || r.UniqueRunes != 1 || r.Level != "weak" {
			t.Fatalf("boundary %d failed", n)
		}
	}
	if _, e := Evaluate(string([]byte{0xff}), p); e != ErrInvalidUTF8 {
		t.Fatal("invalid UTF-8 accepted")
	}
	r, e := Evaluate("А😀é123", p)
	if e != nil || r.Length != 7 || r.UniqueRunes != 7 || r.CharacterGroups != 4 {
		t.Fatal("Unicode oracle mismatch")
	}
}
