package wikicompiler

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const DefaultOpenWikiVersion = "0.3.3"

type CommandResult struct {
	Stdout string
	Stderr string
}

type CommandRunner interface {
	Run(ctx context.Context, directory string, environment map[string]string, name string, args ...string) (CommandResult, error)
}

type ExecCommandRunner struct {
	MaxOutput int
}

func (r ExecCommandRunner) Run(ctx context.Context, directory string, environment map[string]string, name string, args ...string) (CommandResult, error) {
	command := exec.CommandContext(ctx, name, args...)
	configureProcess(command)
	command.WaitDelay = 5 * time.Second
	command.Cancel = func() error {
		return killProcessTree(command)
	}
	command.Dir = directory
	command.Env = os.Environ()
	for key, value := range environment {
		command.Env = append(command.Env, key+"="+value)
	}
	limit := r.MaxOutput
	if limit <= 0 {
		limit = 1024 * 1024
	}
	stdout := &limitedBuffer{limit: limit}
	stderr := &limitedBuffer{limit: limit}
	command.Stdout = stdout
	command.Stderr = stderr
	err := command.Run()
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return CommandResult{Stdout: stdout.String(), Stderr: stderr.String()}, err
}

type OpenWiki struct {
	Runner     CommandRunner
	Workspaces *WorkspaceManager
	Version    string
	Timeout    time.Duration
	// Modular makes Initialize plan Domains first and generate them one by one.
	Modular bool
	// RetryDelay is the base back-off between transient-failure retries.
	RetryDelay time.Duration
	// DomainConcurrency is how many Domains are generated at once (1 = serial).
	DomainConcurrency int
}

func NewOpenWiki() *OpenWiki {
	return &OpenWiki{
		Runner: ExecCommandRunner{}, Workspaces: &WorkspaceManager{},
		Version: DefaultOpenWikiVersion, Timeout: 60 * time.Minute, Modular: true, DomainConcurrency: 2,
	}
}

func (o *OpenWiki) Initialize(ctx context.Context, input CompileInput) (GeneratedBundle, error) {
	return o.compile(ctx, input, false)
}

func (o *OpenWiki) Update(ctx context.Context, input CompileInput) (GeneratedBundle, error) {
	return o.compile(ctx, input, true)
}

func (o *OpenWiki) compile(ctx context.Context, input CompileInput, update bool) (GeneratedBundle, error) {
	if o.Runner == nil {
		o.Runner = ExecCommandRunner{}
	}
	if o.Workspaces == nil {
		o.Workspaces = &WorkspaceManager{}
	}
	expectedVersion := strings.TrimPrefix(strings.TrimSpace(o.Version), "v")
	if expectedVersion == "" {
		expectedVersion = DefaultOpenWikiVersion
	}
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	versionResult, err := o.Runner.Run(checkCtx, input.ProjectRoot, nil, "openwiki", "--help")
	cancel()
	if err != nil {
		return GeneratedBundle{}, fmt.Errorf("OpenWiki is unavailable: %w: %s", err, redactOutput(versionResult.Stderr, input.Environment))
	}
	actualVersion := parseVersion(versionResult.Stdout + "\n" + versionResult.Stderr)
	if actualVersion != expectedVersion {
		return GeneratedBundle{}, fmt.Errorf("OpenWiki version mismatch: found %q, require %q", actualVersion, expectedVersion)
	}

	workspace, err := o.Workspaces.Prepare(ctx, WorkspaceInput{
		DataRoot: input.DataRoot, ProjectID: input.ProjectID, RunID: input.RunID,
		ProjectRoot: input.ProjectRoot, Revision: input.Revision, Manifest: input.ScanManifest,
	})
	if err != nil {
		return GeneratedBundle{}, err
	}
	retainWorkspace := strings.EqualFold(strings.TrimSpace(os.Getenv("NEXUS_RETAIN_KNOWLEDGE_WORKSPACES")), "true")
	if !retainWorkspace {
		defer o.Workspaces.Remove(workspace)
	}
	if input.RestrictToManifest || len(input.ScanManifest) > 0 {
		if err := PruneToManifest(workspace.RepositoryRoot, input.ScanManifest); err != nil {
			return GeneratedBundle{}, err
		}
	}
	if err := ProjectExternalSources(workspace.RepositoryRoot, input.ExternalSources); err != nil {
		return GeneratedBundle{}, err
	}
	if update && !input.Navigation && len(input.ExistingKnowledge) > 0 {
		if err := SeedOpenWiki(workspace.RepositoryRoot, input.ExistingKnowledge); err != nil {
			return GeneratedBundle{}, err
		}
	}
	instructions := BuildInstructions(input)
	if input.Navigation && o.Modular {
		instructions = navigationPlanInstructions(input)
	}
	if err := WriteInstructions(workspace.RepositoryRoot, instructions); err != nil {
		return GeneratedBundle{}, err
	}

	timeout := input.Timeout
	if timeout <= 0 {
		timeout = o.Timeout
	}
	if timeout <= 0 {
		timeout = 60 * time.Minute
	}
	if o.Modular {
		return o.compileByDomain(ctx, input, workspace, expectedVersion, retainWorkspace)
	}
	runCtx, runCancel := context.WithTimeout(ctx, timeout)
	defer runCancel()
	runMode := "--init"
	if update {
		runMode = "--update"
	}
	result, runErr := o.Runner.Run(runCtx, workspace.RepositoryRoot, input.Environment, "openwiki", openWikiCodeArgs(input.Model, runMode, "")...)
	runContextErr := runCtx.Err()
	if runErr != nil {
		if runContextErr == context.DeadlineExceeded {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki timed out after %s: %s", timeout, commandFailureOutput(result, input.Environment))
		}
		return GeneratedBundle{}, fmt.Errorf("OpenWiki failed: %w: %s", runErr, commandFailureOutput(result, input.Environment))
	}
	files, warnings, err := ReadAndNormalizeOpenWiki(workspace.RepositoryRoot, input.KnowledgeRoot)
	if err != nil {
		return GeneratedBundle{}, err
	}
	if input.Navigation {
		if problems := navigationProblems(files, workspace.RepositoryRoot, input.KnowledgeRoot, "", input.ScanManifest); len(problems) > 0 {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki navigation is invalid: %s", strings.Join(problems, "; "))
		}
		if err := renderNavigationFiles(files, input.KnowledgeRoot); err != nil {
			return GeneratedBundle{}, err
		}
		paths := make([]string, 0, len(files))
		for relative := range files {
			paths = append(paths, relative)
		}
		sort.Strings(paths)
		return GeneratedBundle{Navigation: true, Files: files, Paths: paths, Compiler: "openwiki", Version: expectedVersion, Warnings: warnings}, nil
	}
	thin := thinDomainPaths(files, input.KnowledgeRoot)
	aliasRepair := domainAliasRepairPaths(files, input.KnowledgeRoot)
	if len(thin) > 0 || len(aliasRepair) > 0 {
		repairResult, repairErr := o.Runner.Run(
			runCtx,
			workspace.RepositoryRoot,
			input.Environment,
			"openwiki",
			openWikiCodeArgs(input.Model, "--update", domainRepairPrompt(thin, aliasRepair, input.Language))...,
		)
		if repairErr != nil {
			if runCtx.Err() == context.DeadlineExceeded {
				return GeneratedBundle{}, fmt.Errorf("OpenWiki timed out after %s while repairing Domain output: %s", timeout, commandFailureOutput(repairResult, input.Environment))
			}
			return GeneratedBundle{}, fmt.Errorf("OpenWiki Domain repair failed: %w: %s", repairErr, commandFailureOutput(repairResult, input.Environment))
		}
		repairedFiles, repairWarnings, repairReadErr := ReadAndNormalizeOpenWiki(workspace.RepositoryRoot, input.KnowledgeRoot)
		if repairReadErr != nil {
			return GeneratedBundle{}, repairReadErr
		}
		if stillThin := thinDomainPaths(repairedFiles, input.KnowledgeRoot); len(stillThin) > 0 {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki produced thin Domain pages after one repair pass: %s", strings.Join(stillThin, ", "))
		}
		if stillMissingAliases := domainAliasRepairPaths(repairedFiles, input.KnowledgeRoot); len(stillMissingAliases) > 0 {
			return GeneratedBundle{}, fmt.Errorf("OpenWiki produced Domain pages without bilingual routing aliases after one repair pass: %s", strings.Join(stillMissingAliases, ", "))
		}
		files = repairedFiles
		warnings = repairWarnings
		result.Stdout = strings.TrimSpace(result.Stdout + "\n" + repairResult.Stdout)
	}
	paths := make([]string, 0, len(files))
	for relative := range files {
		paths = append(paths, relative)
	}
	sort.Strings(paths)
	workspaceRoot := ""
	if retainWorkspace {
		workspaceRoot = workspace.Root
	}
	return GeneratedBundle{
		Files: files, Paths: paths, Compiler: "openwiki", Version: expectedVersion,
		WorkspaceRoot: workspaceRoot, Output: bounded(result.Stdout, 16000), Warnings: warnings,
	}, nil
}

func openWikiCodeArgs(model, mode, prompt string) []string {
	args := []string{"code", mode, "--print"}
	if model != "" {
		args = append(args, "--modelId", model)
	}
	if prompt != "" {
		args = append(args, prompt)
	}
	return args
}

func parseVersion(output string) string {
	for _, field := range strings.Fields(strings.TrimSpace(output)) {
		field = strings.TrimLeft(field, "vV")
		if field == "" || field[0] < '0' || field[0] > '9' {
			continue
		}
		return strings.TrimRight(field, ",;")
	}
	return ""
}

func redactOutput(output string, environment map[string]string) string {
	return bounded(redactSensitiveOutput(output, environment), 4096)
}

func redactSensitiveOutput(output string, environment map[string]string) string {
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			output = redactEnvironmentValue(output, key, value)
		}
	}
	for key, value := range environment {
		output = redactEnvironmentValue(output, key, value)
	}
	return strings.TrimSpace(output)
}

func redactEnvironmentValue(output, key, value string) string {
	upper := strings.ToUpper(key)
	if value != "" && (strings.Contains(upper, "KEY") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET")) {
		return strings.ReplaceAll(output, value, "[REDACTED]")
	}
	return output
}

func commandFailureOutput(result CommandResult, environment map[string]string) string {
	var parts []string
	if stderr := strings.TrimSpace(result.Stderr); stderr != "" {
		parts = append(parts, "stderr: "+boundedTail(redactSensitiveOutput(stderr, environment), 2048))
	}
	if stdout := strings.TrimSpace(result.Stdout); stdout != "" {
		parts = append(parts, "stdout: "+boundedTail(redactSensitiveOutput(stdout, environment), 2048))
	}
	if len(parts) == 0 {
		return "no command output"
	}
	return strings.Join(parts, "\n")
}

func bounded(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "…"
}

func boundedTail(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return "…" + value[len(value)-max:]
}

type limitedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	original := len(data)
	if b.limit <= 0 {
		return original, nil
	}
	if len(data) >= b.limit {
		b.buffer.Reset()
		_, _ = b.buffer.Write(data[len(data)-b.limit:])
		return original, nil
	}
	if overflow := b.buffer.Len() + len(data) - b.limit; overflow > 0 {
		remaining := append([]byte(nil), b.buffer.Bytes()[overflow:]...)
		b.buffer.Reset()
		_, _ = b.buffer.Write(remaining)
	}
	_, _ = b.buffer.Write(data)
	return original, nil
}

func (b *limitedBuffer) String() string {
	return b.buffer.String()
}
