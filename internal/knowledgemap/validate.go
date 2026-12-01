package knowledgemap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

type Change struct {
	From string
	To   string
}

type Validator struct {
	Root          string
	Head          string
	Changes       func(ctx context.Context, base, head string) ([]Change, error)
	RecentRenames func(ctx context.Context, head string, limit int) ([]Change, error)
}

type Report struct {
	Checked        int
	Repaired       int
	Stale          int
	RemovedTargets int
	RemovedEntries int
	RenameUnknown  int
}

type targetFileInfo struct {
	content string
	hash    string
	exists  bool
}

type renameResult struct {
	renames map[string]string
	err     error
}

func (v Validator) Validate(ctx context.Context, domain Domain) (Domain, Report, error) {
	var report Report
	if err := ctx.Err(); err != nil {
		return domain, report, err
	}
	head := strings.TrimSpace(v.Head)
	if head == "" {
		head = "HEAD"
	}
	files := map[string]targetFileInfo{}
	renameCache := map[string]renameResult{}
	result := domain
	result.Entries = make([]Entry, 0, len(domain.Entries))

	for _, entry := range domain.Entries {
		report.Checked++
		renames, renameErr := v.renamesFor(ctx, entry.Basis, head, renameCache)
		if renameErr != nil {
			report.RenameUnknown++
		}
		needsStale := strings.TrimSpace(entry.Basis) == ""
		updated := entry
		updated.Targets = make([]Target, 0, len(entry.Targets))
		for _, target := range entry.Targets {
			path := target.Path
			if newPath, ok := renames[path]; ok {
				path = newPath
				target.Path = newPath
				report.Repaired++
			}
			info := readTargetFile(files, v.Root, path)
			if !info.exists {
				report.RemovedTargets++
				continue
			}
			if target.Symbol != "" && !fileContainsSymbol(info.content, target.Symbol) {
				report.RemovedTargets++
				continue
			}
			if target.Hash == "" || target.Hash != info.hash {
				needsStale = true
			}
			updated.Targets = append(updated.Targets, target)
		}
		if len(updated.Targets) == 0 {
			report.RemovedEntries++
			continue
		}
		wasFresh := entry.Status == StatusFresh
		if needsStale || entry.Status != StatusFresh {
			updated.Status = StatusStale
			if wasFresh && needsStale {
				report.Stale++
			}
		} else {
			updated.Status = StatusFresh
		}
		result.Entries = append(result.Entries, updated)
	}
	return result, report, nil
}

func (v Validator) renamesFor(ctx context.Context, basis, head string, cache map[string]renameResult) (map[string]string, error) {
	key := strings.TrimSpace(basis)
	if key == "" {
		key = "recent"
	}
	if cached, ok := cache[key]; ok {
		return cached.renames, cached.err
	}
	var changes []Change
	var err error
	if strings.TrimSpace(basis) == "" && v.RecentRenames != nil {
		changes, err = v.RecentRenames(ctx, head, 200)
	} else if v.Changes != nil {
		changes, err = v.Changes(ctx, strings.TrimSpace(basis), head)
	}
	renames := map[string]string{}
	if err == nil {
		for _, change := range changes {
			if change.To == "" || change.From == "" || change.From == change.To {
				continue
			}
			renames[normalizeChangePath(change.From)] = normalizeChangePath(change.To)
		}
	}
	cache[key] = renameResult{renames: renames, err: err}
	return renames, err
}

func normalizeChangePath(value string) string {
	normalized, ok := normalizeMapPath(value)
	if !ok {
		return strings.TrimSpace(value)
	}
	return normalized
}

func readTargetFile(cache map[string]targetFileInfo, root, relativePath string) targetFileInfo {
	normalized, ok := normalizeMapPath(relativePath)
	if !ok {
		return targetFileInfo{}
	}
	if cached, exists := cache[normalized]; exists {
		return cached
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(normalized)))
	if err != nil {
		cache[normalized] = targetFileInfo{}
		return targetFileInfo{}
	}
	sum := sha256.Sum256(data)
	info := targetFileInfo{content: string(data), hash: hex.EncodeToString(sum[:]), exists: true}
	cache[normalized] = info
	return info
}

func fileContainsSymbol(content, symbol string) bool {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return true
	}
	parts := strings.Split(symbol, ".")
	last := strings.TrimSpace(parts[len(parts)-1])
	if last == "" {
		return true
	}
	for offset := 0; ; {
		index := strings.Index(content[offset:], last)
		if index < 0 {
			return false
		}
		index += offset
		beforeOK := index == 0 || !isIdentifierByte(content[index-1])
		end := index + len(last)
		afterOK := end >= len(content) || !isIdentifierByte(content[end])
		if beforeOK && afterOK {
			return true
		}
		offset = index + 1
	}
}

func isIdentifierByte(value byte) bool {
	return value == '_' ||
		(value >= '0' && value <= '9') ||
		(value >= 'a' && value <= 'z') ||
		(value >= 'A' && value <= 'Z')
}
