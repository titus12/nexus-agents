package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/infraagent"
	"nexus-agents/internal/knowledgebase"
)

const (
	infrastructureRequestLimit = 8 << 10
	infrastructureResolveLimit = 60 * time.Second
	infrastructureInstallLimit = 12 * time.Minute
)

// infrastructureAgentAPI is the part of infraagent.Manager the HTTP layer needs.
type infrastructureAgentAPI interface {
	LLMStatus() infraagent.LLMStatus
	Start(rawURL string) (infraagent.JobSnapshot, error)
	Get(id string, since int) (infraagent.JobSnapshot, bool)
	Cancel(id string) bool
}

type infrastructureAddRequest struct {
	GitHubURL string `json:"githubUrl"`
}

// newInfrastructureAgentManager wires the LLM installer to the host. The model endpoint and key
// come from the same environment variables as the other Nexus LLM features; the key never
// leaves this process.
func newInfrastructureAgentManager(infrastructure *catalog.InfrastructureService) infrastructureAgentAPI {
	toolRoot := infrastructure.ToolRoot()
	return infraagent.NewManager(infraagent.ManagerOptions{
		LLM: func() (infraagent.LLMSettings, error) {
			model, baseURL, keyEnv := knowledgebase.SharedLLMSettings()
			key := strings.TrimSpace(os.Getenv(keyEnv))
			if key == "" {
				return infraagent.LLMSettings{}, fmt.Errorf("未配置 LLM API 密钥：请设置环境变量 %s", keyEnv)
			}
			return infraagent.LLMSettings{Model: model, BaseURL: baseURL, APIKey: key, KeyEnv: keyEnv}, nil
		},
		NewChat: func(settings infraagent.LLMSettings) infraagent.ChatClient {
			return &infraagent.OpenAIChat{Settings: settings}
		},
		Facts: func(ctx context.Context, rawURL string) (infraagent.RepoFacts, error) {
			facts, err := infrastructure.RepositoryFacts(ctx, rawURL)
			if err != nil {
				return infraagent.RepoFacts{}, err
			}
			return infraagent.RepoFacts{
				RepoID: facts.RepoID, GitHubURL: facts.GitHubURL, FullName: facts.FullName,
				DefaultBranch: facts.DefaultBranch, Description: facts.Description, README: facts.README,
			}, nil
		},
		Verify: infrastructure.VerifyExecutable,
		Register: func(registration infraagent.Registration) (any, error) {
			return infrastructure.RegisterAgentInstall(catalog.AgentInstallRecord{
				GitHubURL: registration.GitHubURL, FullName: registration.FullName, RepoID: registration.RepoID,
				Description: registration.Description, Executable: registration.Executable, Summary: registration.Summary,
				Commands: registration.Commands, LogPath: registration.LogPath,
			})
		},
		WorkRoot: filepath.Join(toolRoot, "agent-work"),
		LogDir:   filepath.Join(toolRoot, "agent-logs"),
	})
}

// handleInfrastructureExtension serves the routes that add infrastructure from a GitHub
// address. It reports false for paths it does not own.
func (s *Server) handleInfrastructureExtension(w http.ResponseWriter, r *http.Request, parts []string) bool {
	switch {
	case len(parts) == 1 && parts[0] == "llm":
		if allowMethods(w, r, http.MethodGet) {
			writeJSON(w, http.StatusOK, s.infraAgent.LLMStatus())
		}
		return true
	case len(parts) == 1 && parts[0] == "resolve":
		s.handleInfrastructureResolve(w, r)
		return true
	case len(parts) == 1 && parts[0] == "custom":
		s.handleInfrastructureCustomInstall(w, r)
		return true
	case len(parts) == 1 && parts[0] == "agent-install":
		s.handleInfrastructureAgentInstall(w, r)
		return true
	case len(parts) >= 2 && parts[0] == "jobs":
		s.handleInfrastructureJob(w, r, parts[1:])
		return true
	}
	return false
}

func (s *Server) handleInfrastructureResolve(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	var input infrastructureAddRequest
	if !decodeInfrastructureRequest(w, r, &input) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), infrastructureResolveLimit)
	defer cancel()
	resolution, err := s.infrastructure.Resolve(ctx, input.GitHubURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, resolution)
}

func (s *Server) handleInfrastructureCustomInstall(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) || !requireLocalBrowserContext(w, r, true) {
		return
	}
	var input infrastructureAddRequest
	if !decodeInfrastructureRequest(w, r, &input) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), infrastructureInstallLimit)
	defer cancel()
	item, err := s.infrastructure.InstallFromGitHub(ctx, input.GitHubURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleInfrastructureAgentInstall(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) || !requireLocalBrowserContext(w, r, true) {
		return
	}
	var input infrastructureAddRequest
	if !decodeInfrastructureRequest(w, r, &input) {
		return
	}
	job, err := s.infraAgent.Start(input.GitHubURL)
	switch {
	case errors.Is(err, infraagent.ErrBusy):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		writeJSON(w, http.StatusAccepted, job)
	}
}

func (s *Server) handleInfrastructureJob(w http.ResponseWriter, r *http.Request, parts []string) {
	id := parts[0]
	switch {
	case len(parts) == 1:
		if !allowMethods(w, r, http.MethodGet) {
			return
		}
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		job, ok := s.infraAgent.Get(id, since)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, job)
	case len(parts) == 2 && parts[1] == "cancel":
		if !allowMethods(w, r, http.MethodPost) || !requireLocalBrowserContext(w, r, false) {
			return
		}
		if !s.infraAgent.Cancel(id) {
			http.NotFound(w, r)
			return
		}
		job, _ := s.infraAgent.Get(id, 0)
		writeJSON(w, http.StatusOK, job)
	default:
		http.NotFound(w, r)
	}
}

func decodeInfrastructureRequest(w http.ResponseWriter, r *http.Request, target *infrastructureAddRequest) bool {
	r.Body = http.MaxBytesReader(w, r.Body, infrastructureRequestLimit)
	if !decodeRequest(w, r, target) {
		return false
	}
	target.GitHubURL = strings.TrimSpace(target.GitHubURL)
	if target.GitHubURL == "" {
		http.Error(w, "githubUrl is required", http.StatusBadRequest)
		return false
	}
	return true
}

// requireLocalBrowserContext protects endpoints that run commands on this machine. The server
// has no authentication, so it must refuse requests that a web page in the user's browser could
// forge: a non-loopback Host (DNS rebinding), a foreign Origin or a cross-site fetch, and form
// posts without a JSON content type.
func requireLocalBrowserContext(w http.ResponseWriter, r *http.Request, needsJSONBody bool) bool {
	deny := func(status int, message string) bool {
		http.Error(w, message, status)
		return false
	}
	if !remoteAddrIsLocal(r.RemoteAddr) {
		return deny(http.StatusForbidden, "只允许在运行 Nexus 的这台机器上使用：请求来自其他机器")
	}
	if !isLocalHostName(hostWithoutPort(r.Host)) {
		return deny(http.StatusForbidden, fmt.Sprintf("请求的 Host %q 不是本机地址。请用 http://127.0.0.1:%s 或 http://localhost:%s 打开 Nexus 页面后再操作", hostWithoutPort(r.Host), portOf(r.Host), portOf(r.Host)))
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || !isLocalHostName(parsed.Hostname()) {
			return deny(http.StatusForbidden, "请求来源不是本机页面")
		}
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Site")) {
	case "", "same-origin", "none":
	default:
		return deny(http.StatusForbidden, "不接受跨站请求")
	}
	if needsJSONBody {
		contentType := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
		if contentType != "application/json" {
			return deny(http.StatusUnsupportedMediaType, "Content-Type 必须是 application/json")
		}
	}
	return true
}

// remoteAddrIsLocal accepts the loopback addresses and this machine's own interface addresses:
// opening the UI through the machine's LAN IP still connects from that same IP.
func remoteAddrIsLocal(remoteAddr string) bool {
	host := remoteAddr
	if parsedHost, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = parsedHost
	}
	return isLocalIP(net.ParseIP(strings.Trim(host, "[]")))
}

func isLocalIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, address := range addresses {
		switch value := address.(type) {
		case *net.IPNet:
			if value.IP.Equal(ip) {
				return true
			}
		case *net.IPAddr:
			if value.IP.Equal(ip) {
				return true
			}
		}
	}
	return false
}

func portOf(host string) string {
	if _, port, err := net.SplitHostPort(host); err == nil && port != "" {
		return port
	}
	return "8766"
}

func hostWithoutPort(host string) string {
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		return parsedHost
	}
	return strings.Trim(host, "[]")
}

// isLocalHostName accepts "localhost" and literal IPs of this machine. Machine names are not
// accepted: a DNS-rebinding page can only make the browser send its own domain as the Host.
func isLocalHostName(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" {
		return true
	}
	return isLocalIP(net.ParseIP(host))
}
