package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"nexus-agents/internal/catalog"
	"nexus-agents/internal/infraagent"
)

type fakeInfraResolver struct {
	resolution catalog.InfrastructureResolution
}

func (f fakeInfraResolver) Resolve(context.Context, string) (catalog.InfrastructureResolution, error) {
	return f.resolution, nil
}

type fakeInfraAgent struct {
	status    infraagent.LLMStatus
	startErr  error
	started   []string
	jobs      map[string]infraagent.JobSnapshot
	cancelled []string
	lastSince int
}

func (f *fakeInfraAgent) LLMStatus() infraagent.LLMStatus { return f.status }

func (f *fakeInfraAgent) Start(rawURL string) (infraagent.JobSnapshot, error) {
	if f.startErr != nil {
		return infraagent.JobSnapshot{}, f.startErr
	}
	f.started = append(f.started, rawURL)
	return infraagent.JobSnapshot{ID: "job-1", Status: "running", GitHubURL: rawURL, Lines: []string{}}, nil
}

func (f *fakeInfraAgent) Get(id string, since int) (infraagent.JobSnapshot, bool) {
	f.lastSince = since
	job, ok := f.jobs[id]
	return job, ok
}

func (f *fakeInfraAgent) Cancel(id string) bool {
	if _, ok := f.jobs[id]; !ok {
		return false
	}
	f.cancelled = append(f.cancelled, id)
	return true
}

type recordingRunner struct {
	mu      sync.Mutex
	calls   []string
	answers map[string]string
}

func (r *recordingRunner) Run(name string, args ...string) (string, error) {
	line := strings.TrimSpace(strings.Join(append([]string{name}, args...), " "))
	r.mu.Lock()
	r.calls = append(r.calls, line)
	r.mu.Unlock()
	if answer, ok := r.answers[line]; ok {
		return answer, nil
	}
	return "", fmt.Errorf("command not found: %s", line)
}

func (r *recordingRunner) installed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, call := range r.calls {
		if strings.Contains(call, " install ") {
			return true
		}
	}
	return false
}

func verifiedGraphify() catalog.InfrastructureResolution {
	return catalog.InfrastructureResolution{
		GitHubURL: "https://github.com/Graphify-Labs/graphify", RepoID: 1200597263, FullName: "Graphify-Labs/graphify",
		DefaultBranch: "v8", SuggestedID: "graphify", SuggestedName: "graphify", Ecosystem: "pypi", Package: "graphifyy",
		Version: "0.9.123", Executable: "graphify", Verified: true, Installable: true,
		InstallCommand: []string{"uv", "tool", "install", "graphifyy"},
	}
}

func newInfrastructureTestServer(t *testing.T, resolution catalog.InfrastructureResolution, agent *fakeInfraAgent) (*Server, *recordingRunner) {
	t.Helper()
	runner := &recordingRunner{answers: map[string]string{
		"uv --version": "uv 0.11.4", "uv tool install graphifyy": "Installed 1 executable", "graphify --version": "graphify 0.9.123",
	}}
	service := catalog.NewInfrastructureService(catalog.InfrastructureServiceOptions{
		Runner: runner, Resolver: fakeInfraResolver{resolution: resolution},
		RegistryPath: filepath.Join(t.TempDir(), "registry.json"), ToolRoot: t.TempDir(),
	})
	server := NewServerWithInfrastructureService(service).(*Server)
	if agent != nil {
		server.infraAgent = agent
	}
	return server, runner
}

// localRequest builds a request the way the Nexus web UI sends it.
func localRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.RemoteAddr = "127.0.0.1:50321"
	request.Host = "127.0.0.1:8766"
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Origin", "http://127.0.0.1:8766")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	return request
}

func serve(server *Server, request *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

const graphifyBody = `{"githubUrl":"https://github.com/Graphify-Labs/graphify"}`

func TestInfrastructureResolveEndpointReturnsTheVerifiedPlan(t *testing.T) {
	server, runner := newInfrastructureTestServer(t, verifiedGraphify(), nil)

	response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/resolve", graphifyBody))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
	}
	var resolution struct {
		Verified       bool     `json:"verified"`
		Package        string   `json:"package"`
		InstallCommand []string `json:"installCommand"`
		DefaultBranch  string   `json:"defaultBranch"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &resolution); err != nil {
		t.Fatal(err)
	}
	if !resolution.Verified || resolution.Package != "graphifyy" || resolution.DefaultBranch != "v8" || len(resolution.InstallCommand) != 4 {
		t.Fatalf("resolution = %#v", resolution)
	}
	if runner.installed() {
		t.Fatal("resolving must never install anything")
	}

	for _, body := range []string{``, `{}`, `{"githubUrl":"  "}`, `not json`} {
		if response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/resolve", body)); response.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want 400", body, response.Code)
		}
	}
}

func TestInfrastructureCustomInstallRunsOnlyFixedTemplates(t *testing.T) {
	server, runner := newInfrastructureTestServer(t, verifiedGraphify(), nil)

	response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/custom", graphifyBody))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
	}
	var item struct {
		ID     string `json:"id"`
		Source string `json:"source"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.ID != "graphify" || item.Source != "custom" || item.Status != "ready" {
		t.Fatalf("item = %#v", item)
	}
	if !runner.installed() {
		t.Fatalf("calls = %v", runner.calls)
	}

	// The registered entry works with the generic per-item actions.
	check := serve(server, localRequest(http.MethodPost, "/api/infrastructure/graphify/check", ""))
	if check.Code != http.StatusOK {
		t.Fatalf("check status = %d body = %s", check.Code, check.Body.String())
	}
	list := serve(server, localRequest(http.MethodGet, "/api/infrastructure", ""))
	if !strings.Contains(list.Body.String(), `"id":"graphify"`) {
		t.Fatalf("the new infrastructure must be listed: %s", list.Body.String())
	}
}

func TestInfrastructureCustomInstallRefusesUnverifiedRepositories(t *testing.T) {
	resolution := verifiedGraphify()
	resolution.Verified, resolution.Installable = false, false
	resolution.Reason = "PyPI 上的 graphifyy 没有登记为此仓库"
	server, runner := newInfrastructureTestServer(t, resolution, nil)

	response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/custom", graphifyBody))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "没有登记为此仓库") {
		t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
	}
	if runner.installed() {
		t.Fatalf("nothing may be installed: %v", runner.calls)
	}
}

func TestInfrastructureExecutionEndpointsRejectForgedBrowserRequests(t *testing.T) {
	type forgery struct {
		name   string
		mutate func(*http.Request)
		status int
	}
	forgeries := []forgery{
		{"DNS rebinding host", func(r *http.Request) { r.Host = "attacker.example:8766" }, http.StatusForbidden},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		{"cross-site fetch", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"remote client", func(r *http.Request) { r.RemoteAddr = "203.0.113.9:4000" }, http.StatusForbidden},
		{"form post", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusUnsupportedMediaType},
		{"form post without type", func(r *http.Request) { r.Header.Del("Content-Type") }, http.StatusUnsupportedMediaType},
	}
	for _, path := range []string{"/api/infrastructure/custom", "/api/infrastructure/agent-install"} {
		for _, f := range forgeries {
			agent := &fakeInfraAgent{}
			server, runner := newInfrastructureTestServer(t, verifiedGraphify(), agent)
			request := localRequest(http.MethodPost, path, graphifyBody)
			f.mutate(request)
			response := serve(server, request)
			if response.Code != f.status {
				t.Errorf("%s %s: status = %d, want %d", path, f.name, response.Code, f.status)
			}
			if runner.installed() || len(agent.started) != 0 {
				t.Errorf("%s %s: a forged request had side effects (runner=%v started=%v)", path, f.name, runner.calls, agent.started)
			}
		}
	}

	agent := &fakeInfraAgent{jobs: map[string]infraagent.JobSnapshot{"job-1": {ID: "job-1", Status: "running"}}}
	server, _ := newInfrastructureTestServer(t, verifiedGraphify(), agent)
	request := localRequest(http.MethodPost, "/api/infrastructure/jobs/job-1/cancel", "")
	request.Header.Set("Origin", "https://evil.example")
	if response := serve(server, request); response.Code != http.StatusForbidden || len(agent.cancelled) != 0 {
		t.Fatalf("a cross-origin cancel must be refused: status = %d cancelled = %v", response.Code, agent.cancelled)
	}
}

func TestInfrastructureAgentInstallStartsAJobAndMapsFailures(t *testing.T) {
	agent := &fakeInfraAgent{}
	server, _ := newInfrastructureTestServer(t, verifiedGraphify(), agent)
	response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/agent-install", graphifyBody))
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"id":"job-1"`) {
		t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
	}
	if len(agent.started) != 1 || agent.started[0] != "https://github.com/Graphify-Labs/graphify" {
		t.Fatalf("started = %v", agent.started)
	}

	agent.startErr = infraagent.ErrBusy
	if response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/agent-install", graphifyBody)); response.Code != http.StatusConflict {
		t.Fatalf("busy status = %d", response.Code)
	}
	agent.startErr = fmt.Errorf("未配置 LLM API 密钥：请设置环境变量 WINKY_API_KEY")
	response = serve(server, localRequest(http.MethodPost, "/api/infrastructure/agent-install", graphifyBody))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "WINKY_API_KEY") {
		t.Fatalf("unconfigured status = %d body = %s", response.Code, response.Body.String())
	}
}

func TestInfrastructureJobEndpoints(t *testing.T) {
	agent := &fakeInfraAgent{jobs: map[string]infraagent.JobSnapshot{"job-1": {ID: "job-1", Status: "running", Lines: []string{"a"}, NextLine: 3}}}
	server, _ := newInfrastructureTestServer(t, verifiedGraphify(), agent)

	response := serve(server, localRequest(http.MethodGet, "/api/infrastructure/jobs/job-1?since=2", ""))
	if response.Code != http.StatusOK || agent.lastSince != 2 {
		t.Fatalf("status = %d since = %d", response.Code, agent.lastSince)
	}
	if response := serve(server, localRequest(http.MethodGet, "/api/infrastructure/jobs/missing", "")); response.Code != http.StatusNotFound {
		t.Fatalf("unknown job status = %d", response.Code)
	}
	if response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/jobs/job-1/cancel", "")); response.Code != http.StatusOK || len(agent.cancelled) != 1 {
		t.Fatalf("cancel status = %d cancelled = %v", response.Code, agent.cancelled)
	}
	if response := serve(server, localRequest(http.MethodPost, "/api/infrastructure/jobs/missing/cancel", "")); response.Code != http.StatusNotFound {
		t.Fatalf("unknown cancel status = %d", response.Code)
	}
}

func TestInfrastructureLLMStatusEndpoint(t *testing.T) {
	agent := &fakeInfraAgent{status: infraagent.LLMStatus{Configured: true, Model: "deepseek-v4"}}
	server, _ := newInfrastructureTestServer(t, verifiedGraphify(), agent)
	response := serve(server, localRequest(http.MethodGet, "/api/infrastructure/llm", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"model":"deepseek-v4"`) || !strings.Contains(response.Body.String(), `"configured":true`) {
		t.Fatalf("status = %d body = %s", response.Code, response.Body.String())
	}
}

// firstNonLoopbackIPv4 returns one of this machine's own LAN addresses, or "" when it has none.
func firstNonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && !network.IP.IsLoopback() && network.IP.To4() != nil {
			return network.IP.String()
		}
	}
	return ""
}

func TestInfrastructureGuardAcceptsTheMachinesOwnAddressButNotOtherMachines(t *testing.T) {
	own := firstNonLoopbackIPv4(t)
	if own == "" {
		t.Skip("this machine has no non-loopback IPv4 address")
	}
	agent := &fakeInfraAgent{}
	server, _ := newInfrastructureTestServer(t, verifiedGraphify(), agent)

	// The UI opened through the machine's own LAN address: Host, Origin and the client are all that address.
	request := localRequest(http.MethodPost, "/api/infrastructure/agent-install", graphifyBody)
	request.Host = own + ":8766"
	request.RemoteAddr = own + ":50321"
	request.Header.Set("Origin", "http://"+own+":8766")
	if response := serve(server, request); response.Code != http.StatusAccepted {
		t.Fatalf("own address: status = %d body = %s", response.Code, response.Body.String())
	}

	// The same Host from another machine on the network is still refused.
	request = localRequest(http.MethodPost, "/api/infrastructure/agent-install", graphifyBody)
	request.Host = own + ":8766"
	request.RemoteAddr = "203.0.113.9:50321"
	request.Header.Set("Origin", "http://"+own+":8766")
	if response := serve(server, request); response.Code != http.StatusForbidden {
		t.Fatalf("other machine: status = %d", response.Code)
	}

	// A machine name (what a DNS-rebinding page would have to send) is not accepted even from this machine.
	request = localRequest(http.MethodPost, "/api/infrastructure/agent-install", graphifyBody)
	request.Host = "some-host.example:8766"
	response := serve(server, request)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "127.0.0.1:8766") {
		t.Fatalf("rebinding host: status = %d body = %s (the message must tell the user which address to use)", response.Code, response.Body.String())
	}
	if len(agent.started) != 1 {
		t.Fatalf("only the legitimate request may start a job: %v", agent.started)
	}
}
