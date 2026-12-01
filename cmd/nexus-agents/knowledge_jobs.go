package main

import (
	"context"

	"nexus-agents/internal/knowledgemap"
	"nexus-agents/internal/knowledgesync"
	"nexus-agents/internal/projectjobs"
)

func newMapMaintainDeps(history *projectjobs.History) knowledgemap.MaintainDeps {
	return knowledgemap.MaintainDeps{
		Validator: mapValidatorFactory,
		Generator: newMapGenerator,
		History:   history,
	}
}

func mapValidatorFactory(root, head string) knowledgemap.Validator {
	return knowledgemap.Validator{
		Root: root,
		Head: head,
		Changes: func(ctx context.Context, base, target string) ([]knowledgemap.Change, error) {
			changes, err := knowledgesync.DiffCommitted(ctx, nil, root, base, target)
			if err != nil {
				return nil, err
			}
			result := make([]knowledgemap.Change, 0, len(changes))
			for _, change := range changes {
				result = append(result, knowledgemap.Change{From: change.OldPath, To: change.Path})
			}
			return result, nil
		},
		RecentRenames: func(ctx context.Context, target string, limit int) ([]knowledgemap.Change, error) {
			changes, err := knowledgesync.DiffRecentRenames(ctx, nil, root, target, limit)
			if err != nil {
				return nil, err
			}
			result := make([]knowledgemap.Change, 0, len(changes))
			for _, change := range changes {
				result = append(result, knowledgemap.Change{From: change.OldPath, To: change.Path})
			}
			return result, nil
		},
	}
}
func newMaintainMapJob(history *projectjobs.History, sink knowledgemap.StatusSink) projectjobs.Job {
	deps := newMapMaintainDeps(history)
	deps.Status = sink
	return knowledgemap.MaintainMapJob(deps)
}

func projectHasMap(root string) bool {
	domains, err := knowledgemap.Load(root)
	return err == nil && len(domains) > 0
}

func newMapGenerator(root, head string, existing []knowledgemap.Domain) (*knowledgemap.Generator, error) {
	navigator, err := knowledgesync.NewOpenWikiNavigator()
	if err != nil {
		return nil, err
	}
	return &knowledgemap.Generator{Root: root, Navigator: navigator, Head: head, Existing: existing, Language: knowledgesync.MapLanguage(root)}, nil
}
