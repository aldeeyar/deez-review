package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingGivesDefault(t *testing.T) {
	cfg, exists, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || exists || cfg != Default() {
		t.Fatalf("got %+v, %v, %v", cfg, exists, err)
	}
	if Default().Language != "en" {
		t.Fatal("default language must be English")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	want := Config{Language: "ru", Agent: "code-reviewer", Model: "sonnet"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists || got != want {
		t.Fatalf("got %+v, %v, %v; want %+v", got, exists, err, want)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Config
		wantErr bool
	}{
		{name: "partial keeps defaults", content: `{"agent":"x"}`, want: Config{Language: "en", Agent: "x"}},
		{name: "trims values", content: `{"language":" ru ","agent":"code-reviewer ","model":" opus"}`, want: Config{Language: "ru", Agent: "code-reviewer", Model: "opus"}},
		{name: "bad language", content: `{"language":"de"}`, wantErr: true},
		{name: "bad json", content: `{`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got, _, err := Load(path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSaveRejectsInvalid(t *testing.T) {
	if err := Save(filepath.Join(t.TempDir(), "c.json"), Config{Language: "xx"}); err == nil {
		t.Fatal("invalid config saved")
	}
}

func TestXDGDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("XDG_DATA_HOME", "/data")
	if d, _ := Dir(); d != "/cfg/deez-review" {
		t.Fatalf("Dir = %q", d)
	}
	if d, _ := DataDir(); d != "/data/deez-review" {
		t.Fatalf("DataDir = %q", d)
	}
	if p, _ := Path(); p != "/cfg/deez-review/config.json" {
		t.Fatalf("Path = %q", p)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/u")
	if d, _ := Dir(); d != "/home/u/.config/deez-review" {
		t.Fatalf("Dir without XDG = %q", d)
	}
	if d, _ := DataDir(); d != "/home/u/.local/share/deez-review" {
		t.Fatalf("DataDir without XDG = %q", d)
	}
}
