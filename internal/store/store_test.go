package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func newTestStore(t *testing.T, now time.Time, alive bool) *Store {
	t.Helper()
	s := New(t.TempDir())
	s.now = func() time.Time { return now }
	s.locked = func(string) bool { return alive }
	return s
}

// writePIDFile creates the pid file without holding the lock.
func writePIDFile(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := os.WriteFile(s.path(id, pidFile), []byte("42"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCreateLoadRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	s := newTestStore(t, now, true)

	m := &Meta{Repo: "/r", Branch: "feat", Base: "main", Description: "desc", SessionID: "sid"}
	if err := s.Create(m); err != nil {
		t.Fatal(err)
	}
	writePIDFile(t, s, m.ID)
	got, err := s.Load(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "feat" || got.Base != "main" || got.Description != "desc" ||
		got.SessionID != "sid" || got.Status != StatusRunning || !got.CreatedAt.Equal(now) {
		t.Fatalf("unexpected meta: %+v", got)
	}
}

func TestLoadResolvesDeadWorker(t *testing.T) {
	created := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		elapsed time.Duration
		pid     int // 0 = no pid file
		alive   bool
		want    Status
	}{
		{name: "pid alive", elapsed: time.Hour, pid: 42, alive: true, want: StatusRunning},
		{name: "pid dead", elapsed: time.Hour, pid: 42, alive: false, want: StatusFailed},
		{name: "no pid, within grace", elapsed: 5 * time.Second, want: StatusRunning},
		{name: "no pid, past grace", elapsed: time.Minute, want: StatusFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestStore(t, created, tt.alive)
			m := &Meta{Branch: "b"}
			if err := s.Create(m); err != nil {
				t.Fatal(err)
			}
			if tt.pid != 0 {
				writePIDFile(t, s, m.ID)
			}
			s.now = func() time.Time { return created.Add(tt.elapsed) }

			got, err := s.Load(m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tt.want {
				t.Fatalf("status = %s, want %s", got.Status, tt.want)
			}
			if tt.want == StatusFailed && got.Error == "" {
				t.Fatal("failed review must carry an error")
			}
		})
	}
}

func TestDoneReviewIgnoresDeadWorker(t *testing.T) {
	s := newTestStore(t, time.Now(), false)
	m := &Meta{Branch: "b"}
	if err := s.Create(m); err != nil {
		t.Fatal(err)
	}
	m.Status = StatusDone
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusDone {
		t.Fatalf("status = %s, want done", got.Status)
	}
}

func TestListNewestFirstSkipsBroken(t *testing.T) {
	base := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	s := newTestStore(t, base, true)

	var ids []string
	for i := range 3 {
		s.now = func() time.Time { return base.Add(time.Duration(i) * time.Minute) }
		m := &Meta{Branch: "b", Status: StatusDone}
		if err := s.Create(m); err != nil {
			t.Fatal(err)
		}
		m.Status = StatusDone
		if err := s.Save(m); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	// A directory without meta.json must be skipped.
	if err := os.MkdirAll(filepath.Join(s.Dir, "broken"), 0o700); err != nil {
		t.Fatal(err)
	}

	got, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for i, m := range got {
		if want := ids[len(ids)-1-i]; m.ID != want {
			t.Fatalf("order[%d] = %s, want %s", i, m.ID, want)
		}
	}
}

func TestListMissingDir(t *testing.T) {
	s := New(t.TempDir() + "/nope")
	got, err := s.List()
	if err != nil || got != nil {
		t.Fatalf("got %v, %v; want nil, nil", got, err)
	}
}

func TestChatAppendAndRead(t *testing.T) {
	s := newTestStore(t, time.Now(), true)
	m := &Meta{Branch: "b"}
	if err := s.Create(m); err != nil {
		t.Fatal(err)
	}
	entries := []ChatEntry{
		{Role: RoleUser, Text: "почему?"},
		{Role: RoleAssistant, Text: "потому что\nмногострочно"},
	}
	for _, e := range entries {
		if err := s.AppendChat(m.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Chat(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != entries[0].Text || got[1].Text != entries[1].Text || got[1].Role != RoleAssistant {
		t.Fatalf("unexpected chat: %+v", got)
	}
}

func TestDeleteRejectsBadIDs(t *testing.T) {
	s := New(t.TempDir())
	for _, id := range []string{"", ".", "..", "a/b", `a\b`} {
		if err := s.Delete(id); err == nil {
			t.Errorf("Delete(%q) succeeded, want error", id)
		}
	}
}

func TestLockWorkerRealFlock(t *testing.T) {
	s := New(t.TempDir())
	m := &Meta{Branch: "b"}
	if err := s.Create(m); err != nil {
		t.Fatal(err)
	}
	f, err := s.LockWorker(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LockWorker(m.ID); err == nil {
		t.Fatal("second LockWorker must fail while the first holds the lock")
	}
	if pid, ok := s.WorkerPID(m.ID); !ok || pid != os.Getpid() {
		t.Fatalf("WorkerPID = %d, %v; want %d, true", pid, ok, os.Getpid())
	}
	if got, _ := s.Load(m.ID); got.Status != StatusRunning {
		t.Fatalf("status = %s while locked, want running", got.Status)
	}

	f.Close() // worker "dies"
	if _, ok := s.WorkerPID(m.ID); ok {
		t.Fatal("WorkerPID reports a dead worker")
	}
	if got, _ := s.Load(m.ID); got.Status != StatusFailed {
		t.Fatalf("status = %s after unlock, want failed", got.Status)
	}
}

func TestLegacyReviewKeepsItsAgentAndLanguage(t *testing.T) {
	s := New(t.TempDir())
	dir := filepath.Join(s.Dir, "20261207-122311-98ccca")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := `{"id":"20261207-122311-98ccca","repo":"/r","branch":"b","base":"main","session_id":"s","status":"done","created_at":"2026-12-07T12:23:11Z"}`
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := s.Load("20261207-122311-98ccca")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Agents, []string{"code-reviewer"}) || m.Agent != "" || m.Language != "Russian" {
		t.Fatalf("legacy review: agents=%q language=%q", m.Agents, m.Language)
	}

	// A new review with the built-in agent records its language, so it
	// is not mistaken for a legacy one.
	n := &Meta{Branch: "b", Language: "English"}
	if err := s.Create(n); err != nil {
		t.Fatal(err)
	}
	n.Status = StatusDone
	if err := s.Save(n); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load(n.ID)
	if len(got.Agents) != 0 || got.Language != "English" {
		t.Fatalf("new review changed: agents=%q language=%q", got.Agents, got.Language)
	}
}

func TestSingleAgentReviewReadsAsList(t *testing.T) {
	s := New(t.TempDir())
	dir := filepath.Join(s.Dir, "x")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{"id":"x","repo":"/r","branch":"b","language":"English","agent":"ecc-go-reviewer","engine":"codex","status":"done"}`
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := s.Load("x")
	if err != nil || !slices.Equal(m.Agents, []string{"ecc-go-reviewer"}) || m.Agent != "" {
		t.Fatalf("got %+v, %v", m, err)
	}
}
