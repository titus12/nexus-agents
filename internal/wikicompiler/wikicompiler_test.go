package wikicompiler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeCommandRunner struct {
	version   CommandResult
	run       CommandResult
	runErr    error
	onRun     func(directory string)
	onCommand func(args []string)
}

func (f fakeCommandRunner) Run(ctx context.Context, directory string, environment map[string]string, name string, args ...string) (CommandResult, error) {
	if len(args) == 1 && args[0] == "--help" {
		return f.version, nil
	}
	if f.onCommand != nil {
		f.onCommand(append([]string(nil), args...))
	}
	if f.onRun != nil {
		f.onRun(directory)
	}
	return f.run, f.runErr
}

func TestBuildInstructionsUsesConfiguredLanguageAndRequiresBilingualAliases(t *testing.T) {
	instructions := BuildInstructions(CompileInput{Revision: "abc123", Language: "zh-CN"})
	for _, expected := range []string{
		"Write titles, descriptions, and explanatory prose in `zh-CN`",
		"both Chinese and English routing aliases",
		"`routing.aliases.zh` and `routing.aliases.en`",
	} {
		if !strings.Contains(instructions, expected) {
			t.Fatalf("instructions are missing %q:\n%s", expected, instructions)
		}
	}
}

func TestOpenWikiRunsInSnapshotAndNormalizesOnlyOpenWiki(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "README.md", "# Repo\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	openWiki := &OpenWiki{
		Version: "0.3.3", Timeout: time.Second, Workspaces: &WorkspaceManager{},
		Runner: fakeCommandRunner{
			version: CommandResult{Stdout: "openwiki v0.3.3"},
			onRun: func(directory string) {
				writeFile(t, directory, "AGENTS.md", "side effect")
				writeFile(t, directory, "openwiki/index.md", "---\ntype: Documentation Index\ntitle: OpenWiki\n---\n# Index\n")
				writeFile(t, directory, "openwiki/domain/auth.md", "---\ntype: Architecture Overview\ntitle: Auth\ndescription: auth\nresource: internal/auth/service.go\ntags: [auth]\n---\n# Auth\n\nUseful auth knowledge from `openwiki/INSTRUCTIONS.md`. The authentication capability owns request identity validation, token parsing, authorization boundaries, and failure responses. Its implementation starts in `internal/auth/service.go`, is called by the HTTP middleware, and must not expose credentials in logs. Changes require focused unit tests, HTTP integration tests, and verification of the related session-management capability. Related Domains should be linked explicitly when their contracts depend on authenticated identity.\n")
				authPath := filepath.Join(directory, "openwiki", "domain", "auth.md")
				authData, err := os.ReadFile(authPath)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, directory, "openwiki/domain/auth.md", strings.Replace(
					string(authData),
					"tags: [auth]\n",
					"tags: [auth]\nrouting:\n  aliases:\n    zh: [\u8ba4\u8bc1]\n    en: [authentication]\n",
					1,
				))
			},
		},
	}
	dataRoot := t.TempDir()
	bundle, err := openWiki.Initialize(context.Background(), CompileInput{
		ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD",
		DataRoot: dataRoot, KnowledgeRoot: "KnowledgeBase/project",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Files["KnowledgeBase/project/index.md"]; !ok {
		t.Fatalf("paths = %#v", bundle.Paths)
	}
	if strings.HasPrefix(string(bundle.Files["KnowledgeBase/project/index.md"]), "---") {
		t.Fatal("reserved index frontmatter was not removed")
	}
	if !strings.Contains(string(bundle.Files["KnowledgeBase/project/index.md"]), "(domains/auth/index.md)") {
		t.Fatalf("project index did not become a domain resolver:\n%s", bundle.Files["KnowledgeBase/project/index.md"])
	}
	if _, ok := bundle.Files["AGENTS.md"]; ok {
		t.Fatal("OpenWiki side effect escaped output boundary")
	}
	if bundle.WorkspaceRoot != "" {
		t.Fatalf("workspace should not be retained by default: %s", bundle.WorkspaceRoot)
	}
	if _, err := os.Stat(filepath.Join(dataRoot, "p", "workspaces", "r")); !os.IsNotExist(err) {
		t.Fatalf("workspace was not cleaned after compilation: %v", err)
	}
	AnnotateProvenance(bundle.Files, "abc123", "0.3.3")
	auth := string(bundle.Files["KnowledgeBase/project/domains/auth/index.md"])
	for _, expected := range []string{
		"type: Domain",
		"resource: KnowledgeBase/project/domains/auth/index.md",
		"sourcePaths: [internal/auth/service.go]",
		"timestamp:",
		"managedBy: openwiki",
		"sourceRevision: abc123",
	} {
		if !strings.Contains(auth, expected) {
			t.Fatalf("generated knowledge is missing %q:\n%s", expected, auth)
		}
	}
	if strings.Contains(auth, "resource: internal/auth/service.go") {
		t.Fatalf("generated provenance was not added:\n%s", auth)
	}
	if strings.Contains(auth, "INSTRUCTIONS.md") || !strings.Contains(auth, "Nexus-selected committed source snapshot") {
		t.Fatalf("run-control document reference escaped normalization:\n%s", auth)
	}
}

func TestOpenWikiRewritesFlatDomainLinks(t *testing.T) {
	root := t.TempDir()
	openWikiRoot := filepath.Join(root, "openwiki")
	writeFile(t, root, "openwiki/index.md", "# Project\n\n[Routing](api-routing.md)\n")
	writeFile(t, root, "openwiki/domains/index.md", "# Directories\n\n- [Routing](api-routing/)\n")
	writeFile(t, root, "openwiki/api-routing.md", "---\ntype: Routing\ntitle: Model Routing\ndescription: Routes models.\nresource: internal/router.go\ntags: [routing]\n---\n# Routing\n\nSee [Workflows](workflow.md).\n")
	writeFile(t, root, "openwiki/workflow.md", "---\ntype: Workflow\ntitle: Workflow Evaluation\ndescription: Evaluates workflows.\nresource: internal/workflow.go\ntags: [workflow]\n---\n# Workflow\n\nSee [Routing](api-routing.md).\n")
	if _, err := os.Stat(openWikiRoot); err != nil {
		t.Fatal(err)
	}
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	routingPath := "KnowledgeBase/project/domains/api-routing/index.md"
	workflowPath := "KnowledgeBase/project/domains/workflow/index.md"
	if _, ok := files[routingPath]; !ok {
		t.Fatalf("missing routing domain: %#v", files)
	}
	if _, ok := files[workflowPath]; !ok {
		t.Fatalf("missing workflow domain: %#v", files)
	}
	if _, ok := files["KnowledgeBase/project/domains/index/index.md"]; ok {
		t.Fatal("OpenWiki domains/index.md must not become a fake Domain")
	}
	if !strings.Contains(string(files[routingPath]), "../workflow/index.md") {
		t.Fatalf("flat cross-domain link was not rewritten:\n%s", files[routingPath])
	}
}

func TestOpenWikiRepairsThinDomainPages(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "README.md", "# Repo\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	runCalls := 0
	openWiki := &OpenWiki{
		Version: "0.3.3", Timeout: 2 * time.Second, Workspaces: &WorkspaceManager{},
		Runner: fakeCommandRunner{
			version: CommandResult{Stdout: "openwiki v0.3.3"},
			onRun: func(directory string) {
				runCalls++
				writeFile(t, directory, "openwiki/index.md", "# Domains\n")
				writeFile(t, directory, "openwiki/domains/model-routing/index.md", "---\ntype: Documentation Index\ntitle: Model Routing\ndescription: Files and subdirectories in Model Routing.\n---\n")
				if runCalls == 1 {
					return
				}
				writeFile(t, directory, "openwiki/domains/model-routing/domain.md", "---\ntype: Domain\ntitle: Model Routing\ndescription: Routes Codex model traffic.\nresource: internal/codexrouter/router.go\ntags: [routing]\ntimestamp: 2026-07-19T00:00:00Z\n---\n# Model Routing\n\nModel routing owns provider selection, protocol conversion, session telemetry, and the `/proxy/codex` entrypoint. Source facts come from `internal/codexrouter/router.go`, `convert.go`, and `internal/httpapi/server.go`. Changes require router and HTTP API tests, and related workflow evaluation behavior must be reviewed.\n")
				domainPath := filepath.Join(directory, "openwiki", "domains", "model-routing", "domain.md")
				domainData, err := os.ReadFile(domainPath)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, directory, "openwiki/domains/model-routing/domain.md", strings.Replace(
					string(domainData),
					"timestamp: 2026-07-19T00:00:00Z\n",
					"timestamp: 2026-07-19T00:00:00Z\nrouting:\n  aliases:\n    zh: [\u6a21\u578b\u8def\u7531]\n    en: [model routing]\n",
					1,
				))
			},
		},
	}
	bundle, err := openWiki.Initialize(context.Background(), CompileInput{
		ProjectID: "p", RunID: "domain-repair", ProjectRoot: project, Revision: "HEAD",
		DataRoot: t.TempDir(), KnowledgeRoot: "KnowledgeBase/project",
	})
	if err != nil {
		t.Fatal(err)
	}
	if runCalls != 2 {
		t.Fatalf("expected one generation and one repair call, got %d", runCalls)
	}
	domain := string(bundle.Files["KnowledgeBase/project/domains/model-routing/index.md"])
	if strings.Contains(strings.ToLower(domain), "files and subdirectories") || len(domain) < 500 {
		t.Fatalf("thin Domain page was not repaired:\n%s", domain)
	}
}

func TestOpenWikiRepairsMissingBilingualDomainAliases(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "README.md", "# Repo\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	runCalls := 0
	var repairPrompt string
	openWiki := &OpenWiki{
		Version: "0.3.3", Timeout: 2 * time.Second, Workspaces: &WorkspaceManager{},
		Runner: fakeCommandRunner{
			version: CommandResult{Stdout: "openwiki v0.3.3"},
			onCommand: func(args []string) {
				if len(args) > 0 {
					repairPrompt = args[len(args)-1]
				}
			},
			onRun: func(directory string) {
				runCalls++
				writeFile(t, directory, "openwiki/index.md", "# Domains\n")
				aliases := "    en: [identity admission]\n"
				if runCalls > 1 {
					aliases = "    zh: [\u8eab\u4efd\u8ba4\u8bc1, \u73a9\u5bb6\u51c6\u5165]\n    en: [identity admission]\n"
				}
				body := strings.Repeat("This capability owns platform identity validation, account lifecycle, player admission, server selection, token creation, access control, integration boundaries, and focused verification paths. ", 3)
				writeFile(t, directory, "openwiki/domains/identity-admission/domain.md", "---\ntype: Domain\ntitle: Identity and player admission\ndescription: Owns player identity and admission.\nresource: internal/auth/service.go\ntags: [identity]\ntimestamp: 2026-07-24T00:00:00+08:00\nrouting:\n  aliases:\n"+aliases+"---\n# Identity and player admission\n\n"+body+"\n")
			},
		},
	}
	bundle, err := openWiki.Initialize(context.Background(), CompileInput{
		ProjectID: "p", RunID: "alias-repair", ProjectRoot: project, Revision: "HEAD",
		DataRoot: t.TempDir(), KnowledgeRoot: "KnowledgeBase/project", Language: "zh-CN",
	})
	if err != nil {
		t.Fatal(err)
	}
	if runCalls != 2 {
		t.Fatalf("expected one generation and one alias repair call, got %d", runCalls)
	}
	if !strings.Contains(repairPrompt, "routing.aliases.zh") || !strings.Contains(repairPrompt, "domains/identity-admission/domain.md") {
		t.Fatalf("repair prompt did not request bilingual aliases:\n%s", repairPrompt)
	}
	fm, _, ok := ParseFrontmatter(string(bundle.Files["KnowledgeBase/project/domains/identity-admission/index.md"]))
	if !ok || len(fm.Routing.Aliases.ZH) == 0 || len(fm.Routing.Aliases.EN) == 0 {
		t.Fatalf("bilingual aliases were not repaired: %#v", fm.Routing.Aliases)
	}
	if len(bundle.Warnings) != 0 {
		t.Fatalf("successful alias repair should not create proposal warnings: %#v", bundle.Warnings)
	}
}

func TestOpenWikiPromotesDomainDocumentAndIgnoresGeneratedDirectoryIndex(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/index.md", "---\ntype: Documentation Index\ntitle: OpenWiki\ndescription: Files and subdirectories in OpenWiki.\n---\n# Directories\n")
	writeFile(t, root, "openwiki/domains/auth/index.md", "---\ntype: Documentation Index\ntitle: Auth\ndescription: Files and subdirectories in Auth.\n---\n")
	writeFile(t, root, "openwiki/domains/auth/domain.md", "---\ntype: Domain\ntitle: Authentication\ndescription: Owns request identity and authorization boundaries.\nresource: internal/auth/service.go\ntags: [auth]\n---\n# Authentication\n\nAuthentication owns request identity validation, authorization boundaries, token parsing, middleware integration, and failure behavior. The implementation starts in `internal/auth/service.go`, coordinates with session management, and is verified by focused unit tests plus HTTP integration tests.\n")
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	domainPath := "KnowledgeBase/project/domains/auth/index.md"
	domain := string(files[domainPath])
	if !strings.Contains(domain, "# Authentication") || strings.Contains(strings.ToLower(domain), "files and subdirectories") {
		t.Fatalf("Domain document was not promoted over generated index:\n%s", domain)
	}
	if _, exists := files["KnowledgeBase/project/domains/auth/domain.md"]; exists {
		t.Fatalf("Domain source file should be promoted to %s", domainPath)
	}
}

func TestOpenWikiAddsDeterministicDomainRoutingAliases(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/index.md", "# Domains\n")
	writeFile(t, root, "openwiki/domains/event-system/domain.md", "---\ntype: Domain\ntitle: 事件系统 EventCenter\ndescription: Owns in-process event dispatch.\nresource: Packages/com.dotdot.event-center/Runtime/EventCenter.cs\ntags: [events, unity]\ntimestamp: 2026-07-24T00:00:00+08:00\n---\n# 事件系统\n\nEventCenter owns synchronous event dispatch, listener registration, diagnostics, and related verification guidance.\n")
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	domainPath := "KnowledgeBase/project/domains/event-system/index.md"
	domain := string(files[domainPath])
	fm, _, ok := ParseFrontmatter(domain)
	if !ok {
		t.Fatalf("normalized Domain is missing frontmatter:\n%s", domain)
	}
	if len(fm.Routing.Aliases.ZH) == 0 || fm.Routing.Aliases.ZH[0] != "事件系统 EventCenter" {
		t.Fatalf("unexpected zh routing aliases: %#v\n%s", fm.Routing.Aliases.ZH, domain)
	}
	if !containsStringValue(fm.Routing.Aliases.EN, "event system") || !containsStringValue(fm.Routing.Aliases.EN, "EventCenter") {
		t.Fatalf("unexpected en routing aliases: %#v\n%s", fm.Routing.Aliases.EN, domain)
	}
}

func TestOpenWikiDoesNotReportSafeNormalizationAsWarnings(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/index.md", "---\ntype: Documentation Index\ntitle: OpenWiki\n---\n# Domains\n")
	writeFile(t, root, "openwiki/domains/event-system/domain.md", "---\ntype: Domain\ntitle: \u4e8b\u4ef6\u7cfb\u7edf EventCenter\ndescription: Owns in-process event dispatch.\nresource: internal/eventcenter/service.go\ntags: [events]\n---\n# Event System\n\n"+strings.Repeat("EventCenter owns listener registration, synchronous dispatch, diagnostics, integration boundaries, compatibility cautions, and focused verification paths. ", 3)+"\n")
	files, warnings, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("safe timestamp/frontmatter normalization should not create proposal warnings: %#v", warnings)
	}
	domain := string(files["KnowledgeBase/project/domains/event-system/index.md"])
	if !strings.Contains(domain, "timestamp:") {
		t.Fatalf("missing timestamp was not normalized:\n%s", domain)
	}
	if strings.HasPrefix(string(files["KnowledgeBase/project/index.md"]), "---") {
		t.Fatalf("reserved index frontmatter was not removed:\n%s", files["KnowledgeBase/project/index.md"])
	}
}

func TestOpenWikiFillsMissingBilingualAliasLanguageDeterministically(t *testing.T) {
	for _, test := range []struct {
		name    string
		aliases string
	}{
		{name: "zh only", aliases: "    zh: [事件总线]\n"},
		{name: "empty zh with en", aliases: "    zh: []\n    en: [EventCenter]\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "openwiki/index.md", "# Domains\n")
			writeFile(t, root, "openwiki/domains/event-system/domain.md", "---\ntype: Domain\ntitle: 事件系统\ndescription: Owns in-process event dispatch.\nresource: Packages/com.dotdot.event-center/Runtime/EventCenter.cs\ntags: [events, unity]\ntimestamp: 2026-07-24T00:00:00+08:00\nrouting:\n  aliases:\n"+test.aliases+"---\n# 事件系统\n\nEventCenter owns synchronous event dispatch, listener registration, diagnostics, and related verification guidance.\n")
			files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
			if err != nil {
				t.Fatal(err)
			}
			domain := string(files["KnowledgeBase/project/domains/event-system/index.md"])
			fm, _, ok := ParseFrontmatter(domain)
			if !ok || !hasChineseRoutingAlias(fm.Routing.Aliases) || !hasEnglishRoutingAlias(fm.Routing.Aliases) {
				t.Fatalf("missing language was not filled deterministically: %#v\n%s", fm.Routing.Aliases, domain)
			}
			if test.name == "zh only" && (len(fm.Routing.Aliases.ZH) != 1 || fm.Routing.Aliases.ZH[0] != "事件总线") {
				t.Fatalf("explicit zh aliases were not preserved: %#v\n%s", fm.Routing.Aliases, domain)
			}
			if strings.Count(domain, "\nrouting:\n") != 1 {
				t.Fatalf("routing metadata was duplicated:\n%s", domain)
			}
		})
	}

	t.Run("english title with chinese description", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, root, "openwiki/index.md", "# Domains\n")
		writeFile(t, root, "openwiki/domains/sdk-architecture/domain.md", "---\ntype: Domain\ntitle: SDK Architecture\ndescription: SDK 架构职责与集成边界。统一入口与配置。\nresource: Packages/com.centurygame.rtc.sdk/Runtime\ntags: [sdk]\ntimestamp: 2026-07-24T00:00:00+08:00\nrouting:\n  aliases:\n    en: [SDK architecture]\n---\n# SDK Architecture\n\nThe SDK owns client entrypoints, configuration surfaces, integration boundaries, compatibility cautions, and focused verification paths.\n")
		files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
		if err != nil {
			t.Fatal(err)
		}
		domain := string(files["KnowledgeBase/project/domains/sdk-architecture/index.md"])
		fm, _, ok := ParseFrontmatter(domain)
		if !ok || !hasChineseRoutingAlias(fm.Routing.Aliases) || !hasEnglishRoutingAlias(fm.Routing.Aliases) {
			t.Fatalf("chinese description aliases were not derived: %#v\n%s", fm.Routing.Aliases, domain)
		}
	})
}

func TestOpenWikiPreservesExplicitDomainRoutingAliases(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/index.md", "# Domains\n")
	writeFile(t, root, "openwiki/domains/event-system/domain.md", "---\ntype: Domain\ntitle: 事件系统\ndescription: Owns in-process event dispatch.\nresource: Packages/com.dotdot.event-center/Runtime/EventCenter.cs\ntags: [events, unity]\ntimestamp: 2026-07-24T00:00:00+08:00\nrouting:\n  aliases:\n    zh: [事件总线]\n    en: [EventCenter]\n---\n# 事件系统\n\nEventCenter owns synchronous event dispatch, listener registration, diagnostics, and related verification guidance.\n")
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	domain := string(files["KnowledgeBase/project/domains/event-system/index.md"])
	if strings.Count(domain, "\nrouting:\n") != 1 {
		t.Fatalf("explicit routing metadata was duplicated:\n%s", domain)
	}
	fm, _, ok := ParseFrontmatter(domain)
	if !ok || len(fm.Routing.Aliases.ZH) != 1 || fm.Routing.Aliases.ZH[0] != "事件总线" ||
		len(fm.Routing.Aliases.EN) != 1 || fm.Routing.Aliases.EN[0] != "EventCenter" {
		t.Fatalf("explicit aliases were not preserved: %#v\n%s", fm.Routing.Aliases, domain)
	}
}

func TestOpenWikiPreservesBlockListDomainRoutingAliases(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/index.md", "# Domains\n")
	writeFile(t, root, "openwiki/domains/account-authentication/domain.md", "---\ntype: Domain\ntitle: Account authentication\ndescription: Authorizes platform accounts.\nresource: Assets/EntrixAuth.cs\ntags:\n  - identity\ntimestamp: 2026-11-11T02:37:40Z\nrouting:\n  aliases:\n    zh:\n      - 账号认证\n      - 登录渠道切换\n    en:\n      - account authentication\n      - authentication channel switching\n---\n# Account authentication\n\nEntrixAuth authorizes platform and channel-based accounts, keeps the active UID and token, and reports experiment assignments after successful authorization.\n")
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	domain := string(files["KnowledgeBase/project/domains/account-authentication/index.md"])
	fm, _, ok := ParseFrontmatter(domain)
	if !ok || len(fm.Routing.Aliases.ZH) != 2 || len(fm.Routing.Aliases.EN) != 2 {
		t.Fatalf("block-list aliases were not preserved: %#v\n%s", fm.Routing.Aliases, domain)
	}
}

func TestOpenWikiReplacesEmptyDomainRoutingAliasesWithoutDroppingKeywords(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/index.md", "# Domains\n")
	writeFile(t, root, "openwiki/domains/event-system/domain.md", "---\ntype: Domain\ntitle: 事件系统 EventCenter\ndescription: Owns in-process event dispatch.\nresource: Packages/com.dotdot.event-center/Runtime/EventCenter.cs\ntags: [events, unity]\ntimestamp: 2026-07-24T00:00:00+08:00\nrouting:\n  aliases:\n    zh: []\n    en: []\n  keywords:\n    en: [dispatch]\n---\n# 事件系统\n\nEventCenter owns synchronous event dispatch, listener registration, diagnostics, and related verification guidance.\n")
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	domain := string(files["KnowledgeBase/project/domains/event-system/index.md"])
	fm, _, ok := ParseFrontmatter(domain)
	if !ok || len(fm.Routing.Aliases.ZH) == 0 || len(fm.Routing.Aliases.EN) == 0 {
		t.Fatalf("empty aliases were not replaced: %#v\n%s", fm.Routing.Aliases, domain)
	}
	if len(fm.Routing.Keywords.EN) != 1 || fm.Routing.Keywords.EN[0] != "dispatch" {
		t.Fatalf("routing keywords were not preserved: %#v\n%s", fm.Routing.Keywords, domain)
	}
}

func TestOpenWikiUsesInitForInitializeAndUpdateForUpdate(t *testing.T) {
	for _, test := range []struct {
		name     string
		update   bool
		expected string
	}{
		{name: "initialize", expected: "--init"},
		{name: "update", update: true, expected: "--update"},
	} {
		t.Run(test.name, func(t *testing.T) {
			project := initRepository(t)
			writeFile(t, project, "README.md", "# Repo\n")
			runGit(t, project, "add", ".")
			runGit(t, project, "commit", "-m", "initial")
			var commandArgs []string
			openWiki := &OpenWiki{
				Version: "0.3.3", Timeout: time.Second, Workspaces: &WorkspaceManager{},
				Runner: fakeCommandRunner{
					version: CommandResult{Stdout: "openwiki v0.3.3"},
					onCommand: func(args []string) {
						commandArgs = args
					},
					onRun: func(directory string) {
						writeFile(t, directory, "openwiki/index.md", "# Domains\n")
					},
				},
			}
			input := CompileInput{
				ProjectID: "p", RunID: test.name, ProjectRoot: project, Revision: "HEAD",
				DataRoot: t.TempDir(), KnowledgeRoot: "KnowledgeBase/project",
			}
			var err error
			if test.update {
				_, err = openWiki.Update(context.Background(), input)
			} else {
				_, err = openWiki.Initialize(context.Background(), input)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !containsArgument(commandArgs, test.expected) {
				t.Fatalf("command args = %v, expected %s", commandArgs, test.expected)
			}
			unexpected := "--update"
			if test.update {
				unexpected = "--init"
			}
			if containsArgument(commandArgs, unexpected) {
				t.Fatalf("command args = %v, did not expect %s", commandArgs, unexpected)
			}
		})
	}
}

func TestOpenWikiRedactsSecretsOnFailure(t *testing.T) {
	t.Setenv("OPENWIKI_TEST_TOKEN", "inherited-secret-value")
	project := initRepository(t)
	writeFile(t, project, "README.md", "# Repo\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	openWiki := &OpenWiki{
		Version: "0.3.3", Workspaces: &WorkspaceManager{},
		Runner: fakeCommandRunner{
			version: CommandResult{Stdout: "0.3.3"},
			run:     CommandResult{Stdout: "provider rejected inherited-secret-value", Stderr: "bad token secret-value"},
			runErr:  errors.New("exit 1"),
		},
	}
	_, err := openWiki.Initialize(context.Background(), CompileInput{
		ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD",
		DataRoot: t.TempDir(), Environment: map[string]string{"OPENAI_API_KEY": "secret-value"},
	})
	if err == nil || strings.Contains(err.Error(), "secret-value") || strings.Contains(err.Error(), "inherited-secret-value") {
		t.Fatalf("error was not safely redacted: %v", err)
	}
	if strings.Contains(err.Error(), "timed out") {
		t.Fatalf("ordinary compiler failure was incorrectly reported as a timeout: %v", err)
	}
	if !strings.Contains(err.Error(), "provider rejected [REDACTED]") {
		t.Fatalf("stdout failure details were not preserved: %v", err)
	}
}

func containsArgument(args []string, expected string) bool {
	for _, arg := range args {
		if arg == expected {
			return true
		}
	}
	return false
}

func containsStringValue(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func initRepository(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init")
	runGit(t, root, "config", "user.email", "nexus@example.test")
	runGit(t, root, "config", "user.name", "Nexus Test")
	return root
}

func writeFile(t *testing.T, root, relative, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func TestChunkPathArgsRespectsBudget(t *testing.T) {
	var paths []string
	for i := 0; i < 5; i++ {
		paths = append(paths, "aaaaaaaa") // cost 9 each
	}
	batches := chunkPathArgs(paths, 20)
	if len(batches) != 3 || len(batches[0]) != 2 || len(batches[1]) != 2 || len(batches[2]) != 1 {
		t.Fatalf("batches = %#v", batches)
	}
	batches = chunkPathArgs([]string{strings.Repeat("x", 50)}, 10)
	if len(batches) != 1 || len(batches[0]) != 1 {
		t.Fatalf("oversized path must form its own batch: %#v", batches)
	}
	if batches := chunkPathArgs(nil, 10); len(batches) != 0 {
		t.Fatalf("empty manifest batches = %#v", batches)
	}
}

func TestWorkspacePrepareChunksLargeManifests(t *testing.T) {
	root := initRepository(t)
	var manifest []string
	for i := 0; i < 1200; i++ {
		relative := fmt.Sprintf("src/module_%03d/file_with_a_reasonably_long_name_%03d.go", i, i)
		writeFile(t, root, relative, "package module\n")
		manifest = append(manifest, relative)
	}
	writeFile(t, root, "NOTES.md", "not in the manifest\n")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-m", "initial")

	manager := WorkspaceManager{}
	workspace, err := manager.Prepare(context.Background(), WorkspaceInput{
		DataRoot: t.TempDir(), ProjectID: "demo", RunID: "run-1",
		ProjectRoot: root, Revision: "HEAD", Manifest: manifest,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Remove(workspace)
	for _, relative := range []string{manifest[0], manifest[len(manifest)-1]} {
		if _, err := os.Stat(filepath.Join(workspace.RepositoryRoot, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("manifest file %s missing: %v", relative, err)
		}
	}
	if _, err := os.Stat(filepath.Join(workspace.RepositoryRoot, "NOTES.md")); err == nil {
		t.Fatal("files outside the manifest must not be extracted")
	}
	leftovers, err := filepath.Glob(filepath.Join(workspace.Root, "*.tar"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary archives not cleaned up: %#v (%v)", leftovers, err)
	}
}

func TestWorkspacePrepareSkipsUntrackedManifestPaths(t *testing.T) {
	root := initRepository(t)
	writeFile(t, root, "src/app.go", "package src\n")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-m", "initial")
	// Present on disk, but never committed: archiving it by pathspec would fail
	// the whole batch.
	writeFile(t, root, "src/untracked.go", "package src\n")

	manager := WorkspaceManager{}
	workspace, err := manager.Prepare(context.Background(), WorkspaceInput{
		DataRoot: t.TempDir(), ProjectID: "demo", RunID: "run-2",
		ProjectRoot: root, Revision: "HEAD",
		Manifest: []string{"src/app.go", "src/untracked.go"},
	})
	if err != nil {
		t.Fatalf("prepare with untracked manifest path: %v", err)
	}
	defer manager.Remove(workspace)
	if _, err := os.Stat(filepath.Join(workspace.RepositoryRoot, "src", "app.go")); err != nil {
		t.Fatalf("tracked manifest file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace.RepositoryRoot, "src", "untracked.go")); !os.IsNotExist(err) {
		t.Fatalf("untracked file should not be archived: %v", err)
	}
}

type funcCommandRunner func(directory string, args []string) (CommandResult, error)

func (f funcCommandRunner) Run(ctx context.Context, directory string, environment map[string]string, name string, args ...string) (CommandResult, error) {
	if len(args) == 1 && args[0] == "--help" {
		return CommandResult{Stdout: "openwiki v0.3.3"}, nil
	}
	return f(directory, args)
}

func modularDomainPage(title, zh, en string) string {
	return modularDomainPageWithBody(title, zh, en, "# "+title+"\n\n"+
		title+" owns its entrypoints, state, and verification. Source facts come from `internal/x.go`, the HTTP handlers, and the storage layer. Changes require focused unit tests, integration tests for the HTTP boundary, and review of the related capabilities that depend on its contracts. Failure responses must not leak credentials, and every public entrypoint is documented alongside its owner.\n\n"+
		"## "+strings.Join(requiredDomainSections, "\n\nNone found.\n\n## ")+"\n\nNone found.\n")
}

func modularDomainPageWithBody(title, zh, en, body string) string {
	return "---\ntype: Domain\ntitle: " + title + "\ndescription: " + title + " capability.\nresource: internal/x.go\ntags: [x]\ntimestamp: 2026-07-19T00:00:00Z\nrouting:\n  aliases:\n    zh: [" + zh + "]\n    en: [" + en + "]\n---\n" + body
}

func TestMissingDomainSections(t *testing.T) {
	if missing := missingDomainSections("## Responsibility and boundary\n\nx\n\n## constraints\n"); len(missing) != len(requiredDomainSections)-2 {
		t.Fatalf("headings must match case-insensitively, missing = %v", missing)
	}
	if missing := missingDomainSections(strings.Join(requiredDomainSections, "\n")); len(missing) != len(requiredDomainSections) {
		t.Fatalf("headings need the level-two marker, missing = %v", missing)
	}
}

func TestOpenWikiModularRepairsMissingDomainSections(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "a.go", "package a\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	flat := modularDomainPageWithBody("Alpha", "阿尔法", "alpha", "# Alpha\n\n"+strings.Repeat("Alpha owns its entrypoints and state. ", 12)+"\n")
	repaired := false
	runner := funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		prompt := args[len(args)-1]
		switch {
		case strings.HasPrefix(prompt, "Planning pass only"):
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"alpha","title":"Alpha","summary":"a","paths":["a.go"]}]}`)
		case strings.Contains(prompt, "Repair Domain page structure"):
			repaired = true
			writeFile(t, directory, "openwiki/domains/alpha/domain.md", modularDomainPage("Alpha", "阿尔法", "alpha"))
		default:
			writeFile(t, directory, "openwiki/domains/alpha/domain.md", flat)
		}
		return CommandResult{}, nil
	})
	openWiki := &OpenWiki{Version: "0.3.3", Timeout: time.Minute, Workspaces: &WorkspaceManager{}, Runner: runner, Modular: true, RetryDelay: time.Millisecond}
	bundle, err := openWiki.Initialize(context.Background(), CompileInput{
		ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD", DataRoot: t.TempDir(),
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"a.go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !repaired {
		t.Fatal("a page without the required sections must trigger the structure repair pass")
	}
	if got := string(bundle.Files["KnowledgeBase/project/domains/alpha/index.md"]); !strings.Contains(got, "## Change guide") {
		t.Fatalf("repaired page lacks the Change guide section:\n%s", got)
	}
}

func TestOpenWikiModularGeneratesDomainsAndResumesFromCache(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "a.go", "package a\n")
	writeFile(t, project, "b.go", "package b\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	dataRoot := t.TempDir()
	planCalls := 0
	domainCalls := map[string]int{}
	failBeta := true
	runner := funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		prompt := args[len(args)-1]
		switch {
		case strings.HasPrefix(prompt, "Planning pass only"):
			planCalls++
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"alpha","title":"Alpha","summary":"a","paths":["a.go"]},{"slug":"beta","title":"Beta","summary":"b","paths":["b.go","not-in-manifest.go"]},{"slug":"index","title":"bad"}]}`)
		case strings.Contains(prompt, "Domain slug: alpha"):
			domainCalls["alpha"]++
			writeFile(t, directory, "openwiki/domains/alpha/domain.md", modularDomainPage("Alpha", "阿尔法", "alpha"))
		case strings.Contains(prompt, "Domain slug: beta"):
			domainCalls["beta"]++
			if failBeta {
				return CommandResult{Stderr: "upstream overloaded"}, errors.New("exit status 1")
			}
			writeFile(t, directory, "openwiki/domains/beta/domain.md", modularDomainPage("Beta", "贝塔", "beta"))
		default:
			t.Fatalf("unexpected prompt: %s", prompt)
		}
		return CommandResult{}, nil
	})
	openWiki := &OpenWiki{Version: "0.3.3", Timeout: time.Minute, Workspaces: &WorkspaceManager{}, Runner: runner, Modular: true, RetryDelay: time.Millisecond}
	var messages []string
	input := CompileInput{
		ProjectID: "p", RunID: "r1", ProjectRoot: project, Revision: "HEAD", DataRoot: dataRoot,
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"a.go", "b.go"},
		Progress: func(done, total int, message string) {
			messages = append(messages, fmt.Sprintf("%d/%d %s", done, total, message))
		},
	}
	if _, err := openWiki.Initialize(context.Background(), input); err == nil || !strings.Contains(err.Error(), "domain beta") || !strings.Contains(err.Error(), "upstream overloaded") {
		t.Fatalf("expected a beta failure that keeps the command output, got %v", err)
	}
	failBeta = false
	input.RunID = "r2"
	bundle, err := openWiki.Initialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if planCalls != 1 || domainCalls["alpha"] != 1 || domainCalls["beta"] != 1+maxTransientRetries+1 {
		t.Fatalf("resume should reuse plan and finished domains: plan=%d calls=%v", planCalls, domainCalls)
	}
	for _, path := range []string{"KnowledgeBase/project/domains/alpha/index.md", "KnowledgeBase/project/domains/beta/index.md"} {
		if _, ok := bundle.Files[path]; !ok {
			t.Fatalf("missing %s in %v", path, bundle.Paths)
		}
	}
	if len(messages) == 0 || !strings.Contains(strings.Join(messages, "\n"), "2/2") {
		t.Fatalf("progress was not reported: %v", messages)
	}
}

func TestParseDomainPlanFiltersUnsafeEntries(t *testing.T) {
	plan, err := parseDomainPlan([]byte(`{"domains":[{"slug":"Good Slug"},{"slug":"domains"},{"slug":"ok","paths":["a.go","../x"]},{"slug":"ok"}]}`), []string{"a.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Domains) != 1 || plan.Domains[0].Slug != "ok" || len(plan.Domains[0].Paths) != 1 {
		t.Fatalf("plan = %#v", plan)
	}
	if _, err := parseDomainPlan([]byte(`{"domains":[]}`), nil); err == nil {
		t.Fatal("empty plan must be rejected")
	}
}

func TestParseDomainPlanKeepsEveryDomain(t *testing.T) {
	const count = 20
	planned := make([]string, 0, count)
	manifest := make([]string, 0, count)
	for index := 0; index < count; index++ {
		planned = append(planned, fmt.Sprintf(`{"slug":"capability-%d","paths":["file-%d.go"]}`, index, index))
		manifest = append(manifest, fmt.Sprintf("file-%d.go", index))
	}
	plan, err := parseDomainPlan([]byte(`{"domains":[`+strings.Join(planned, ",")+`]}`), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Domains) != count {
		t.Fatalf("parseDomainPlan kept %d of %d Domains", len(plan.Domains), count)
	}
}

func TestPlanPromptDoesNotCapDomainCount(t *testing.T) {
	prompt := planPrompt(nil)
	if strings.Contains(prompt, "between 3 and") {
		t.Fatalf("plan prompt still caps the number of Domains:\n%s", prompt)
	}
	if !strings.Contains(prompt, "no fixed count") {
		t.Fatalf("plan prompt does not say the Domain count is open:\n%s", prompt)
	}
}

func TestNormalizeIgnoresFrontmatterlessDirectoryIndex(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/domains/auth/domain.md", modularDomainPage("Auth", "认证", "auth"))
	writeFile(t, root, "openwiki/domains/auth/index.md", "# Files\n\n- [Auth](domain.md) - Auth capability.\n")
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["KnowledgeBase/project/domains/auth/index.md"]), "owns its entrypoints") {
		t.Fatalf("canonical Domain page was replaced by the generated listing:\n%s", files["KnowledgeBase/project/domains/auth/index.md"])
	}
	if isPlainDirectoryListing("# Files\n\nSome prose that is real knowledge.\n") {
		t.Fatal("a page with prose must not be treated as a directory listing")
	}
}

func TestOpenWikiModularScopesInstructionsRemovesStrayDomainsAndRetries(t *testing.T) {
	project := initRepository(t)
	writeFile(t, project, "a.go", "package a\n")
	writeFile(t, project, "b.go", "package b\n")
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	attempts := 0
	var instructions string
	runner := funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		prompt := args[len(args)-1]
		if strings.HasPrefix(prompt, "Planning pass only") {
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"alpha","title":"Alpha","summary":"a","paths":["a.go"]}]}`)
			return CommandResult{}, nil
		}
		attempts++
		if attempts == 1 {
			return CommandResult{Stderr: "Our servers are currently overloaded."}, errors.New("exit status 1")
		}
		data, err := os.ReadFile(filepath.Join(directory, "openwiki", "INSTRUCTIONS.md"))
		if err != nil {
			t.Fatal(err)
		}
		instructions = string(data)
		writeFile(t, directory, "openwiki/domains/alpha/domain.md", modularDomainPage("Alpha", "阿尔法", "alpha"))
		writeFile(t, directory, "openwiki/domains/alpha/index.md", "# Files\n\n- [Alpha](domain.md)\n")
		writeFile(t, directory, "openwiki/domains/everything/domain.md", modularDomainPage("Everything", "全部", "everything"))
		return CommandResult{}, nil
	})
	openWiki := &OpenWiki{Version: "0.3.3", Timeout: time.Minute, Workspaces: &WorkspaceManager{}, Runner: runner, Modular: true, RetryDelay: time.Millisecond}
	bundle, err := openWiki.Initialize(context.Background(), CompileInput{
		ProjectID: "p", RunID: "r", ProjectRoot: project, Revision: "HEAD", DataRoot: t.TempDir(),
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"a.go", "b.go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("a transient overload should be retried once, attempts = %d", attempts)
	}
	if _, ok := bundle.Files["KnowledgeBase/project/domains/everything/index.md"]; ok {
		t.Fatal("a Domain outside the plan must be discarded")
	}
	if _, ok := bundle.Files["KnowledgeBase/project/domains/alpha/index.md"]; !ok {
		t.Fatalf("planned Domain missing: %v", bundle.Paths)
	}
	if !strings.Contains(instructions, "exactly ONE Domain") || strings.Contains(instructions, "First identify the project's stable core capabilities") {
		t.Fatalf("per-domain instructions were not scoped:\n%s", instructions)
	}
	if strings.Contains(instructions, "- `b.go`") || !strings.Contains(instructions, "- `a.go`") {
		t.Fatalf("manifest should list only the Domain's own files:\n%s", instructions)
	}
}

func TestOpenWikiModularReportsCancellationDistinctly(t *testing.T) {
	err := describeRunFailure(canceledContext(), context.Background(), time.Minute, "", CommandResult{}, errors.New("exit status 1"), nil)
	if err == nil || !strings.Contains(err.Error(), "cancelled") || !strings.Contains(err.Error(), "no command output") {
		t.Fatalf("cancellation should be reported as such, got %v", err)
	}
}

func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestNormalizeRewritesRepositoryLinksForPromotedDomainPage(t *testing.T) {
	root := t.TempDir()
	page := modularDomainPageWithBody("Auth", "认证", "auth", "# Auth\n\nSee [EntrixAuth](../../../Assets/Scripts/EntrixAuth.cs#L3), [spec](../../../Docs/requirement/a.md) and [peer](../other/domain.md).\n")
	writeFile(t, root, "openwiki/domains/auth/domain.md", page)
	writeFile(t, root, "openwiki/domains/other/domain.md", modularDomainPage("Other", "其他", "other"))
	files, _, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	got := string(files["KnowledgeBase/project/domains/auth/index.md"])
	for _, want := range []string{"](../../../../Assets/Scripts/EntrixAuth.cs#L3)", "](../../../../Docs/requirement/a.md)", "](../other/index.md)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("link %q missing from promoted page:\n%s", want, got)
		}
	}
}

func TestNormalizeRepairsPromotedDomainDirectoriesAndDropsLinksToExcludedPages(t *testing.T) {
	root := t.TempDir()
	page := modularDomainPageWithBody("SDK Integration Lifecycle", "集成生命周期", "SDK lifecycle", "# SDK Integration Lifecycle\n\nSee [domain resolution](../domain-resolution/), [quickstart](../../quickstart.md), and [support](mailto:help@example.com).\n\n<!-- openwiki: broken internal link [../../quickstart.md] file \"../../quickstart.md\" does not exist. Fix the href or restore the target, then delete this comment. -->\n")
	writeFile(t, root, "openwiki/domains/sdk-integration-lifecycle/domain.md", page)
	writeFile(t, root, "openwiki/domains/domain-resolution/domain.md", modularDomainPage("Domain Resolution", "域名解析", "domain resolution"))

	files, warnings, err := ReadAndNormalizeOpenWiki(root, "KnowledgeBase/project")
	if err != nil {
		t.Fatal(err)
	}
	got := string(files["KnowledgeBase/project/domains/sdk-integration-lifecycle/index.md"])
	if !strings.Contains(got, "[domain resolution](../domain-resolution/index.md)") {
		t.Fatalf("domain directory link was not rewritten to its promoted index page:\n%s", got)
	}
	if !strings.Contains(got, "[support](mailto:help@example.com)") {
		t.Fatalf("external URI link should remain unchanged:\n%s", got)
	}
	if !strings.Contains(got, "quickstart") || strings.Contains(got, "[quickstart](") || strings.Contains(got, "../../quickstart.md") {
		t.Fatalf("excluded OpenWiki page link should retain its label without a dangling target:\n%s", got)
	}
	if strings.Contains(got, "openwiki: broken internal link") {
		t.Fatalf("OpenWiki diagnostic comment should not leak into promoted knowledge:\n%s", got)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "../../quickstart.md") {
		t.Fatalf("removed target should be surfaced for review in proposal warnings, got: %#v", warnings)
	}
}

func TestOpenWikiModularGeneratesDomainsInParallelWorkspaces(t *testing.T) {

	project := initRepository(t)
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		writeFile(t, project, name, "package x\n")
	}
	runGit(t, project, "add", ".")
	runGit(t, project, "commit", "-m", "initial")
	var running, peak int32
	var mu sync.Mutex
	directories := map[string]bool{}
	failGamma := false
	runner := funcCommandRunner(func(directory string, args []string) (CommandResult, error) {
		prompt := args[len(args)-1]
		if strings.HasPrefix(prompt, "Planning pass only") {
			writeFile(t, directory, "openwiki/PLAN.json", `{"domains":[{"slug":"alpha","title":"Alpha","summary":"a","paths":["a.go"]},{"slug":"beta","title":"Beta","summary":"b","paths":["b.go"]},{"slug":"gamma","title":"Gamma","summary":"c","paths":["c.go"]}]}`)
			return CommandResult{}, nil
		}
		now := atomic.AddInt32(&running, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if now <= old || atomic.CompareAndSwapInt32(&peak, old, now) {
				break
			}
		}
		time.Sleep(120 * time.Millisecond)
		atomic.AddInt32(&running, -1)
		mu.Lock()
		directories[directory] = true
		mu.Unlock()
		for _, slug := range []string{"alpha", "beta", "gamma"} {
			if strings.Contains(prompt, "Domain slug: "+slug) {
				if slug == "gamma" && failGamma {
					return CommandResult{Stderr: "boom"}, errors.New("exit status 1")
				}
				writeFile(t, directory, "openwiki/domains/"+slug+"/domain.md", modularDomainPage(strings.ToUpper(slug[:1])+slug[1:], "中文"+slug, slug))
			}
		}
		return CommandResult{}, nil
	})
	openWiki := &OpenWiki{Version: "0.3.3", Timeout: time.Minute, Workspaces: &WorkspaceManager{}, Runner: runner, Modular: true, RetryDelay: time.Millisecond, DomainConcurrency: 2}
	input := CompileInput{
		ProjectID: "p", RunID: "r1", ProjectRoot: project, Revision: "HEAD", DataRoot: t.TempDir(),
		KnowledgeRoot: "KnowledgeBase/project", ScanManifest: []string{"a.go", "b.go", "c.go"},
	}
	failGamma = true
	if _, err := openWiki.Initialize(context.Background(), input); err == nil || !strings.Contains(err.Error(), "domain gamma") {
		t.Fatalf("expected a gamma failure, got %v", err)
	}
	if got := atomic.LoadInt32(&peak); got != 2 {
		t.Fatalf("two workers should have run at once, peak concurrency = %d", got)
	}
	failGamma = false
	input.RunID = "r2"
	atomic.StoreInt32(&peak, 0)
	bundle, err := openWiki.Initialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"alpha", "beta", "gamma"} {
		if _, ok := bundle.Files["KnowledgeBase/project/domains/"+slug+"/index.md"]; !ok {
			t.Fatalf("missing %s in %v", slug, bundle.Paths)
		}
	}
	// The failed first run cached alpha and beta, so only gamma ran again.
	if got := atomic.LoadInt32(&peak); got != 1 {
		t.Fatalf("resumed run should only regenerate gamma, peak concurrency = %d", got)
	}
	if len(directories) < 2 {
		t.Fatalf("parallel workers must use separate workspace directories, saw %v", directories)
	}
}

func TestRemoveStrayRootEntriesKeepsOnlyDomainsAndControlFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "openwiki/quickstart.md", "---\ntype: Guide\n---\n# Quickstart\n")
	writeFile(t, root, "openwiki/_plan.md", "scratch\n")
	writeFile(t, root, "openwiki/guides/x.md", "x\n")
	writeFile(t, root, "openwiki/INSTRUCTIONS.md", "control\n")
	writeFile(t, root, "openwiki/index.md", "# Files\n")
	writeFile(t, root, "openwiki/.last-update.json", "{}\n")
	writeFile(t, root, "openwiki/domains/alpha/domain.md", "kept\n")
	if err := removeStrayRootEntries(root); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"INSTRUCTIONS.md", "index.md", ".last-update.json", "domains/alpha/domain.md"} {
		if _, err := os.Stat(filepath.Join(root, "openwiki", filepath.FromSlash(kept))); err != nil {
			t.Fatalf("%s should be kept: %v", kept, err)
		}
	}
	for _, removed := range []string{"quickstart.md", "_plan.md", "guides"} {
		if _, err := os.Stat(filepath.Join(root, "openwiki", removed)); err == nil {
			t.Fatalf("%s should be removed", removed)
		}
	}
}

func init() { openWikiStartGap = 0 }

func TestDedupeDomainAliasesKeepsSingleOwner(t *testing.T) {
	root := t.TempDir()
	write := func(slug, aliasesZh, aliasesEn, body string) {
		dir := filepath.Join(root, "openwiki", "domains", slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		page := "---\ntype: Domain\nrouting:\n  aliases:\n    zh: [" + aliasesZh + "]\n    en: [" + aliasesEn + "]\n---\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, "domain.md"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("events", "事件上报, 图片审核", "EventReporter, PhotoCheck", "事件上报 once. 图片审核 once.")
	write("moderation", "图片审核, 审核请求", "PhotoCheck, PhotoPass", "图片审核 图片审核 PhotoCheck PhotoCheck PhotoCheck")
	plan := domainPlan{Domains: []plannedDomain{{Slug: "events"}, {Slug: "moderation"}}}
	if err := dedupeDomainAliases(root, plan); err != nil {
		t.Fatal(err)
	}
	events, _ := os.ReadFile(filepath.Join(root, "openwiki", "domains", "events", "domain.md"))
	moderation, _ := os.ReadFile(filepath.Join(root, "openwiki", "domains", "moderation", "domain.md"))
	if strings.Contains(string(events), "图片审核,") || strings.Contains(string(events), "PhotoCheck]") || !strings.Contains(string(events), "zh: [事件上报]") || !strings.Contains(string(events), "en: [EventReporter]") {
		t.Fatalf("events aliases not deduped:\n%s", events)
	}
	if !strings.Contains(string(moderation), "zh: [图片审核, 审核请求]") || !strings.Contains(string(moderation), "en: [PhotoCheck, PhotoPass]") {
		t.Fatalf("owner lost aliases:\n%s", moderation)
	}
}
