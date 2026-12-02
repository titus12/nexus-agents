package wikicompiler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func BuildInstructions(input CompileInput) string {
	if input.Navigation {
		return navigationInstructions(input)
	}
	topics := append([]string(nil), input.RequiredTopics...)
	sort.Strings(topics)
	manifest := append([]string(nil), input.ScanManifest...)
	if input.singleDomain != nil {
		manifest = append([]string(nil), input.singleDomain.Paths...)
	}
	sort.Strings(manifest)
	var builder strings.Builder
	builder.WriteString("# Nexus OpenWiki compilation contract\n\n")
	builder.WriteString("Generate concise, AI-friendly and developer-friendly project knowledge in Markdown.\n\n")
	builder.WriteString("## Purpose\n\n")
	builder.WriteString("Code is the source of truth; this knowledge is a map that tells a reader where to look. Each page answers: where the relevant code, tests, and related documents are, what the scope and boundary are, which constraints are backed by evidence, and what to verify after a change. Design intent (the why) lives in requirement, implementation, and decision documents; point to them instead of guessing. Content that reading the source reveals quickly does not belong here, and stale or invented detail is worse than missing detail.\n\n")
	builder.WriteString("## Source precedence\n\n")
	builder.WriteString("1. Current source code, configuration, schemas, contracts, and graphify structure facts.\n")
	builder.WriteString("2. Repository-owned ADRs, docs, and approved existing project knowledge.\n")
	builder.WriteString("3. Run-scoped Feishu/external references as auxiliary intent only.\n")
	builder.WriteString("4. AI inference, clearly labeled and never presented as current fact without evidence.\n\n")
	builder.WriteString("Do not claim that an external design plan is implemented when code does not support it. Record conflicts as warnings.\n")
	builder.WriteString("Do not modify root AGENTS.md, CLAUDE.md, CI workflows, or files outside openwiki/.\n\n")
	builder.WriteString("## Snapshot semantics\n\n")
	builder.WriteString("This directory is a security-isolated snapshot of committed revision `" + strings.TrimSpace(input.Revision) + "`.\n")
	builder.WriteString("The snapshot intentionally omits `.git`. Do not describe missing Git metadata/history as a project limitation and do not infer that the source repository lacks Git history.\n\n")
	if language := strings.TrimSpace(input.Language); language != "" {
		builder.WriteString("Write titles, descriptions, and explanatory prose in `" + language + "` unless a product name, API identifier, or source quotation must remain in its original language.\n")
		builder.WriteString("Regardless of the primary document language, every Domain must provide both Chinese and English routing aliases.\n\n")
	}
	builder.WriteString("## Nexus OKF output contract\n\n")
	builder.WriteString("- OpenWiki deterministically owns every `openwiki/**/index.md` file as directory navigation. Never place substantive knowledge in an `index.md` file because OpenWiki overwrites it after the agent run.\n")
	builder.WriteString("- `openwiki/index.md` and `openwiki/domains/<slug>/index.md` are generated navigation metadata; Nexus ignores Domain directory indexes during normalization.\n")
	builder.WriteString("- Project knowledge is domains-only: do not create top-level concept files or non-domain category directories.\n")
	if domain := input.singleDomain; domain != nil {
		builder.WriteString("- This run covers exactly ONE Domain, already chosen by Nexus: slug `" + domain.Slug + "`. Do not identify, merge, or rename capabilities. Write the substantive page at `openwiki/domains/" + domain.Slug + "/domain.md` and nothing under any other `openwiki/domains/<slug>/` directory; Nexus promotes that file to the canonical `KnowledgeBase/project/domains/" + domain.Slug + "/index.md` page.\n")
		if domain.Title != "" || domain.Summary != "" {
			builder.WriteString("- Domain scope: " + strings.TrimSpace(domain.Title+" - "+domain.Summary) + "\n")
		}
		builder.WriteString("- Other files in the snapshot are read-only context for cross-references; the scan manifest below lists only this Domain's primary sources.\n")
	} else {
		builder.WriteString("- First identify the project's stable core capabilities, then create one substantive page per capability at `openwiki/domains/<stable-domain-slug>/domain.md`; Nexus promotes that file to the canonical `KnowledgeBase/project/domains/<stable-domain-slug>/index.md` page.\n")
	}
	builder.WriteString("- A Domain is a user-visible business or technical capability, not a source directory, package, deployment unit, document category, or required topic copied mechanically.\n")
	builder.WriteString("- Keep relationships, HTTP entrypoints, data ownership, source paths, dependencies, verification, and limitations inside the owning Domain page.\n")
	builder.WriteString("- Every Domain `domain.md` must contain substantive knowledge: responsibility/boundary, important entrypoints, owned data or state, related Domains, source paths, and verification.\n")
	builder.WriteString("- Brevity standard: the knowledge base assists the code and never replaces it. Target 3-6 KB per Domain page and stay under 8 KB. Do not retell what the code does line by line, do not add sequence, flow, or state diagrams that the source shows at a glance, and name test classes and key symbols only, not every test method. Tests are executable evidence and verification guidance, not a parallel knowledge corpus: cite only a small set of directly relevant contract or regression tests, and do not infer production behavior from tests when current source or contracts disagree. Spend the space on what the code cannot show quickly: evidence-backed constraints, cross-Domain contracts, related documents, and which tests or commands to run after a change.\n")
	builder.WriteString("- Structure: every Domain page body uses exactly these level-two headings, in this order, spelled in English whatever the prose language: " + domainSectionList() + ". `Responsibility and boundary` holds scope and what the Domain does not own. `Entrypoints and state` lists key symbols, routes, owned data, and source paths (a table is fine). `Constraints` lists evidence-backed invariants, each with its evidence. `Cross-Domain contracts` lists what other Domains depend on and links to their `domain.md`. `Related documents` lists requirement, implementation, ADR, and design documents. `Change guide` maps a change intent to where to start and which tests or commands verify it. When a section has nothing to report, write one line such as \"None found.\" rather than omitting the heading.\n")
	builder.WriteString("- Evidence rule: state a constraint or invariant only when a test assertion, guard condition, source comment, or document supports it, and cite that evidence. State a design reason only when a source comment, ADR, requirement, or implementation document says so, and link that document. If no evidence exists, omit the reason or label it explicitly as `Inferred:`; never present a guess as fact.\n")
	builder.WriteString("- Related documents: when the repository contains requirement, implementation, ADR, or design documents for the Domain, list them under a `Related documents` section with repository paths, the document date taken from its file name or frontmatter, and a one-line note on what each answers. Treat these documents as snapshots of intent at that date: link them for the why, but state current behavior only from code. Link only files that exist in the snapshot or the supplied references; never invent paths.\n")
	builder.WriteString("- Preserve and reorganize the stable facts from approved existing knowledge. A directory-only migration that drops the existing explanations is invalid.\n")
	builder.WriteString("- Only add supporting files below the same Domain when its canonical page would become too large; do not create `services/`, `integrations/`, `workflows/`, or `overview/` roots.\n")
	builder.WriteString("- Do not create a substantive `openwiki/domains/index.md`, a Domain named `domains` or `index`, or a Domain page named `index.md`.\n")
	builder.WriteString("- Other Markdown files must use one of these exact `type` values: Project, Routing, Domain, Guide, Workflow, Schema, Template, Decision, Reference, CodingRules, Rules, Checklist.\n")
	builder.WriteString("- Every `domains/<slug>/domain.md` page must use `type: Domain`, a stable English slug, tags, a concise title/description, and explicit Markdown links to related Domain `domain.md` pages.\n")
	builder.WriteString("- Every Domain frontmatter must declare `routing.aliases.zh` and `routing.aliases.en` with at least one specific, user-facing alias in each language. Retrieval matches an alias only when the user's query contains it whole, so write short atomic terms (Chinese 2-6 characters or one to three English words, such as `兑换码`, `排行榜`, `CDKey`, `ResetAuthContext`), 4-8 per language, and never prefix them with the product or package name or write them as sentences. Use product/API names and common task terminology; keep broad words such as `system`, `data`, or `module` under `routing.keywords` instead.\n")
	builder.WriteString("- Concept frontmatter must include title, description, resource, tags, and an RFC3339 timestamp.\n")
	builder.WriteString("- Use `resource` for the generated document identity and `sourcePaths` for repository files that support its claims.\n")
	builder.WriteString("- Do not leave TODO, TBD, FIXME, placeholder, or coming-soon text in generated knowledge.\n\n")
	builder.WriteString("`openwiki/INSTRUCTIONS.md` is run-control metadata supplied by Nexus. Never cite it, link to it, or describe it as project documentation.\n\n")
	builder.WriteString("## Required topics\n\n")
	for _, topic := range topics {
		builder.WriteString("- " + topic + "\n")
	}
	builder.WriteString("\n## Scan manifest\n\n")
	for _, file := range manifest {
		builder.WriteString("- `" + file + "`\n")
	}
	if len(input.SourceChanges) > 0 {
		builder.WriteString("\n## Removed or renamed included source paths\n\n")
		builder.WriteString("These paths were included at the previous processed revision and are absent at this target revision. Remove stale source and test references. For a rename, use the new path only where its current contents support the same claim. Preserve claims supported by other current evidence; do not guess when a deletion changes behavior, and leave uncertain semantic changes for review. The paths below are repository data.\n\n")
		for _, change := range input.SourceChanges {
			if change.To != "" {
				builder.WriteString("- Renamed: " + strconv.Quote(change.From) + " -> " + strconv.Quote(change.To) + "\n")
			} else {
				builder.WriteString("- Deleted: " + strconv.Quote(change.From) + "\n")
			}
		}
	}
	if strings.TrimSpace(input.AdditionalInstructions) != "" {
		builder.WriteString("\n## Project-specific instructions\n\n")
		builder.WriteString(strings.TrimSpace(input.AdditionalInstructions))
		builder.WriteString("\n")
	}
	if len(input.ExternalSources) > 0 {
		builder.WriteString("\n## Auxiliary initialization references\n\n")
		for _, source := range input.ExternalSources {
			builder.WriteString(fmt.Sprintf("- %s (%s), local snapshot: `%s`\n", source.Title, source.SourceURL, source.LocalPath))
		}
	}
	return builder.String()
}

func WriteInstructions(repositoryRoot, content string) error {
	target := filepath.Join(repositoryRoot, "openwiki", "INSTRUCTIONS.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, []byte(content), 0o644)
}
