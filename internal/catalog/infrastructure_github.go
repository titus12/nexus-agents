package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	ecosystemPyPI = "pypi"
	ecosystemNPM  = "npm"

	maxResolveBodyBytes     = 2 << 20
	maxRepositoryCandidates = 6
	resolveHTTPTimeout      = 15 * time.Second
)

var (
	githubOwnerPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	githubRepoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	pypiNamePattern    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]{0,98}[A-Za-z0-9])?$`)
	npmNamePattern     = regexp.MustCompile(`^(?:@[a-z0-9~-][a-z0-9._~-]*/)?[a-z0-9~-][a-z0-9._~-]*$`)
	executablePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// ResolutionCheck is one human-readable fact the resolver established or failed to establish.
type ResolutionCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// InfrastructureResolution describes what Nexus could verify about a GitHub repository
// before anything is installed. Only Verified && Installable resolutions may be installed
// through the fixed command templates.
type InfrastructureResolution struct {
	GitHubURL      string            `json:"githubUrl"`
	RepoID         int64             `json:"repoId"`
	FullName       string            `json:"fullName"`
	DefaultBranch  string            `json:"defaultBranch"`
	Description    string            `json:"description,omitempty"`
	SuggestedID    string            `json:"suggestedId"`
	SuggestedName  string            `json:"suggestedName"`
	Ecosystem      string            `json:"ecosystem,omitempty"`
	Package        string            `json:"package,omitempty"`
	Version        string            `json:"version,omitempty"`
	Executable     string            `json:"executable,omitempty"`
	Requires       string            `json:"requires,omitempty"`
	Verified       bool              `json:"verified"`
	Installable    bool              `json:"installable"`
	Reason         string            `json:"reason,omitempty"`
	InstallCommand []string          `json:"installCommand,omitempty"`
	Checks         []ResolutionCheck `json:"checks"`
	// ExistingID is set by the service when this repository is already registered.
	ExistingID string `json:"existingId,omitempty"`
}

type InfrastructureResolverOptions struct {
	HTTPClient    *http.Client
	GitHubAPIBase string
	RawBase       string
	PyPIBase      string
	NPMBase       string
	GitHubToken   string
}

// InfrastructureResolver turns a GitHub address into a verified install plan. It performs
// read-only HTTP requests and never executes anything.
type InfrastructureResolver struct {
	client        *http.Client
	githubAPIBase string
	rawBase       string
	pypiBase      string
	npmBase       string
	githubToken   string
}

func NewInfrastructureResolver(options InfrastructureResolverOptions) *InfrastructureResolver {
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: resolveHTTPTimeout}
	}
	pick := func(value, fallback string) string {
		if strings.TrimSpace(value) == "" {
			return fallback
		}
		return strings.TrimRight(strings.TrimSpace(value), "/")
	}
	token := strings.TrimSpace(options.GitHubToken)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	}
	return &InfrastructureResolver{
		client:        client,
		githubAPIBase: pick(options.GitHubAPIBase, "https://api.github.com"),
		rawBase:       pick(options.RawBase, "https://raw.githubusercontent.com"),
		pypiBase:      pick(options.PyPIBase, "https://pypi.org/pypi"),
		npmBase:       pick(options.NPMBase, "https://registry.npmjs.org"),
		githubToken:   token,
	}
}

// ParseGitHubRepositoryURL extracts owner and repository from the address forms users paste.
// Only github.com is accepted; credentials, other hosts and path traversal are rejected.
func ParseGitHubRepositoryURL(input string) (string, string, error) {
	text := strings.TrimSpace(input)
	if text == "" {
		return "", "", errors.New("GitHub 地址不能为空")
	}
	if strings.ContainsAny(text, " \t\r\n") {
		return "", "", errors.New("GitHub 地址不能包含空白字符")
	}
	if rest, ok := strings.CutPrefix(text, "git@github.com:"); ok {
		text = "https://github.com/" + rest
	}
	lower := strings.ToLower(text)
	if strings.HasPrefix(lower, "github.com/") || strings.HasPrefix(lower, "www.github.com/") {
		text = "https://" + text
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return "", "", fmt.Errorf("无法解析 GitHub 地址: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", "", errors.New("只支持 https://github.com/<owner>/<repo> 形式的地址")
	}
	if parsed.User != nil {
		return "", "", errors.New("GitHub 地址不能包含用户名或密码")
	}
	host := strings.ToLower(parsed.Host)
	if host != "github.com" && host != "www.github.com" {
		return "", "", errors.New("只支持 github.com 上的仓库")
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) < 2 || segments[0] == "" || segments[1] == "" {
		return "", "", errors.New("地址里需要包含 <owner>/<repo>")
	}
	owner := segments[0]
	repo := strings.TrimSuffix(segments[1], ".git")
	if !githubOwnerPattern.MatchString(owner) {
		return "", "", fmt.Errorf("仓库所有者名称不合法: %q", owner)
	}
	if repo == "." || repo == ".." || !githubRepoPattern.MatchString(repo) {
		return "", "", fmt.Errorf("仓库名称不合法: %q", repo)
	}
	return owner, repo, nil
}

// Resolve fetches the repository identity and its default-branch manifest, then verifies that
// the package registry entry named by the manifest declares this very repository.
func (r *InfrastructureResolver) Resolve(ctx context.Context, rawURL string) (InfrastructureResolution, error) {
	owner, repo, err := ParseGitHubRepositoryURL(rawURL)
	if err != nil {
		return InfrastructureResolution{}, err
	}
	info, err := r.fetchRepository(ctx, owner, repo)
	if err != nil {
		return InfrastructureResolution{}, err
	}
	resolution := InfrastructureResolution{
		GitHubURL:     "https://github.com/" + info.FullName,
		RepoID:        info.ID,
		FullName:      info.FullName,
		DefaultBranch: info.DefaultBranch,
		Description:   info.Description,
		SuggestedName: repoName(info.FullName),
		SuggestedID:   slugifyInfrastructureID(repoName(info.FullName)),
		Checks:        []ResolutionCheck{},
	}
	resolution.addCheck("仓库", true, fmt.Sprintf("%s（仓库 ID %d，默认分支 %s）", info.FullName, info.ID, info.DefaultBranch))

	manifest, err := r.detectManifest(ctx, info)
	if err != nil {
		return InfrastructureResolution{}, err
	}
	if manifest.Ecosystem == "" {
		resolution.addCheck("清单文件", false, "默认分支根目录没有可识别的 pyproject.toml 或 package.json")
		resolution.Reason = manifest.Reason
		return resolution, nil
	}
	resolution.Ecosystem = manifest.Ecosystem
	resolution.Package = manifest.Package
	resolution.Executable = manifest.Executable
	resolution.addCheck("清单文件", true, fmt.Sprintf("默认分支 %s 的 %s，包名 %s", info.DefaultBranch, manifest.File, manifest.Package))

	if manifest.Reason != "" {
		resolution.addCheck("安装条件", false, manifest.Reason)
		resolution.Reason = manifest.Reason
		return resolution, nil
	}

	var registry registryInfo
	switch manifest.Ecosystem {
	case ecosystemPyPI:
		registry, err = r.lookupPyPI(ctx, manifest.Package)
	case ecosystemNPM:
		registry, err = r.lookupNPM(ctx, manifest.Package)
	}
	label := "npm"
	if manifest.Ecosystem == ecosystemPyPI {
		label = "PyPI"
	}
	if err != nil {
		if errors.Is(err, errRegistryNotFound) {
			resolution.Reason = fmt.Sprintf("%s 上没有名为 %s 的包", label, manifest.Package)
			resolution.addCheck("包登记", false, resolution.Reason)
			return resolution, nil
		}
		return InfrastructureResolution{}, err
	}
	resolution.Version = registry.Version
	resolution.Requires = registry.Requires
	resolution.addCheck("包登记", true, fmt.Sprintf("%s 上存在 %s %s", label, manifest.Package, registry.Version))

	matched, detail := r.verifyDeclaredRepository(ctx, info.ID, registry.RepositoryURLs)
	resolution.addCheck("包登记的仓库与输入一致", matched, detail)
	if !matched {
		resolution.Reason = fmt.Sprintf("%s 上的 %s 没有登记为此仓库（%s），为避免装到同名的其他包，已拒绝使用固定模板安装", label, manifest.Package, detail)
		return resolution, nil
	}
	resolution.Verified = true
	resolution.Installable = true
	resolution.InstallCommand = defaultInstallCommand(manifest.Ecosystem, manifest.Package)
	return resolution, nil
}

func (resolution *InfrastructureResolution) addCheck(name string, ok bool, detail string) {
	resolution.Checks = append(resolution.Checks, ResolutionCheck{Name: name, OK: ok, Detail: detail})
}

func defaultInstallCommand(ecosystem, pkg string) []string {
	switch ecosystem {
	case ecosystemPyPI:
		return []string{"uv", "tool", "install", pkg}
	case ecosystemNPM:
		return []string{"npm", "install", "-g", pkg}
	}
	return nil
}

func repoName(fullName string) string {
	if index := strings.LastIndex(fullName, "/"); index >= 0 {
		return fullName[index+1:]
	}
	return fullName
}

func slugifyInfrastructureID(value string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && builder.Len() > 0 {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(builder.String(), "-")
}

// ---- GitHub ----------------------------------------------------------------

type repositoryInfo struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Description   string `json:"description"`
}

func (r *InfrastructureResolver) fetchRepository(ctx context.Context, owner, repo string) (repositoryInfo, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/%s", r.githubAPIBase, url.PathEscape(owner), url.PathEscape(repo))
	var info repositoryInfo
	status, err := r.getJSON(ctx, endpoint, true, &info)
	switch {
	case err != nil:
		return repositoryInfo{}, fmt.Errorf("读取 GitHub 仓库 %s/%s 失败: %w", owner, repo, err)
	case status == http.StatusNotFound:
		return repositoryInfo{}, fmt.Errorf("GitHub 仓库 %s/%s 不存在或不可访问", owner, repo)
	case status == http.StatusForbidden || status == http.StatusTooManyRequests:
		return repositoryInfo{}, errors.New("GitHub API 被限流，设置环境变量 GITHUB_TOKEN 后重试")
	case status != http.StatusOK:
		return repositoryInfo{}, fmt.Errorf("读取 GitHub 仓库 %s/%s 失败: HTTP %d", owner, repo, status)
	}
	if info.ID == 0 || info.FullName == "" || info.DefaultBranch == "" {
		return repositoryInfo{}, fmt.Errorf("GitHub 返回的仓库信息不完整: %s/%s", owner, repo)
	}
	return info, nil
}

// ---- manifests -------------------------------------------------------------

type manifestInfo struct {
	Ecosystem  string
	File       string
	Package    string
	Executable string
	Reason     string
}

func (r *InfrastructureResolver) detectManifest(ctx context.Context, info repositoryInfo) (manifestInfo, error) {
	rawURL := func(file string) string {
		return fmt.Sprintf("%s/%s/%s/%s", r.rawBase, info.FullName, url.PathEscape(info.DefaultBranch), file)
	}

	pyproject, found, err := r.getText(ctx, rawURL("pyproject.toml"))
	if err != nil {
		return manifestInfo{}, fmt.Errorf("读取 pyproject.toml 失败: %w", err)
	}
	if found {
		name, _, scripts := parsePyProject(pyproject)
		if name != "" {
			result := manifestInfo{Ecosystem: ecosystemPyPI, File: "pyproject.toml", Package: name}
			if !pypiNamePattern.MatchString(name) {
				result.Reason = fmt.Sprintf("pyproject.toml 里的包名 %q 不是合法的 PyPI 包名", name)
				result.Package = ""
				return result, nil
			}
			result.Executable = chooseExecutable(scripts, name, repoName(info.FullName))
			if result.Executable == "" {
				result.Reason = "pyproject.toml 没有声明 [project.scripts]，无法确定可执行入口，无法验证安装结果"
			}
			return result, nil
		}
	}

	packageJSON, found, err := r.getText(ctx, rawURL("package.json"))
	if err != nil {
		return manifestInfo{}, fmt.Errorf("读取 package.json 失败: %w", err)
	}
	if found {
		var manifest struct {
			Name    string          `json:"name"`
			Private bool            `json:"private"`
			Bin     json.RawMessage `json:"bin"`
		}
		if err := json.Unmarshal([]byte(packageJSON), &manifest); err == nil && manifest.Name != "" {
			result := manifestInfo{Ecosystem: ecosystemNPM, File: "package.json", Package: manifest.Name}
			if !npmNamePattern.MatchString(manifest.Name) {
				result.Reason = fmt.Sprintf("package.json 里的包名 %q 不是合法的 npm 包名", manifest.Name)
				result.Package = ""
				return result, nil
			}
			if manifest.Private {
				result.Reason = "package.json 标记为 private，没有发布到 npm"
				return result, nil
			}
			result.Executable = chooseExecutable(npmBinNames(manifest.Bin, manifest.Name), manifest.Name, repoName(info.FullName))
			if result.Executable == "" {
				result.Reason = "package.json 没有声明 bin，不是命令行工具，无法验证安装结果"
			}
			return result, nil
		}
	}

	return manifestInfo{Reason: "没有识别到 pyproject.toml 或 package.json；这类仓库需要使用 LLM 自主安装"}, nil
}

func npmBinNames(raw json.RawMessage, packageName string) []string {
	if len(raw) == 0 {
		return nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil && single != "" {
		if index := strings.LastIndex(packageName, "/"); index >= 0 {
			packageName = packageName[index+1:]
		}
		return []string{packageName}
	}
	var mapped map[string]string
	if err := json.Unmarshal(raw, &mapped); err == nil {
		names := make([]string, 0, len(mapped))
		for name := range mapped {
			names = append(names, name)
		}
		return names
	}
	return nil
}

// chooseExecutable prefers a declared command named like the package or repository, then the
// alphabetically first one. Names that are not plain file-name tokens are never returned.
func chooseExecutable(candidates []string, preferred ...string) string {
	clean := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if executablePattern.MatchString(candidate) {
			clean = append(clean, candidate)
		}
	}
	sort.Strings(clean)
	for _, want := range preferred {
		for _, candidate := range clean {
			if strings.EqualFold(candidate, want) {
				return candidate
			}
		}
	}
	if len(clean) > 0 {
		return clean[0]
	}
	return ""
}

var (
	tomlTablePattern = regexp.MustCompile(`^\[\s*([^\]]+?)\s*\]\s*(?:#.*)?$`)
	tomlStringPair   = regexp.MustCompile(`^["']?([A-Za-z0-9._-]+)["']?\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// parsePyProject reads just the fields the resolver needs from the [project] and
// [project.scripts] tables. Dynamic or unusual layouts yield an empty name instead of a guess.
func parsePyProject(text string) (name, requiresPython string, scripts []string) {
	table := ""
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if match := tomlTablePattern.FindStringSubmatch(line); match != nil {
			table = match[1]
			continue
		}
		switch table {
		case "project":
			if match := tomlStringPair.FindStringSubmatch(line); match != nil {
				value := match[2] + match[3]
				switch match[1] {
				case "name":
					name = value
				case "requires-python":
					requiresPython = value
				}
			}
		case "project.scripts":
			if match := tomlStringPair.FindStringSubmatch(line); match != nil {
				scripts = append(scripts, match[1])
			}
		}
	}
	return name, requiresPython, scripts
}

// ---- registries ------------------------------------------------------------

var errRegistryNotFound = errors.New("package not found in registry")

type registryInfo struct {
	Version        string
	Requires       string
	RepositoryURLs []string
}

func (r *InfrastructureResolver) lookupPyPI(ctx context.Context, name string) (registryInfo, error) {
	var payload struct {
		Info struct {
			Version        string            `json:"version"`
			RequiresPython string            `json:"requires_python"`
			HomePage       string            `json:"home_page"`
			ProjectURLs    map[string]string `json:"project_urls"`
		} `json:"info"`
	}
	status, err := r.getJSON(ctx, fmt.Sprintf("%s/%s/json", r.pypiBase, url.PathEscape(name)), false, &payload)
	if err != nil {
		return registryInfo{}, fmt.Errorf("查询 PyPI 包 %s 失败: %w", name, err)
	}
	if status == http.StatusNotFound {
		return registryInfo{}, errRegistryNotFound
	}
	if status != http.StatusOK {
		return registryInfo{}, fmt.Errorf("查询 PyPI 包 %s 失败: HTTP %d", name, status)
	}
	info := registryInfo{Version: payload.Info.Version, Requires: payload.Info.RequiresPython}
	if payload.Info.HomePage != "" {
		info.RepositoryURLs = append(info.RepositoryURLs, payload.Info.HomePage)
	}
	keys := make([]string, 0, len(payload.Info.ProjectURLs))
	for key := range payload.Info.ProjectURLs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		info.RepositoryURLs = append(info.RepositoryURLs, payload.Info.ProjectURLs[key])
	}
	return info, nil
}

func (r *InfrastructureResolver) lookupNPM(ctx context.Context, name string) (registryInfo, error) {
	var payload struct {
		DistTags   map[string]string `json:"dist-tags"`
		Homepage   string            `json:"homepage"`
		Repository json.RawMessage   `json:"repository"`
		Versions   map[string]struct {
			Engines map[string]string `json:"engines"`
		} `json:"versions"`
	}
	status, err := r.getJSON(ctx, fmt.Sprintf("%s/%s", r.npmBase, url.PathEscape(name)), false, &payload)
	if err != nil {
		return registryInfo{}, fmt.Errorf("查询 npm 包 %s 失败: %w", name, err)
	}
	if status == http.StatusNotFound {
		return registryInfo{}, errRegistryNotFound
	}
	if status != http.StatusOK {
		return registryInfo{}, fmt.Errorf("查询 npm 包 %s 失败: HTTP %d", name, status)
	}
	info := registryInfo{Version: payload.DistTags["latest"]}
	if version, ok := payload.Versions[info.Version]; ok && version.Engines["node"] != "" {
		info.Requires = "node " + version.Engines["node"]
	}
	if payload.Homepage != "" {
		info.RepositoryURLs = append(info.RepositoryURLs, payload.Homepage)
	}
	var repoString string
	if err := json.Unmarshal(payload.Repository, &repoString); err == nil && repoString != "" {
		info.RepositoryURLs = append(info.RepositoryURLs, normalizeNPMRepositoryURL(repoString))
	} else {
		var repoObject struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(payload.Repository, &repoObject); err == nil && repoObject.URL != "" {
			info.RepositoryURLs = append(info.RepositoryURLs, normalizeNPMRepositoryURL(repoObject.URL))
		}
	}
	return info, nil
}

var npmShorthandPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

func normalizeNPMRepositoryURL(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "git+")
	if rest, ok := strings.CutPrefix(value, "github:"); ok {
		return "https://github.com/" + rest
	}
	if strings.HasPrefix(value, "git://") {
		return "https://" + strings.TrimPrefix(value, "git://")
	}
	if npmShorthandPattern.MatchString(value) {
		return "https://github.com/" + value
	}
	return value
}

// verifyDeclaredRepository resolves every GitHub address the registry entry declares to its
// repository id and reports whether one of them is the repository the user supplied. Comparing
// ids (not names) keeps renamed and transferred repositories working.
func (r *InfrastructureResolver) verifyDeclaredRepository(ctx context.Context, repoID int64, declared []string) (bool, string) {
	seen := map[string]bool{}
	candidates := []string{}
	for _, value := range declared {
		owner, repo, err := ParseGitHubRepositoryURL(value)
		if err != nil {
			continue
		}
		key := strings.ToLower(owner + "/" + repo)
		if seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, owner+"/"+repo)
		if len(candidates) == maxRepositoryCandidates {
			break
		}
	}
	if len(candidates) == 0 {
		return false, "包登记信息里没有声明任何 GitHub 仓库"
	}
	var lastErr error
	others := []string{}
	for _, candidate := range candidates {
		owner, repo, _ := strings.Cut(candidate, "/")
		info, err := r.fetchRepository(ctx, owner, repo)
		if err != nil {
			lastErr = err
			others = append(others, candidate)
			continue
		}
		if info.ID == repoID {
			return true, fmt.Sprintf("包登记的仓库 %s 与输入仓库是同一仓库（ID %d）", candidate, repoID)
		}
		others = append(others, candidate)
	}
	detail := "包登记的仓库是 " + strings.Join(others, "、")
	if lastErr != nil {
		detail += "（部分仓库无法核对：" + lastErr.Error() + "）"
	}
	return false, detail
}

// ---- HTTP ------------------------------------------------------------------

func (r *InfrastructureResolver) getJSON(ctx context.Context, endpoint string, github bool, target any) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "nexus-agents")
	if github && r.githubToken != "" {
		request.Header.Set("Authorization", "Bearer "+r.githubToken)
	}
	response, err := r.client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return response.StatusCode, nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResolveBodyBytes)).Decode(target); err != nil {
		return response.StatusCode, fmt.Errorf("解析响应失败: %w", err)
	}
	return response.StatusCode, nil
}

// getText returns (body, found, error); a missing file is not an error.
func (r *InfrastructureResolver) getText(ctx context.Context, endpoint string) (string, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, err
	}
	request.Header.Set("User-Agent", "nexus-agents")
	response, err := r.client.Do(request)
	if err != nil {
		return "", false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if response.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResolveBodyBytes))
	if err != nil {
		return "", false, err
	}
	return string(data), true, nil
}

// RepositoryFacts is the verified identity of a repository plus the start of its README. The
// README is untrusted text and must only ever be shown to an LLM as data.
type RepositoryFacts struct {
	GitHubURL     string `json:"githubUrl"`
	FullName      string `json:"fullName"`
	RepoID        int64  `json:"repoId"`
	DefaultBranch string `json:"defaultBranch"`
	Description   string `json:"description,omitempty"`
	README        string `json:"readme,omitempty"`
}

const maxREADMEBytes = 16 * 1024

// Facts resolves the repository identity and reads the beginning of its README.
func (r *InfrastructureResolver) Facts(ctx context.Context, rawURL string) (RepositoryFacts, error) {
	owner, repo, err := ParseGitHubRepositoryURL(rawURL)
	if err != nil {
		return RepositoryFacts{}, err
	}
	info, err := r.fetchRepository(ctx, owner, repo)
	if err != nil {
		return RepositoryFacts{}, err
	}
	facts := RepositoryFacts{
		GitHubURL: "https://github.com/" + info.FullName, FullName: info.FullName, RepoID: info.ID,
		DefaultBranch: info.DefaultBranch, Description: info.Description,
	}
	for _, name := range []string{"README.md", "readme.md", "README.rst", "README"} {
		text, found, err := r.getText(ctx, fmt.Sprintf("%s/%s/%s/%s", r.rawBase, info.FullName, url.PathEscape(info.DefaultBranch), name))
		if err != nil || !found {
			continue
		}
		if len(text) > maxREADMEBytes {
			text = strings.ToValidUTF8(text[:maxREADMEBytes], "")
		}
		facts.README = text
		break
	}
	return facts, nil
}
