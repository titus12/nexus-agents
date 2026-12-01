package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type UserSkillTarget struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Path        string `json:"path"`
	Status      string `json:"status"`
	Managed     bool   `json:"managed"`
	InstalledAt string `json:"installedAt,omitempty"`
}

type UserSkillItem struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	SourcePath  string            `json:"sourcePath"`
	FileCount   int               `json:"fileCount"`
	SourceHash  string            `json:"sourceHash"`
	Targets     []UserSkillTarget `json:"targets"`
}

type UserSkillTargetSpec struct {
	ID    string
	Label string
	Root  string
}

type UserSkillServiceOptions struct {
	SkillsRoot string
	HomeDir    string
	Targets    []UserSkillTargetSpec
}

type UserSkillService struct {
	skillsRoot string
	homeDir    string
	targets    []UserSkillTargetSpec
	mu         sync.Mutex
}

type userSkillState struct {
	Version       int                     `json:"version"`
	Installations []userSkillInstallation `json:"installations,omitempty"`
}

type userSkillInstallation struct {
	SkillID     string `json:"skillId"`
	Target      string `json:"target"`
	SourceHash  string `json:"sourceHash"`
	InstalledAt string `json:"installedAt"`
}

func NewUserSkillService(options UserSkillServiceOptions) *UserSkillService {
	skillsRoot := strings.TrimSpace(options.SkillsRoot)
	if skillsRoot == "" {
		skillsRoot = resolveDataPath("skills")
	}
	homeDir := strings.TrimSpace(options.HomeDir)
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	targets := append([]UserSkillTargetSpec(nil), options.Targets...)
	if len(targets) == 0 {
		targets = []UserSkillTargetSpec{
			{ID: "claude", Label: "Claude Code", Root: filepath.Join(homeDir, ".claude", "skills")},
			{ID: "codex", Label: "Codex", Root: filepath.Join(homeDir, ".codex", "skills")},
		}
	}
	return &UserSkillService{skillsRoot: skillsRoot, homeDir: homeDir, targets: targets}
}

func (s *UserSkillService) Items() ([]UserSkillItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.skillsRoot)
	if os.IsNotExist(err) {
		return []UserSkillItem{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read user skills root: %w", err)
	}
	state, err := s.readState()
	if err != nil {
		return nil, err
	}
	items := make([]UserSkillItem, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		item, err := s.buildItem(entry.Name(), state)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *UserSkillService) Install(id string) (UserSkillItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	source, err := s.readSource(id)
	if os.IsNotExist(err) {
		return UserSkillItem{}, false, nil
	}
	if err != nil {
		return UserSkillItem{}, true, err
	}
	state, err := s.readState()
	if err != nil {
		return UserSkillItem{}, true, err
	}
	installedAt := time.Now().Format(time.RFC3339)
	for _, target := range s.targets {
		destination := filepath.Join(target.Root, id)
		if err := copyUserSkillTree(source.Dir, destination); err != nil {
			return UserSkillItem{}, true, fmt.Errorf("install %s to %s: %w", id, target.ID, err)
		}
		state.set(userSkillInstallation{
			SkillID:     id,
			Target:      target.ID,
			SourceHash:  source.Hash,
			InstalledAt: installedAt,
		})
	}
	if err := s.writeState(state); err != nil {
		return UserSkillItem{}, true, err
	}
	item, err := s.buildItem(id, state)
	if err != nil {
		return UserSkillItem{}, true, err
	}
	return item, true, nil
}

func (s *UserSkillService) Uninstall(id string) (UserSkillItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.readSource(id); os.IsNotExist(err) {
		return UserSkillItem{}, false, nil
	} else if err != nil {
		return UserSkillItem{}, true, err
	}
	state, err := s.readState()
	if err != nil {
		return UserSkillItem{}, true, err
	}
	managed := map[string]bool{}
	for _, record := range state.Installations {
		if record.SkillID == id {
			managed[record.Target] = true
		}
	}
	if len(managed) == 0 {
		return UserSkillItem{}, true, fmt.Errorf("skill %s is not managed by Nexus; install it before uninstalling", id)
	}
	for _, target := range s.targets {
		if !managed[target.ID] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(target.Root, id)); err != nil {
			return UserSkillItem{}, true, fmt.Errorf("uninstall %s from %s: %w", id, target.ID, err)
		}
	}
	state.remove(id)
	if err := s.writeState(state); err != nil {
		return UserSkillItem{}, true, err
	}
	item, err := s.buildItem(id, state)
	if err != nil {
		return UserSkillItem{}, true, err
	}
	return item, true, nil
}

type userSkillSource struct {
	Dir         string
	Hash        string
	FileCount   int
	Name        string
	Description string
}

func (s *UserSkillService) readSource(id string) (userSkillSource, error) {
	if !validUserSkillID(id) {
		return userSkillSource{}, os.ErrNotExist
	}
	dir := filepath.Join(s.skillsRoot, id)
	raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return userSkillSource{}, err
	}
	hash, fileCount, err := hashUserSkillTree(dir)
	if err != nil {
		return userSkillSource{}, err
	}
	description := parseUserSkillDescription(string(raw))
	return userSkillSource{
		Dir:         dir,
		Hash:        hash,
		FileCount:   fileCount,
		Name:        id,
		Description: description,
	}, nil
}

func (s *UserSkillService) buildItem(id string, state userSkillState) (UserSkillItem, error) {
	source, err := s.readSource(id)
	if err != nil {
		return UserSkillItem{}, err
	}
	item := UserSkillItem{
		ID:          id,
		Name:        source.Name,
		Description: source.Description,
		SourcePath:  filepath.ToSlash(source.Dir),
		FileCount:   source.FileCount,
		SourceHash:  source.Hash,
		Targets:     make([]UserSkillTarget, 0, len(s.targets)),
	}
	for _, target := range s.targets {
		destination := filepath.Join(target.Root, id)
		targetHash, exists, err := hashUserSkillTreeIfExists(destination)
		if err != nil {
			return UserSkillItem{}, err
		}
		record, managed := state.record(id, target.ID)
		status := "not_installed"
		if exists {
			switch {
			case targetHash == source.Hash:
				status = "installed"
			case managed && targetHash == record.SourceHash:
				status = "outdated"
			case managed:
				status = "modified"
			default:
				status = "unmanaged"
			}
		}
		targetItem := UserSkillTarget{
			ID:      target.ID,
			Label:   target.Label,
			Path:    filepath.ToSlash(destination),
			Status:  status,
			Managed: managed,
		}
		if managed {
			targetItem.InstalledAt = record.InstalledAt
		}
		item.Targets = append(item.Targets, targetItem)
	}
	return item, nil
}

func (s *UserSkillService) statePath() string {
	return filepath.Join(s.homeDir, ".nexus", "user-skills.json")
}

func (s *UserSkillService) readState() (userSkillState, error) {
	data, err := os.ReadFile(s.statePath())
	if os.IsNotExist(err) {
		return userSkillState{Version: 1}, nil
	}
	if err != nil {
		return userSkillState{}, fmt.Errorf("read user skill state: %w", err)
	}
	var state userSkillState
	if err := json.Unmarshal(stripUTF8BOM(data), &state); err != nil {
		return userSkillState{}, fmt.Errorf("parse user skill state: %w", err)
	}
	if state.Version == 0 {
		state.Version = 1
	}
	return state, nil
}

func (s *UserSkillService) writeState(state userSkillState) error {
	if state.Version == 0 {
		state.Version = 1
	}
	if len(state.Installations) == 0 {
		if err := os.Remove(s.statePath()); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove user skill state: %w", err)
		}
		return nil
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal user skill state: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath()), 0o755); err != nil {
		return fmt.Errorf("create user skill state directory: %w", err)
	}
	if err := os.WriteFile(s.statePath(), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write user skill state: %w", err)
	}
	return nil
}

func (s *userSkillState) record(skillID string, target string) (userSkillInstallation, bool) {
	for _, record := range s.Installations {
		if record.SkillID == skillID && record.Target == target {
			return record, true
		}
	}
	return userSkillInstallation{}, false
}

func (s *userSkillState) set(record userSkillInstallation) {
	for index := range s.Installations {
		if s.Installations[index].SkillID == record.SkillID && s.Installations[index].Target == record.Target {
			s.Installations[index] = record
			return
		}
	}
	s.Installations = append(s.Installations, record)
}

func (s *userSkillState) remove(skillID string) {
	filtered := make([]userSkillInstallation, 0, len(s.Installations))
	for _, record := range s.Installations {
		if record.SkillID != skillID {
			filtered = append(filtered, record)
		}
	}
	s.Installations = filtered
}

func validUserSkillID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !strings.ContainsAny(id, "/\\")
}

func copyUserSkillTree(sourceDir string, destinationDir string) error {
	parent := filepath.Dir(destinationDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp(parent, ".nexus-skill-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)
	if err := copyUserSkillFiles(sourceDir, tempDir); err != nil {
		return err
	}
	if err := os.RemoveAll(destinationDir); err != nil {
		return err
	}
	return os.Rename(tempDir, destinationDir)
}

func copyUserSkillFiles(sourceDir string, destinationDir string) error {
	return filepath.WalkDir(sourceDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if ignoredUserSkillFile(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		destination := filepath.Join(destinationDir, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		return os.WriteFile(destination, data, mode)
	})
}

func hashUserSkillTreeIfExists(root string) (string, bool, error) {
	stat, err := os.Stat(root)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !stat.IsDir() {
		return "", false, fmt.Errorf("user skill path %s is not a directory", root)
	}
	hash, _, err := hashUserSkillTree(root)
	if err != nil {
		return "", false, err
	}
	return hash, true, nil
}

func hashUserSkillTree(root string) (string, int, error) {
	paths := []string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || ignoredUserSkillFile(entry.Name()) || !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, relative := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			return "", 0, err
		}
		digest.Write([]byte(relative))
		digest.Write([]byte{0})
		digest.Write(data)
		digest.Write([]byte{0})
	}
	return hex.EncodeToString(digest.Sum(nil)), len(paths), nil
}

func ignoredUserSkillFile(name string) bool {
	switch name {
	case "__pycache__", ".git", ".DS_Store", "Thumbs.db", "node_modules":
		return true
	}
	return strings.HasSuffix(strings.ToLower(name), ".pyc")
}

func parseUserSkillDescription(content string) string {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.TrimLeft(text, " \t\n")
	if !strings.HasPrefix(text, "---\n") {
		return ""
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return ""
	}
	for _, line := range strings.Split(text[4:4+end], "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != "description" {
			continue
		}
		return strings.TrimSpace(strings.Trim(strings.TrimSpace(value), "\"'"))
	}
	return ""
}
