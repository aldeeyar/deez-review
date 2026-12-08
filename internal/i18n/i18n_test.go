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
	langs := map[string]*Strings{"en": For("en"), "ru": For("ru"), "nl": For("nl")}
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
		for _, v := range verbs[min(1, len(verbs)):] {
			if v != verbs[0] {
				t.Errorf("%s: format verbs differ between languages: %q", f.Name, verbs)
				break
			}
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
	if For("de") != For("en") || For("ru") == For("en") || For("nl") == For("en") || For("nl").ReportLanguage != "Dutch" {
		t.Fatal("For must return ru/nl for ru/nl and English otherwise")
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

func TestPRErrorsTranslated(t *testing.T) {
	nl := For("nl")
	repoErr := fmt.Errorf("create: %w", &runner.PRRepoError{PR: "acme/app", Remote: "git@github.com:acme/other.git"})
	if got := nl.Error(repoErr); !strings.Contains(got, "start deez-review in een clone van acme/app") || !strings.Contains(got, "acme/other") {
		t.Errorf("repo error: %q", got)
	}
	fetchErr := &runner.PRFetchError{Number: 7, Err: errors.New("couldn't find remote ref")}
	if got := For("ru").Error(fetchErr); !strings.Contains(got, "#7") || !strings.Contains(got, "couldn't find remote ref") || !strings.Contains(got, "не удалось") {
		t.Errorf("fetch error: %q", got)
	}
}
