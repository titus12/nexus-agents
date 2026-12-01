package projectjobs

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	stateDir := t.TempDir()
	history := NewHistory(stateDir)
	kinds := []string{"graph", "map", "regenerate", "migrate"}
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for kindIndex, kind := range kinds {
		for i := 0; i < 25; i++ {
			ok := i%2 == 0
			entry := HistoryEntry{
				Kind:    kind,
				Commit:  fmt.Sprintf("%s-c%d", kind, i),
				Summary: fmt.Sprintf("summary %d", i),
				At:      base.Add(time.Duration(kindIndex*100+i) * time.Minute),
				OK:      ok,
			}
			if !ok {
				entry.Reason = fmt.Sprintf("failure %d", i)
			}
			history.Record("p1", entry)
		}
	}

	loaded := NewHistory(stateDir)
	for _, kind := range kinds {
		entries := loaded.List("p1")[kind]
		if len(entries) != 20 {
			t.Fatalf("%s entries = %d, want 20", kind, len(entries))
		}
		for i := 0; i < 19; i++ {
			if !entries[i].At.After(entries[i+1].At) {
				t.Fatalf("%s entries not newest-first at %d: %v", kind, i, entries[i].At)
			}
		}
		if entries[0].Commit != kind+"-c24" {
			t.Fatalf("%s newest commit = %q", kind, entries[0].Commit)
		}
		if entries[19].Commit != kind+"-c5" {
			t.Fatalf("%s oldest retained commit = %q", kind, entries[19].Commit)
		}
		if entries[1].OK || entries[1].Reason == "" {
			t.Fatalf("%s failed entry lost its reason: %#v", kind, entries[1])
		}
	}

	// An interrupted write must leave the previous file readable.
	history.Record("p1", HistoryEntry{Kind: "graph", Commit: "before-interrupt", At: base.Add(48 * time.Hour), OK: true})
	originalRename := historyRename
	historyRename = func(oldPath, newPath string) error {
		historyRename = originalRename
		return fmt.Errorf("injected rename failure")
	}
	defer func() { historyRename = originalRename }()
	history.Record("p1", HistoryEntry{Kind: "graph", Commit: "interrupted", At: base.Add(49 * time.Hour), OK: true})
	historyRename = originalRename

	reloaded := NewHistory(stateDir)
	entries := reloaded.List("p1")["graph"]
	if len(entries) == 0 || entries[0].Commit != "before-interrupt" {
		t.Fatalf("history file was damaged by an interrupted write: %#v", entries)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "history")); err != nil {
		t.Fatalf("history directory missing: %v", err)
	}
}