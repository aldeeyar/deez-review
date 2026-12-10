// Package store keeps reviews on disk: one directory per review with
// meta.json, report.md, chat.jsonl and the worker's pid file.
package store

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Status of a review.
type Status string

const (
	StatusRunning Status = "running"
	StatusDone    Status = "done"
	StatusFailed  Status = "failed"
)

// startGrace is how long a running review may go without a pid file
// before it is considered dead (the worker writes it right after start).
const startGrace = 30 * time.Second

const (
	metaFile     = "meta.json"
	reportFile   = "report.md"
	chatFile     = "chat.jsonl"
	findingsFile = "findings.json"
	pidFile      = "pid"
	logFile      = "worker.log"
)

// ErrNotFound is returned when a review does not exist.
var ErrNotFound = errors.New("review not found")

// Meta describes one review.
type Meta struct {
	ID          string    `json:"id"`
	Repo        string    `json:"repo"`
	Branch      string    `json:"branch"`
	Base        string    `json:"base"`
	Description string    `json:"description,omitempty"`
	PR          string    `json:"pr,omitempty"`       // pull request link, if reviewed by one; Branch is then "pr/<n>"
	PRTitle     string    `json:"pr_title,omitempty"` // from gh, when available
	PRText      bool      `json:"pr_text,omitempty"`  // Description is the PR's title and body (its author's words)
	Model       string    `json:"model,omitempty"`    // "" = the agent's own model
	Language    string    `json:"language,omitempty"` // report language name, e.g. "English"
	Agent       string    `json:"agent,omitempty"`    // before several agents; read into Agents
	Agents      []string  `json:"agents,omitempty"`   // none = the built-in reviewer
	Auto        bool      `json:"auto,omitempty"`     // Agents were picked from the changed files
	Cloned      bool      `json:"cloned,omitempty"`   // Repo is deez-review's own clone of a PR's repository: untrusted
	Strategy    string    `json:"strategy,omitempty"` // with several agents: "merge" or "parallel"
	Engine      string    `json:"engine,omitempty"`   // "claude" or "codex"; "" = claude
	SessionID   string    `json:"session_id"`
	Status      Status    `json:"status"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	FinishedAt  time.Time `json:"finished_at,omitzero"`
}

// Role of a chat entry.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleError     Role = "error"
)

// ChatEntry is one message of the follow-up chat.
type ChatEntry struct {
	Role Role      `json:"role"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Store is a directory of reviews.
type Store struct {
	Dir string

	// now and locked are replaceable in tests.
	now    func() time.Time
	locked func(path string) bool
}

// New returns a store rooted at dir.
func New(dir string) *Store {
	return &Store{Dir: dir, now: time.Now, locked: lockHeld}
}

// DefaultDir is $XDG_DATA_HOME/review or ~/.local/share/review.
func DefaultDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "review"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "review"), nil
}

func (s *Store) path(id string, file string) string {
	return filepath.Join(s.Dir, id, file)
}

// LogPath is where the background worker writes its stdout/stderr.
func (s *Store) LogPath(id string) string { return s.path(id, logFile) }

// Create assigns an ID, CreatedAt and running status to m and saves it.
func (s *Store) Create(m *Meta) error {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return fmt.Errorf("random id: %w", err)
	}
	m.CreatedAt = s.now()
	m.ID = m.CreatedAt.Format("20060102-150405") + "-" + hex.EncodeToString(suffix)
	m.Status = StatusRunning
	if err := os.MkdirAll(filepath.Join(s.Dir, m.ID), 0o700); err != nil {
		return fmt.Errorf("create review dir: %w", err)
	}
	return s.Save(m)
}

// Save writes meta.json atomically.
func (s *Store) Save(m *Meta) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}
	return writeAtomic(s.path(m.ID, metaFile), b)
}

// Load reads a review and resolves a dead "running" review to failed.
func (s *Store) Load(id string) (*Meta, error) {
	mp, err := s.read(id)
	if err != nil {
		return nil, err
	}
	m := *mp
	if m.Status == StatusRunning && !s.workerAlive(&m) {
		// The worker may have saved its result and exited between our read
		// and the liveness check: re-read before declaring it failed.
		if fresh, err := s.read(id); err == nil && fresh.Status != StatusRunning {
			return fresh, nil
		}
		m.Status = StatusFailed
		m.Error = "the review process exited without a result (see " + s.LogPath(id) + ")"
		m.FinishedAt = s.now()
		if err := s.Save(&m); err != nil {
			return nil, err
		}
	}
	return &m, nil
}

func (s *Store) read(id string) (*Meta, error) {
	b, err := os.ReadFile(s.path(id, metaFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read meta: %w", err)
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("parse meta %s: %w", id, err)
	}
	m.fillLegacy()
	return &m, nil
}

// Reviews written before deez-review had a config (the old `review`
// tool) always used the code-reviewer agent and Russian reports, and
// stored neither. Every newer review records its language.
const (
	legacyAgent    = "code-reviewer"
	legacyLanguage = "Russian"
)

func (m *Meta) fillLegacy() {
	if m.Language == "" {
		m.Language = legacyLanguage
		if m.Agent == "" && len(m.Agents) == 0 {
			m.Agent = legacyAgent
		}
	}
	if m.Agent != "" && len(m.Agents) == 0 {
		m.Agents = []string{m.Agent}
	}
	m.Agent = ""
}

// List returns all readable reviews, newest first.
func (s *Store) List() ([]*Meta, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read store: %w", err)
	}
	var out []*Meta
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := s.Load(e.Name())
		if err != nil {
			continue // skip broken or half-created entries
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Delete removes a review.
func (s *Store) Delete(id string) error {
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return fmt.Errorf("bad review id %q", id)
	}
	return os.RemoveAll(filepath.Join(s.Dir, id))
}

// LockWorker marks the calling process as the review's worker: it takes an
// exclusive flock on the pid file and writes its pid there. The lock lives
// as long as the returned file stays open (normally the whole process), and
// the OS drops it when the process dies, so liveness checks cannot be fooled
// by zombies or reused pids.
func (s *Store) LockWorker(id string) (*os.File, error) {
	f, err := os.OpenFile(s.path(id, pidFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open pid file: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("review %s is already running", id)
	}
	if err := f.Truncate(0); err != nil {
		f.Close()
		return nil, fmt.Errorf("truncate pid file: %w", err)
	}
	if _, err := f.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0); err != nil {
		f.Close()
		return nil, fmt.Errorf("write pid file: %w", err)
	}
	return f, nil
}

// WorkerPID returns the pid of a review's worker if it is still running.
func (s *Store) WorkerPID(id string) (int, bool) {
	path := s.path(id, pidFile)
	if !s.locked(path) {
		return 0, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid, err == nil && pid > 0
}

// Report returns the review text, or "" if there is none yet.
func (s *Store) Report(id string) (string, error) {
	b, err := os.ReadFile(s.path(id, reportFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

// WriteReport saves the review text.
func (s *Store) WriteReport(id, text string) error {
	return writeAtomic(s.path(id, reportFile), []byte(text))
}

// Finding is one change a review asks for.
type Finding struct {
	Severity string `json:"severity"` // critical, major, minor or nit
	Title    string `json:"title"`
	File     string `json:"file,omitempty"` // relative to the repository
	Line     int    `json:"line,omitempty"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix"`
	// AgentRuns counts the agents started to fix it.
	AgentRuns int `json:"agent_runs,omitempty"`
}

// Findings returns the review's findings and whether they were saved.
func (s *Store) Findings(id string) ([]Finding, bool, error) {
	b, err := os.ReadFile(s.path(id, findingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var out []Finding
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, false, fmt.Errorf("read findings: %w", err)
	}
	return out, true, nil
}

// WriteFindings saves the review's findings.
func (s *Store) WriteFindings(id string, f []Finding) error {
	if f == nil {
		f = []Finding{}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.path(id, findingsFile), b)
}

// AppendChat adds an entry to the chat log.
func (s *Store) AppendChat(id string, e ChatEntry) error {
	if e.At.IsZero() {
		e.At = s.now()
	}
	b, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal chat: %w", err)
	}
	f, err := os.OpenFile(s.path(id, chatFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open chat: %w", err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return fmt.Errorf("write chat: %w", err)
	}
	return f.Close()
}

// Chat returns the chat log in order; unreadable lines are skipped.
func (s *Store) Chat(id string) ([]ChatEntry, error) {
	f, err := os.Open(s.path(id, chatFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open chat: %w", err)
	}
	defer f.Close()
	var out []ChatEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var e ChatEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

func (s *Store) workerAlive(m *Meta) bool {
	path := s.path(m.ID, pidFile)
	if _, err := os.Stat(path); err != nil {
		// Worker may not have started yet.
		return s.now().Sub(m.CreatedAt) < startGrace
	}
	return s.locked(path)
}

// lockHeld reports whether some process holds the flock on path.
func lockHeld(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false
	}
	return errors.Is(err, syscall.EWOULDBLOCK)
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("temp file: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("rename %s: %w", path, err)
	}
	return nil
}
