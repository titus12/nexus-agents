package knowledgedirectory

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type Project struct {
	ID   string
	Root string
}

type Result struct {
	Title        string   `json:"title"`
	EntryProject string   `json:"projectId"`
	Scope        string   `json:"scope"`
	RelationID   string   `json:"relationId,omitempty"`
	Targets      []Target `json:"targets"`
	score        int
	date         string
}

var filenameDate = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}`)

// Search ranks entries first; each entry supplies a curated order of files.
// The current question can promote a kind of file without losing that order.
func Search(primary string, projects []Project, roots map[string]string, relations []Relation, query string, limit int) []Result {
	intents := requestedKinds(query)
	var matches []Result
	add := func(project, scope, relationID string, entry Entry) {
		searchTerms := append(append([]string(nil), entry.Queries...), entry.SearchText...)
		score := relevance(query, entry.Title, searchTerms)
		if score == 0 {
			return
		}
		targets := make([]Target, 0, len(entry.Targets))
		fit := false
		for _, entryTarget := range entry.Targets {
			target := entryTarget
			if target.Project == "" {
				target.Project = project
			}
			if root := roots[target.Project]; root != "" && FileExists(root, target.Path) {
				targets = append(targets, target)
				fit = fit || intents[target.Kind] > 0
			}
		}
		if len(targets) == 0 {
			return
		}
		if fit {
			score += 45
		}
		if project == primary {
			score += 8
		}
		if scope == "global" && wantsCrossProject(query) {
			score += 80
		} else if scope == "project" {
			score += 12
		}
		sort.SliceStable(targets, func(i, j int) bool { return intents[targets[i].Kind] > intents[targets[j].Kind] })
		matches = append(matches, Result{Title: entry.Title, EntryProject: project, Scope: scope, RelationID: relationID, Targets: targets, score: score, date: targets[0].Date})
	}
	for _, project := range projects {
		walkMarkdown(project.Root, ProjectDirectory, func(relative string, data []byte) {
			entries, err := ParsePage(data)
			if err == nil {
				for _, entry := range entries {
					add(project.ID, "project", "", entry)
				}
			}
		})
		for _, docs := range []string{"Docs", "docs"} {
			for _, category := range []string{"requirement", "implementation"} {
				walkMarkdown(project.Root, docs+"/"+category, func(relative string, data []byte) {
					title, status := documentHeader(data)
					if title == "" {
						return
					}
					kind := category
					if strings.Contains(strings.ToLower(filepath.Base(relative)), "acceptance") || strings.Contains(title, "验收记录") {
						kind = "acceptance"
					}
					filename := strings.TrimSuffix(filepath.Base(relative), filepath.Ext(relative))
					add(project.ID, "document", "", Entry{Title: title, Queries: []string{filename}, Targets: []Target{{
						Kind: kind, Path: relative, Purpose: title, Date: filenameDate.FindString(filename), Status: status,
					}}})
				})
			}
		}
	}
	for _, relation := range relations {
		if relation.From != primary && relation.To != primary {
			continue
		}
		entry := relation.Entry
		entry.Queries = append(append([]string{}, entry.Queries...), relation.Interface)
		add(primary, "global", relation.ID, entry)
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].Scope != matches[j].Scope {
			return matches[i].Scope < matches[j].Scope
		}
		if matches[i].Scope == "document" && matches[i].date != matches[j].date {
			return matches[i].date > matches[j].date
		}
		return matches[i].Title < matches[j].Title
	})
	if limit <= 0 || limit > 10 {
		limit = 5
	}
	return uniqueMatches(matches, limit)
}

func uniqueMatches(matches []Result, limit int) []Result {
	const maxTargets = 16
	results := make([]Result, 0, limit)
	seen := map[string]bool{}
	for _, match := range matches {
		var targets []Target
		for _, target := range match.Targets {
			key := target.Project + "\x00" + strings.ToLower(target.Path) + "\x00" + target.Symbol
			if !seen[key] {
				seen[key] = true
				targets = append(targets, target)
			}
			if len(seen) >= maxTargets {
				break
			}
		}
		if len(targets) > 0 {
			match.Targets = targets
			results = append(results, match)
		}
		if len(results) == limit || len(seen) >= maxTargets {
			break
		}
	}
	return results
}

func walkMarkdown(root, directory string, visit func(string, []byte)) {
	source, err := RepositoryPath(root, directory)
	if err != nil {
		return
	}
	_ = filepath.WalkDir(source, func(name string, file fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if file.IsDir() || !file.Type().IsRegular() || !strings.EqualFold(filepath.Ext(name), ".md") {
			return nil
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return nil
		}
		data, err := readPrefix(name, MaxPageBytes+128)
		if err == nil {
			visit(filepath.ToSlash(relative), data)
		}
		return nil
	})
}

func documentHeader(data []byte) (title, status string) {
	for index, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if text, found := strings.CutPrefix(line, "# "); title == "" && found && shortText(text, 160) {
			title = text
		}
		if index < 20 && status == "" {
			line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
			for _, prefix := range []string{"状态：", "状态:", "Status:"} {
				if text, found := strings.CutPrefix(line, prefix); found {
					text, _, _ = strings.Cut(text, "｜")
					text = strings.TrimSpace(text)
					if shortText(text, 80) {
						status = text
					}
				}
			}
		}
		if title != "" && (index >= 20 || status != "") {
			break
		}
	}
	return title, status
}

func relevance(query, title string, aliases []string) int {
	q := compact(query)
	best := 0
	for index, term := range append([]string{title}, aliases...) {
		t := compact(term)
		if len([]rune(t)) < 2 {
			continue
		}
		var score int
		switch {
		case strings.Contains(q, t):
			score = 120 + min(len([]rune(t)), 36)
		case len([]rune(q)) >= 3 && strings.Contains(t, q):
			score = 95
		default:
			score = max(overlap(q, t), bodyOverlap(q, t))
		}
		if score != 0 && index == 0 {
			score += 5
		}
		best = max(best, score)
	}
	return best
}

func bodyOverlap(query, body string) int {
	q := []rune(query)
	if len(q) < 2 {
		return 0
	}
	matched := map[string]bool{}
	for i := 1; i < len(q); i++ {
		bigram := string(q[i-1 : i+1])
		if strings.Contains(body, bigram) {
			matched[bigram] = true
		}
	}
	if len(matched) < 2 {
		return 0
	}
	return min(110, 30+len(matched)*12)
}

func compact(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

func overlap(query, term string) int {
	runes := []rune(term)
	count := 0
	for i := 1; i < len(runes); i++ {
		if strings.Contains(query, string(runes[i-1:i+1])) {
			count++
		}
	}
	if count < 2 || count*3 < len(runes)-1 {
		return 0
	}
	return 25 + 50*count/max(1, len(runes)-1)
}

func requestedKinds(query string) map[string]int {
	q := strings.ToLower(query)
	ranks := map[string]int{}
	if containsAny(q, "需求", "目标", "requirement") {
		ranks["requirement"] = 5
	}
	if containsAny(q, "实施", "改造方案", "implementation") {
		ranks["implementation"] = 5
	}
	if containsAny(q, "验收", "acceptance") {
		ranks["acceptance"] = 5
	}
	if containsAny(q, "协议", "接口", "contract", "endpoint", "联调") {
		ranks["contract"] = 4
		ranks["source"] = 3
	}
	if containsAny(q, "测试", "验证", "test") {
		ranks["test"] = 2
		if ranks["contract"] == 0 {
			ranks["test"] = 4
		}
	}
	return ranks
}

func wantsCrossProject(query string) bool {
	return containsAny(strings.ToLower(query), "跨项目", "跨端", "服务端", "接口", "联调", "server", "endpoint")
}

func containsAny(value string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(value, term) {
			return true
		}
	}
	return false
}

func ValidationErrors(files map[string][]byte, required bool) []string {
	problems := []string{}
	for relative, data := range files {
		if !strings.HasPrefix(relative, ProjectDirectory+"/") || !strings.HasSuffix(relative, "/index.md") {
			continue
		}
		if _, err := ParsePage(data); err != nil && (required || !errors.Is(err, ErrLegacyPage)) {
			problems = append(problems, relative+": "+err.Error())
		}
	}
	sort.Strings(problems)
	return problems
}
