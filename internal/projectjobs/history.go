package projectjobs

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const historyRetentionPerKind = 20

var historyKinds = []string{"graph", "map", "regenerate", "migrate"}

var historyRename = os.Rename

type HistoryEntry struct {
	Kind    string    `json:"kind"`
	Commit  string    `json:"commit,omitempty"`
	Summary string    `json:"summary,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
}

type History struct {
	mu       sync.Mutex
	stateDir string
	projects map[string]map[string][]HistoryEntry
	loaded   map[string]bool
}

func NewHistory(stateDir string) *History {
	return &History{
		stateDir: stateDir,
		projects: map[string]map[string][]HistoryEntry{},
		loaded:   map[string]bool{},
	}
}

func (h *History) Record(projectID string, entry HistoryEntry) {
	if h == nil || projectID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureLoadedLocked(projectID)
	if h.projects[projectID] == nil {
		h.projects[projectID] = map[string][]HistoryEntry{}
	}
	kind := entry.Kind
	if kind == "" {
		kind = "other"
	}
	entries := append([]HistoryEntry{entry}, h.projects[projectID][kind]...)
	if len(entries) > historyRetentionPerKind {
		entries = entries[:historyRetentionPerKind]
	}
	h.projects[projectID][kind] = entries
	if err := h.persistLocked(projectID); err != nil {
		logf("history save project=%s error=%v", projectID, err)
	}
}

func (h *History) List(projectID string) map[string][]HistoryEntry {
	if h == nil {
		return emptyHistoryView()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureLoadedLocked(projectID)
	view := emptyHistoryView()
	for kind, entries := range h.projects[projectID] {
		view[kind] = append([]HistoryEntry(nil), entries...)
	}
	return view
}

func emptyHistoryView() map[string][]HistoryEntry {
	view := map[string][]HistoryEntry{}
	for _, kind := range historyKinds {
		view[kind] = []HistoryEntry{}
	}
	return view
}

func (h *History) ensureLoadedLocked(projectID string) {
	if h.loaded[projectID] {
		return
	}
	h.loaded[projectID] = true
	data, err := os.ReadFile(h.filePath(projectID))
	if err != nil {
		return
	}
	var stored map[string][]HistoryEntry
	if err := json.Unmarshal(data, &stored); err != nil {
		logf("history load project=%s error=%v", projectID, err)
		return
	}
	h.projects[projectID] = stored
}

func (h *History) persistLocked(projectID string) error {
	stored := h.projects[projectID]
	for kind, entries := range stored {
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].At.After(entries[j].At) })
		if len(entries) > historyRetentionPerKind {
			entries = entries[:historyRetentionPerKind]
		}
		stored[kind] = entries
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(h.filePath(projectID), data)
}

func (h *History) filePath(projectID string) string {
	dir := h.stateDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "nexus-projectjobs")
	}
	return filepath.Join(dir, "history", safeFileName(projectID)+".json")
}

func safeFileName(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			builder.WriteRune(r)
		default:
			builder.WriteRune('_')
		}
	}
	name := builder.String()
	if len(name) > 80 {
		name = name[:80]
	}
	sum := sha256.Sum256([]byte(value))
	return name + "-" + fmtHash(sum)
}

func fmtHash(sum [32]byte) string {
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 0, 8)
	for _, b := range sum[:4] {
		out = append(out, hexDigits[b>>4], hexDigits[b&0x0f])
	}
	return string(out)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := historyRename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}