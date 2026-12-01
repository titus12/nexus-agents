package knowledgemap

import (
	"fmt"
	"strings"

	"nexus-agents/internal/sourceindex"
)

const DefaultEntryCap = 8

func Gate(root string, domain Domain, existing []Domain, cap int) error {
	return gateWithOptions(root, domain, existing, cap, sourceindex.Options{})
}

func gateWithOptions(root string, domain Domain, existing []Domain, cap int, options sourceindex.Options) error {
	_ = existing
	if !validDomainID(domain.ID) {
		return fmt.Errorf("invalid map domain id %q", domain.ID)
	}
	if cap <= 0 {
		cap = DefaultEntryCap
	}
	if len(domain.Entries) > cap {
		return fmt.Errorf("domain %s has %d entries; the cap is %d", domain.ID, len(domain.Entries), cap)
	}
	candidates, _, err := sourceindex.ScanFiles(root, options)
	if err != nil {
		return err
	}
	allowed := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		allowed[candidate] = true
	}
	for _, entry := range domain.Entries {
		if strings.TrimSpace(entry.Title) == "" {
			return fmt.Errorf("entry %s has an empty title", entry.ID)
		}
		if len(entry.Targets) == 0 {
			return fmt.Errorf("entry %q has no targets", entry.Title)
		}
		for _, target := range entry.Targets {
			normalized, ok := normalizeMapPath(target.Path)
			if !ok {
				return fmt.Errorf("entry %q has an invalid target path %q", entry.Title, target.Path)
			}
			if !allowed[normalized] {
				return fmt.Errorf("entry %q targets %q outside the candidate file range", entry.Title, target.Path)
			}
			info := readTargetFile(map[string]targetFileInfo{}, root, normalized)
			if !info.exists {
				return fmt.Errorf("entry %q targets a missing file %q", entry.Title, target.Path)
			}
			if symbol := strings.TrimSpace(target.Symbol); symbol != "" && !fileContainsSymbol(info.content, symbol) {
				return fmt.Errorf("entry %q targets %q but symbol %q is not in the file", entry.Title, target.Path, symbol)
			}
		}
	}
	return nil
}
