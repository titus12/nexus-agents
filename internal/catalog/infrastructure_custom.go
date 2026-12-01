package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	customInstallTimeout = 10 * time.Minute
	customProbeTimeout   = 30 * time.Second

	installMethodTemplate = "template"
	installMethodAgent    = "agent"

	maxRecordedCommands = 50
	maxRecordedCommand  = 500
)

// InfrastructureGitHubResolver verifies a GitHub repository without executing anything.
type InfrastructureGitHubResolver interface {
	Resolve(ctx context.Context, rawURL string) (InfrastructureResolution, error)
}

// InfrastructureContextRunner is implemented by runners that honour cancellation and deadlines.
type InfrastructureContextRunner interface {
	RunContext(ctx context.Context, name string, args ...string) (string, error)
}

type customInfrastructureRecord struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	GitHubURL   string   `json:"githubUrl"`
	FullName    string   `json:"fullName"`
	RepoID      int64    `json:"repoId"`
	Description string   `json:"description,omitempty"`
	Method      string   `json:"method"`
	Ecosystem   string   `json:"ecosystem,omitempty"`
	Package     string   `json:"package,omitempty"`
	Installer   string   `json:"installer,omitempty"`
	Executable  string   `json:"executable"`
	Version     string   `json:"version,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	Commands    []string `json:"commands,omitempty"`
	LogPath     string   `json:"logPath,omitempty"`
	InstalledAt string   `json:"installedAt"`
}

// AgentInstallRecord is what a finished LLM agent install hands over for registration.
type AgentInstallRecord struct {
	GitHubURL   string
	FullName    string
	RepoID      int64
	Description string
	Executable  string
	Summary     string
	Commands    []string
	LogPath     string
}

type infrastructureRegistryFile struct {
	Version           int                          `json:"version"`
	OptionalInstalled []string                     `json:"optionalInstalled,omitempty"`
	Custom            []customInfrastructureRecord `json:"custom,omitempty"`
}

// ---- registry persistence ----------------------------------------------------

func (s *InfrastructureService) loadRegistry() {
	data, err := os.ReadFile(s.registryPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[infrastructure] read registry %s: %v", s.registryPath, err)
		}
		return
	}
	var file infrastructureRegistryFile
	if err := json.Unmarshal(data, &file); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", s.registryPath, time.Now().Unix())
		log.Printf("[infrastructure] registry %s is not valid JSON (%v); moving it to %s", s.registryPath, err, backup)
		_ = os.Rename(s.registryPath, backup)
		return
	}
	s.mu.Lock()
	for _, id := range file.OptionalInstalled {
		s.installedOptional[id] = true
	}
	s.mu.Unlock()
	s.customMu.Lock()
	for _, record := range file.Custom {
		if record.ID != "" {
			s.custom[record.ID] = record
		}
	}
	s.customMu.Unlock()
}

func (s *InfrastructureService) saveRegistry() {
	if err := s.saveRegistryErr(); err != nil {
		log.Printf("[infrastructure] save registry %s: %v", s.registryPath, err)
	}
}

func (s *InfrastructureService) saveRegistryErr() error {
	s.mu.Lock()
	optional := make([]string, 0, len(s.installedOptional))
	for id, installed := range s.installedOptional {
		if installed {
			optional = append(optional, id)
		}
	}
	s.mu.Unlock()
	sort.Strings(optional)

	s.customMu.Lock()
	defer s.customMu.Unlock()
	records := make([]customInfrastructureRecord, 0, len(s.custom))
	for _, record := range s.custom {
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })

	data, err := json.MarshalIndent(infrastructureRegistryFile{Version: 1, OptionalInstalled: optional, Custom: records}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.registryPath), 0o755); err != nil {
		return err
	}
	temp := s.registryPath + ".tmp"
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temp, s.registryPath); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// ---- lookup ------------------------------------------------------------------

func (s *InfrastructureService) customRecord(id string) (customInfrastructureRecord, bool) {
	s.customMu.Lock()
	defer s.customMu.Unlock()
	record, ok := s.custom[id]
	return record, ok
}

func (s *InfrastructureService) definition(id string) (InfrastructureItem, bool) {
	if item, ok := infrastructureDefinition(id); ok {
		return item, true
	}
	if record, ok := s.customRecord(id); ok {
		return record.item(), true
	}
	return InfrastructureItem{}, false
}

func (s *InfrastructureService) customItems() []InfrastructureItem {
	s.customMu.Lock()
	records := make([]customInfrastructureRecord, 0, len(s.custom))
	for _, record := range s.custom {
		records = append(records, record)
	}
	s.customMu.Unlock()
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	items := make([]InfrastructureItem, 0, len(records))
	for _, record := range records {
		items = append(items, s.withLocalStatus(record.item()))
	}
	return items
}

func (record customInfrastructureRecord) item() InfrastructureItem {
	install := strings.Join(installerCommand(record.Installer, "install", record.Package), " ")
	commands := []string{record.Executable + " --version"}
	if record.Method == installMethodAgent {
		install = "LLM 自主安装（命令记录见日志）"
	}
	summary := record.Summary
	if summary == "" {
		summary = record.Description
	}
	if len(summary) > 160 {
		summary = summary[:160]
	}
	return InfrastructureItem{
		ID:             record.ID,
		Name:           record.Name,
		Kind:           "custom",
		Status:         "unknown",
		Summary:        summary,
		Description:    record.Description,
		GitHubURL:      record.GitHubURL,
		InstallCommand: install,
		CommonCommands: commands,
		Source:         "custom",
		Installable:    record.Method == installMethodTemplate,
		Executable:     record.Executable,
		Version:        record.Version,
		Output:         record.methodNote(),
	}
}

func (record customInfrastructureRecord) methodNote() string {
	if record.Method == installMethodAgent {
		note := "由 LLM 自主安装。"
		if record.LogPath != "" {
			note += "日志：" + record.LogPath
		}
		return note
	}
	return ""
}

// ---- resolve / install ---------------------------------------------------------

// Resolve verifies a GitHub address and reports whether it is already registered.
func (s *InfrastructureService) Resolve(ctx context.Context, rawURL string) (InfrastructureResolution, error) {
	resolution, err := s.resolver.Resolve(ctx, rawURL)
	if err != nil {
		return InfrastructureResolution{}, err
	}
	s.customMu.Lock()
	for _, record := range s.custom {
		if record.RepoID == resolution.RepoID && resolution.RepoID != 0 {
			resolution.ExistingID = record.ID
		}
	}
	s.customMu.Unlock()
	return resolution, nil
}

// InstallFromGitHub installs a verified repository through a fixed command template. The
// command is rebuilt here from the ecosystem and the validated package name; nothing the
// client or the resolution carries is ever executed.
func (s *InfrastructureService) InstallFromGitHub(ctx context.Context, rawURL string) (InfrastructureItem, error) {
	resolution, err := s.resolver.Resolve(ctx, rawURL)
	if err != nil {
		return InfrastructureItem{}, err
	}
	if !resolution.Verified || !resolution.Installable {
		reason := strings.TrimSpace(resolution.Reason)
		if reason == "" {
			reason = "无法验证该仓库对应的安装包"
		}
		return InfrastructureItem{}, errors.New(reason)
	}
	if err := validateInstallTarget(resolution.Ecosystem, resolution.Package, resolution.Executable); err != nil {
		return InfrastructureItem{}, err
	}

	installer, err := s.pickInstaller(ctx, resolution.Ecosystem)
	if err != nil {
		return InfrastructureItem{}, err
	}
	command := installerCommand(installer, "install", resolution.Package)
	record := customInfrastructureRecord{
		Name:        resolution.SuggestedName,
		GitHubURL:   resolution.GitHubURL,
		FullName:    resolution.FullName,
		RepoID:      resolution.RepoID,
		Description: resolution.Description,
		Method:      installMethodTemplate,
		Ecosystem:   resolution.Ecosystem,
		Package:     resolution.Package,
		Installer:   installer,
		Executable:  resolution.Executable,
		Version:     resolution.Version,
		InstalledAt: nowStamp(),
	}
	s.customMu.Lock()
	record.ID = s.allocateCustomID(resolution)
	s.customMu.Unlock()
	pending := record.item()
	pending.Name = record.Name

	installCtx, cancel := context.WithTimeout(ctx, customInstallTimeout)
	defer cancel()
	output, err := s.runContext(installCtx, command[0], command[1:]...)
	if err != nil {
		pending.Status = "unhealthy"
		pending.Output = strings.TrimSpace(output + "\n" + err.Error())
		return pending, nil
	}

	if located := s.locateExecutable(ctx, installer, record.Executable); located != "" {
		record.Executable = located
	}
	s.customMu.Lock()
	s.custom[record.ID] = record
	s.customMu.Unlock()

	item := s.withLocalStatus(record.item())
	item.Output = strings.TrimSpace(output + "\n" + item.Output)
	if err := s.saveRegistryErr(); err != nil {
		item.Output += "\n警告：安装已完成，但无法保存基建登记，重启后可能需要重新添加：" + err.Error()
	}
	return item, nil
}

func validateInstallTarget(ecosystem, pkg, executable string) error {
	switch ecosystem {
	case ecosystemPyPI:
		if !pypiNamePattern.MatchString(pkg) {
			return fmt.Errorf("包名 %q 不合法", pkg)
		}
	case ecosystemNPM:
		if !npmNamePattern.MatchString(pkg) {
			return fmt.Errorf("包名 %q 不合法", pkg)
		}
	default:
		return fmt.Errorf("不支持的包来源 %q", ecosystem)
	}
	if !executablePattern.MatchString(executable) {
		return fmt.Errorf("可执行入口 %q 不合法", executable)
	}
	return nil
}

// allocateCustomID reuses the id of an existing entry for the same repository and otherwise
// avoids built-in, optional and other custom ids. Callers hold customMu.
func (s *InfrastructureService) allocateCustomID(resolution InfrastructureResolution) string {
	for _, record := range s.custom {
		if record.RepoID == resolution.RepoID && resolution.RepoID != 0 {
			return record.ID
		}
	}
	base := resolution.SuggestedID
	if base == "" {
		base = "custom"
	}
	taken := func(id string) bool {
		if reservedInfrastructureIDs[id] {
			return true
		}
		if _, ok := infrastructureDefinition(id); ok {
			return true
		}
		_, ok := s.custom[id]
		return ok
	}
	if !taken(base) {
		return base
	}
	owner := strings.SplitN(resolution.FullName, "/", 2)[0]
	candidate := slugifyInfrastructureID(owner + "-" + base)
	if candidate == "" {
		candidate = base + "-custom"
	}
	unique := candidate
	for index := 2; taken(unique); index++ {
		unique = fmt.Sprintf("%s-%d", candidate, index)
	}
	return unique
}

func (s *InfrastructureService) pickInstaller(ctx context.Context, ecosystem string) (string, error) {
	probe := func(name string) bool {
		probeCtx, cancel := context.WithTimeout(ctx, customProbeTimeout)
		defer cancel()
		_, err := s.runContext(probeCtx, name, "--version")
		return err == nil
	}
	switch ecosystem {
	case ecosystemPyPI:
		if probe("uv") {
			return "uv", nil
		}
		if probe("pipx") {
			return "pipx", nil
		}
		return "", errors.New("安装 Python 工具需要先在本机安装 uv 或 pipx（推荐 uv）")
	case ecosystemNPM:
		if probe("npm") {
			return "npm", nil
		}
		return "", errors.New("安装 npm 包需要先在本机安装 Node.js 和 npm")
	}
	return "", fmt.Errorf("不支持的包来源 %q", ecosystem)
}

// installerCommand builds the only commands Nexus ever runs for a registered package.
func installerCommand(installer, action, pkg string) []string {
	switch installer {
	case "uv":
		if action == "update" {
			return []string{"uv", "tool", "upgrade", pkg}
		}
		return []string{"uv", "tool", "install", pkg}
	case "pipx":
		if action == "update" {
			return []string{"pipx", "upgrade", pkg}
		}
		return []string{"pipx", "install", pkg}
	case "npm":
		if action == "update" {
			return []string{"npm", "update", "-g", pkg}
		}
		return []string{"npm", "install", "-g", pkg}
	}
	return []string{"(unsupported installer)"}
}

// locateExecutable returns the command to use for health checks: the bare name when it is on
// PATH, otherwise an absolute path inside the installer's bin directory, or "" when not found.
func (s *InfrastructureService) locateExecutable(ctx context.Context, installer, executable string) string {
	if _, ok := s.probeExecutable(ctx, executable); ok {
		return executable
	}
	for _, dir := range s.installerBinDirs(ctx, installer) {
		for _, suffix := range []string{"", ".exe", ".cmd"} {
			candidate := filepath.Join(dir, executable+suffix)
			if _, ok := s.probeExecutable(ctx, candidate); ok {
				return candidate
			}
		}
	}
	return ""
}

func (s *InfrastructureService) installerBinDirs(ctx context.Context, installer string) []string {
	ask := func(name string, args ...string) string {
		probeCtx, cancel := context.WithTimeout(ctx, customProbeTimeout)
		defer cancel()
		output, err := s.runContext(probeCtx, name, args...)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(output)
	}
	var dirs []string
	switch installer {
	case "uv":
		dirs = append(dirs, ask("uv", "tool", "dir", "--bin"))
	case "pipx":
		dirs = append(dirs, ask("pipx", "environment", "--value", "PIPX_BIN_DIR"))
	case "npm":
		if prefix := ask("npm", "prefix", "-g"); prefix != "" {
			if runtime.GOOS == "windows" {
				dirs = append(dirs, prefix)
			} else {
				dirs = append(dirs, filepath.Join(prefix, "bin"))
			}
		}
	}
	cleaned := dirs[:0]
	for _, dir := range dirs {
		if dir = strings.TrimSpace(strings.SplitN(dir, "\n", 2)[0]); dir != "" {
			cleaned = append(cleaned, dir)
		}
	}
	return cleaned
}

func (s *InfrastructureService) probeExecutable(ctx context.Context, executable string) (string, bool) {
	for _, arg := range []string{"--version", "--help"} {
		probeCtx, cancel := context.WithTimeout(ctx, customProbeTimeout)
		output, err := s.runContext(probeCtx, executable, arg)
		cancel()
		if err == nil {
			return output, true
		}
	}
	return "", false
}

func (s *InfrastructureService) runContext(ctx context.Context, name string, args ...string) (string, error) {
	if runner, ok := s.runner.(InfrastructureContextRunner); ok {
		return runner.RunContext(ctx, name, args...)
	}
	return s.runner.Run(name, args...)
}

// ---- re-install / update --------------------------------------------------------

func (s *InfrastructureService) reinstallCustom(record customInfrastructureRecord) (InfrastructureItem, bool, error) {
	return s.runCustomAction(record, "install")
}

func (s *InfrastructureService) updateCustom(record customInfrastructureRecord) (InfrastructureItem, bool, error) {
	return s.runCustomAction(record, "update")
}

func (s *InfrastructureService) runCustomAction(record customInfrastructureRecord, action string) (InfrastructureItem, bool, error) {
	if record.Method != installMethodTemplate {
		item := s.withLocalStatus(record.item())
		item.Output = strings.TrimSpace("该基建由 LLM 自主安装，无法用固定模板" + map[string]string{"install": "重新安装", "update": "更新"}[action] + "；请再次使用“LLM 自主安装”。\n" + item.Output)
		return item, true, nil
	}
	if err := validateInstallTarget(record.Ecosystem, record.Package, baseExecutableName(record.Executable)); err != nil {
		item := record.item()
		item.Status = "unhealthy"
		item.Output = err.Error()
		return item, true, nil
	}
	command := installerCommand(record.Installer, action, record.Package)
	ctx, cancel := context.WithTimeout(context.Background(), customInstallTimeout)
	defer cancel()
	output, err := s.runContext(ctx, command[0], command[1:]...)
	item := s.withLocalStatus(record.item())
	if err != nil {
		item.Status = "unhealthy"
		item.Output = strings.TrimSpace(output + "\n" + err.Error())
		return item, true, nil
	}
	item.Output = strings.TrimSpace(output + "\n" + item.Output)
	return item, true, nil
}

func baseExecutableName(reference string) string {
	name := filepath.Base(reference)
	for _, suffix := range []string{".exe", ".cmd"} {
		name = strings.TrimSuffix(name, suffix)
	}
	return name
}

// ---- agent installs ---------------------------------------------------------------

// RegisterAgentInstall records an install an LLM agent performed after Nexus verified the
// resulting executable itself. Unverifiable installs are rejected.
func (s *InfrastructureService) RegisterAgentInstall(input AgentInstallRecord) (InfrastructureItem, error) {
	if strings.TrimSpace(input.GitHubURL) == "" || strings.TrimSpace(input.FullName) == "" {
		return InfrastructureItem{}, errors.New("缺少仓库信息")
	}
	executable := strings.TrimSpace(input.Executable)
	if !executablePattern.MatchString(executable) && !(filepath.IsAbs(executable) && !strings.ContainsAny(executable, "\r\n\x00")) {
		return InfrastructureItem{}, fmt.Errorf("可执行入口 %q 不合法", executable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), customProbeTimeout*2)
	defer cancel()
	if _, ok := s.probeExecutable(ctx, executable); !ok {
		return InfrastructureItem{}, fmt.Errorf("无法运行 %s --version，未登记", executable)
	}

	commands := make([]string, 0, len(input.Commands))
	for _, command := range input.Commands {
		if len(commands) == maxRecordedCommands {
			break
		}
		if len(command) > maxRecordedCommand {
			command = command[:maxRecordedCommand] + "…"
		}
		commands = append(commands, command)
	}
	name := repoName(input.FullName)
	resolution := InfrastructureResolution{
		FullName: input.FullName, RepoID: input.RepoID, SuggestedID: slugifyInfrastructureID(name),
	}
	record := customInfrastructureRecord{
		Name: name, GitHubURL: input.GitHubURL, FullName: input.FullName, RepoID: input.RepoID,
		Description: input.Description, Method: installMethodAgent, Executable: executable,
		Summary: input.Summary, Commands: commands, LogPath: input.LogPath, InstalledAt: nowStamp(),
	}
	s.customMu.Lock()
	record.ID = s.allocateCustomID(resolution)
	s.custom[record.ID] = record
	s.customMu.Unlock()

	item := s.withLocalStatus(record.item())
	if err := s.saveRegistryErr(); err != nil {
		item.Output += "\n警告：无法保存基建登记：" + err.Error()
	}
	return item, nil
}

// RunContext lets the default runner honour deadlines for installs and probes.
func (execCommandRunner) RunContext(ctx context.Context, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...)
	configureHiddenCommand(command)
	output, err := command.CombinedOutput()
	return string(output), err
}

// RepositoryFactsProvider is implemented by resolvers that can also read repository metadata.
type RepositoryFactsProvider interface {
	Facts(ctx context.Context, rawURL string) (RepositoryFacts, error)
}

// RepositoryFacts returns the verified repository identity and README for an LLM install.
func (s *InfrastructureService) RepositoryFacts(ctx context.Context, rawURL string) (RepositoryFacts, error) {
	provider, ok := s.resolver.(RepositoryFactsProvider)
	if !ok {
		return RepositoryFacts{}, errors.New("当前解析器不支持读取仓库说明")
	}
	return provider.Facts(ctx, rawURL)
}

// VerifyExecutable runs the executable Nexus is about to register and reports its first output
// line. It accepts a command name or an absolute path and nothing else.
func (s *InfrastructureService) VerifyExecutable(ctx context.Context, reference string) (string, error) {
	reference = strings.TrimSpace(reference)
	if !executablePattern.MatchString(reference) && !(filepath.IsAbs(reference) && !strings.ContainsAny(reference, "\r\n\x00")) {
		return "", fmt.Errorf("可执行入口 %q 不合法：只接受命令名或绝对路径", reference)
	}
	output, ok := s.probeExecutable(ctx, reference)
	if !ok {
		return "", fmt.Errorf("无法运行 %s --version 或 %s --help；如果它不在 PATH 中，请给出绝对路径", reference, reference)
	}
	return strings.TrimSpace(strings.SplitN(strings.TrimSpace(output), "\n", 2)[0]), nil
}

// reservedInfrastructureIDs would shadow fixed /api/infrastructure/<name> routes.
var reservedInfrastructureIDs = map[string]bool{
	"resolve": true, "custom": true, "agent-install": true, "llm": true, "jobs": true, "catalog": true,
}

// ToolRoot is the directory Nexus keeps managed tool state under (registry, agent logs).
func (s *InfrastructureService) ToolRoot() string { return s.toolRoot }
