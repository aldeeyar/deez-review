package i18n

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/runner"
)

// Every string must be translated, and format strings must take the same
// verbs in both languages.
func TestAllStringsPresent(t *testing.T) {
	langs := map[string]*Strings{"en": For("en"), "ru": For("ru")}
	typ := reflect.TypeOf(Strings{})
	for i := range typ.NumField() {
		f := typ.Field(i)
		var verbs []string
		for name, s := range langs {
			v := reflect.ValueOf(*s).Field(i)
			switch v.Kind() {
			case reflect.String:
				if v.String() == "" {
					t.Errorf("%s.%s is empty", name, f.Name)
				}
				if strings.HasSuffix(f.Name, "F") {
					verbs = append(verbs, verbsOf(v.String()))
				}
			case reflect.Slice:
				if v.Len() == 0 {
					t.Errorf("%s.%s is empty", name, f.Name)
				}
			}
		}
		if len(verbs) == 2 && verbs[0] != verbs[1] {
			t.Errorf("%s: format verbs differ between languages: %q vs %q", f.Name, verbs[0], verbs[1])
		}
	}
}

func verbsOf(s string) string {
	var out []string
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '%' {
			out = append(out, s[i:i+2])
			i++
		}
	}
	return strings.Join(out, "")
}

func TestForFallsBackToEnglish(t *testing.T) {
	if For("de") != For("en") || For("ru") == For("en") {
		t.Fatal("For must return ru for ru and English otherwise")
	}
}

func TestError(t *testing.T) {
	ru := For("ru")
	tests := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{runner.ErrNoBranch, ru.ErrNoBranch},
		{fmt.Errorf("wrapped: %w", runner.ErrNotDone), ru.ErrNotDone},
		{runner.ErrEmptyQuestion, ru.ErrEmptyQuestion},
		{&gitx.BranchNotFoundError{Name: "x"}, fmt.Sprintf(ru.ErrBranchMissingF, "x")},
		{errors.New("other"), "other"},
	}
	for _, tt := range tests {
		if got := ru.Error(tt.err); got != tt.want {
			t.Errorf("Error(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestIsYes(t *testing.T) {
	if !For("ru").IsYes("д") || !For("ru").IsYes("y") || For("en").IsYes("д") || For("en").IsYes("n") {
		t.Fatal("IsYes mismatch")
	}
}
