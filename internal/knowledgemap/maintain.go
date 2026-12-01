package knowledgemap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nexus-agents/internal/projectjobs"
)

const DefaultMaintainRewrites = 20

type ValidatorFactory func(root, head string) Validator
type GeneratorFactory func(root, head string, existing []Domain) (*Generator, error)

type MaintainStatus struct {
	Head      string
	LastError string
	Repaired  int
	Removed   int
	Stale     int
	Rewritten int
	Skipped   int
}

type StatusSink func(projectID string, status MaintainStatus)

type MaintainDeps struct {
	Validator   ValidatorFactory
	Generator   GeneratorFactory
	Status      StatusSink
	History     *projectjobs.History
	MaxRewrites int
}

func MaintainMapJob(deps MaintainDeps) projectjobs.Job {
	return func(ctx context.Context, project projectjobs.ProjectRef, head string) error {
		entry := projectjobs.HistoryEntry{Kind: "map", Commit: head, At: time.Now()}
		status := MaintainStatus{Head: head}
		fail := func(err error) error {
			entry.OK = false
			entry.Summary = maintainSummary(status)
			entry.Reason = boundedMaintainReason(err.Error())
			status.LastError = entry.Reason
			recordMaintainResult(deps, project.ID, entry, status)
			return err
		}
		if deps.Validator == nil || deps.Generator == nil {
			return fail(fmt.Errorf("map maintenance dependencies are not configured"))
		}
		domains, err := Load(project.Root)
		if err != nil {
			return fail(err)
		}
		validator := deps.Validator(project.Root, head)
		generator, generatorErr := deps.Generator(project.Root, head, domains)

		saved := make([]Domain, 0, len(domains))
		reasons := make([]string, 0, 3)
		for _, domain := range domains {
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			repaired, report, err := validator.Validate(ctx, domain)
			if err != nil {
				return fail(err)
			}
			status.Repaired += report.Repaired
			status.Removed += report.RemovedTargets
			status.Stale += report.Stale
			if err := SaveDomain(project.Root, repaired, domain.Revision); err != nil {
				if errors.Is(err, ErrConflict) {
					status.Skipped++
					continue
				}
				return fail(err)
			}
			if len(repaired.Entries) > 0 {
				saved = append(saved, repaired)
			}
		}

		if generatorErr != nil {
			reasons = append(reasons, "rewrite skipped: "+generatorErr.Error())
			status.LastError = strings.Join(reasons, "; ")
		} else if generator != nil {
			rewritten, deferred, rewriteErr := rewriteStaleEntries(ctx, project.Root, saved, generator, deps.MaxRewrites)
			status.Rewritten += rewritten
			status.Skipped += rewriteErr.skipped
			if deferred > 0 {
				reasons = append(reasons, fmt.Sprintf("deferred %d stale entries to the next commit", deferred))
			}
			if rewriteErr.lastError != "" {
				reasons = append(reasons, rewriteErr.lastError)
			}
			if ctx.Err() != nil {
				return fail(ctx.Err())
			}
		}

		entry.OK = true
		entry.Summary = maintainSummary(status)
		entry.Reason = boundedMaintainReason(strings.Join(reasons, "; "))
		status.LastError = entry.Reason
		recordMaintainResult(deps, project.ID, entry, status)
		return nil
	}
}

type rewriteOutcome struct {
	skipped   int
	lastError string
}

func rewriteStaleEntries(ctx context.Context, root string, domains []Domain, generator *Generator, limit int) (int, int, rewriteOutcome) {
	var outcome rewriteOutcome
	if limit <= 0 {
		limit = DefaultMaintainRewrites
	}
	type staleRef struct {
		domainID string
		entryID  string
	}
	var stale []staleRef
	for _, domain := range domains {
		for _, entry := range domain.Entries {
			if entry.Status == StatusStale {
				stale = append(stale, staleRef{domainID: domain.ID, entryID: entry.ID})
			}
		}
	}
	sort.SliceStable(stale, func(i, j int) bool {
		if stale[i].domainID != stale[j].domainID {
			return stale[i].domainID < stale[j].domainID
		}
		return stale[i].entryID < stale[j].entryID
	})
	deferred := 0
	if len(stale) > limit {
		deferred = len(stale) - limit
		stale = stale[:limit]
	}
	byDomain := map[string][]string{}
	order := make([]string, 0)
	for _, ref := range stale {
		if _, exists := byDomain[ref.domainID]; !exists {
			order = append(order, ref.domainID)
		}
		byDomain[ref.domainID] = append(byDomain[ref.domainID], ref.entryID)
	}
	generator.Existing = domains
	rewritten := 0
	for _, domainID := range order {
		if err := ctx.Err(); err != nil {
			outcome.lastError = "rewrite interrupted: " + err.Error()
			break
		}
		current, err := reloadDomain(root, domainID)
		if err != nil {
			outcome.lastError = fmt.Sprintf("reload %s: %v", domainID, err)
			continue
		}
		updated, err := generator.RewriteEntries(ctx, current, byDomain[domainID])
		if err != nil {
			outcome.lastError = fmt.Sprintf("rewrite %s: %v", domainID, err)
			continue
		}
		if err := SaveDomain(root, updated, current.Revision); err != nil {
			if errors.Is(err, ErrConflict) {
				outcome.skipped++
				outcome.lastError = fmt.Sprintf("skipped %s because the file changed locally", domainID)
				continue
			}
			outcome.lastError = fmt.Sprintf("save %s: %v", domainID, err)
			continue
		}
		rewritten += len(byDomain[domainID])
	}
	return rewritten, deferred, outcome
}

func reloadDomain(root, domainID string) (Domain, error) {
	domains, err := Load(root)
	if err != nil {
		return Domain{}, err
	}
	for _, domain := range domains {
		if domain.ID == domainID {
			return domain, nil
		}
	}
	return Domain{}, fmt.Errorf("domain %s disappeared", domainID)
}

func maintainSummary(status MaintainStatus) string {
	return fmt.Sprintf("repaired=%d removed=%d stale=%d rewritten=%d skipped=%d",
		status.Repaired, status.Removed, status.Stale, status.Rewritten, status.Skipped)
}

func boundedMaintainReason(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 500 {
		return value
	}
	return value[:500] + "..."
}

func recordMaintainResult(deps MaintainDeps, projectID string, entry projectjobs.HistoryEntry, status MaintainStatus) {
	if deps.History != nil {
		deps.History.Record(projectID, entry)
	}
	if deps.Status != nil {
		deps.Status(projectID, status)
	}
}

func savedDomainRevision(root, domainID string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(domainRelativePath(domainID))))
	if err != nil {
		return "", err
	}
	return contentRevision(data), nil
}
