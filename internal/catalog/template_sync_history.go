package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed template_sync_legacy.json
var previousTemplateHistoryJSON []byte

type previousTemplateHistory struct {
	Version         int               `json:"version"`
	SourceCommit    string            `json:"sourceCommit"`
	Files           map[string]string `json:"files"`
	NormalizedFiles map[string]string `json:"normalizedFiles"`
}

func loadPreviousTemplateHistory() (previousTemplateHistory, error) {
	var history previousTemplateHistory
	if err := json.Unmarshal(previousTemplateHistoryJSON, &history); err != nil {
		return previousTemplateHistory{}, fmt.Errorf("decode previous template history: %w", err)
	}
	if history.Version != 1 || len(history.Files) == 0 || len(history.NormalizedFiles) != len(history.Files) {
		return previousTemplateHistory{}, fmt.Errorf("previous template history is invalid")
	}
	for path := range history.Files {
		if _, ok := history.NormalizedFiles[path]; !ok {
			return previousTemplateHistory{}, fmt.Errorf("previous template history is missing normalized hash for %s", path)
		}
	}
	return history, nil
}
