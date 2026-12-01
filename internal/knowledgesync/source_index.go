package knowledgesync

import (
	"os"
	"path/filepath"
	"strings"

	"nexus-agents/internal/sourceindex"
)

// DefaultSourceIndexRoot returns the Nexus data directory that holds the
// per-project raw source indexes.
func DefaultSourceIndexRoot() string {
	if value := strings.TrimSpace(os.Getenv("NEXUS_SOURCE_INDEX_DIR")); value != "" {
		return value
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".nexus")
	}
	return filepath.Join(".nexus-agents")
}

// Close releases the per-project raw source index handles.
func (s *Service) Close() error {
	s.sourceIndexMu.Lock()
	defer s.sourceIndexMu.Unlock()
	var firstErr error
	for projectID, index := range s.sourceIndexes {
		if err := index.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(s.sourceIndexes, projectID)
	}
	return firstErr
}

func (s *Service) openSourceIndex(projectID string) (*sourceindex.Index, error) {
	s.sourceIndexMu.Lock()
	defer s.sourceIndexMu.Unlock()
	if s.sourceIndexes == nil {
		s.sourceIndexes = map[string]*sourceindex.Index{}
	}
	if index, ok := s.sourceIndexes[projectID]; ok {
		return index, nil
	}
	index, err := sourceindex.Open(s.sourceIndexDir, projectID)
	if err != nil {
		return nil, err
	}
	s.sourceIndexes[projectID] = index
	return index, nil
}

func sourceIndexOptions(profile Profile) sourceindex.Options {
	return sourceindex.Options{
		MaxFileSizeKB: profile.Scan.Limits.MaxFileSizeKB,
		MaxFiles:      profile.Scan.Limits.MaxFilesPerRun,
	}
}
