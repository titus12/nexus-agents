from __future__ import annotations

import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
TEMPLATES = ROOT / "templates"

RULE_FILES = [
    "01-communication.md",
    "go-coding.md",
    "go-02-safety.md",
    "knowledge-retrieval.md",
]

SKILL_FILES = [
    "review-feedback.md",
]

def fail(message: str) -> None:
    print(f"FAIL: {message}")
    sys.exit(1)


def read(rel: str) -> str:
    path = ROOT / rel
    if not path.is_file():
        fail(f"missing template file: {rel}")
    try:
        return path.read_text(encoding="utf-8")
    except UnicodeDecodeError as exc:
        fail(f"template file is not utf-8: {rel} ({exc})")


def expect(condition: bool, message: str) -> None:
    if not condition:
        fail(message)


def require_tokens(rel: str, tokens: list[str]) -> str:
    text = read(rel)
    for token in tokens:
        expect(token in text, f"{rel} missing token {token}")
    return text


def main() -> None:
    expect(TEMPLATES.is_dir(), "templates directory must exist")
    expect(not (TEMPLATES / "profiles").exists(), "templates/profiles must not exist")
    expect(not (TEMPLATES / "agents").exists(), "legacy templates/agents must not exist")
    expect(not (TEMPLATES / "rules").exists(), "legacy templates/rules must not exist")
    expect(not (TEMPLATES / "skills").exists(), "legacy templates/skills must not exist")
    expect(not (TEMPLATES / "workflows").exists(), "legacy templates/workflows must not exist")
    expect(not (TEMPLATES / "README.md").exists(), "templates/README.md must not exist")
    for agents_dir in (TEMPLATES / ".claude" / "agents", TEMPLATES / ".codex" / "agents", TEMPLATES / ".opencode" / "agents"):
        expect(not agents_dir.exists() or not any(agents_dir.iterdir()), f"{agents_dir.relative_to(ROOT)} must stay empty: role agents are not shipped")
    expect((TEMPLATES / ".agents" / "skills").is_dir(), "templates/.agents/skills must exist")
    expect((TEMPLATES / "KnowledgeBase" / "framework").is_dir(), "templates/KnowledgeBase/framework must exist")
    for skill in ("nexus-knowledge-retrieval", "kb-system-curator", "kb-maintenance"):
        expect(
            (TEMPLATES / ".agents" / "skills" / skill / "SKILL.md").is_file(),
            f"KnowledgeBase skill {skill} must be preserved",
        )
    expect(
        (TEMPLATES / ".agents" / "skills" / "nexus-knowledge-retrieval" / "find-knowledge.mjs").is_file(),
        "KnowledgeBase search helper must be preserved",
    )
    expect(not (TEMPLATES / ".claude" / "workflows").exists(), "workflow bodies and graphs must be retired")
    expect(not list((TEMPLATES / ".agents" / "skills").glob("wf-*")), "workflow skills must be retired")
    expect(not (TEMPLATES / ".agents" / "skills" / "nexus-taskrun-submit").exists(), "TaskRun skill must be retired")
    expect(not (TEMPLATES / ".agents" / "skills" / "nexus-evaluation-review").exists(), "evaluation skill must be retired")
    expect(not list((TEMPLATES / ".claude" / "commands").glob("wf-*.md")), "Claude workflow commands must be retired")
    expect(not list((TEMPLATES / ".opencode" / "commands").glob("wf-*.md")), "OpenCode workflow commands must be retired")
    expect(not list((TEMPLATES / ".claude" / "rules").glob("*-00-routing.md")), "empty routing rules must be retired")
    for retired in ("go-coding-rules", "go-testing", "dotnet-development", "dotnet-testing", "dotnet-dependency-safety"):
        expect(not (TEMPLATES / ".claude" / "skills" / retired).exists(), f"skill {retired} must be merged into rules")
    require_tokens("templates/.claude/rules/knowledge-retrieval.md", ["find-knowledge.mjs"])
    expect(not (TEMPLATES / ".claude" / "rules" / "uiarchitect").exists(), "uiarchitect rules are retired")
    expect(not (TEMPLATES / ".claude" / "skills" / "unity-ui-resolver").exists(), "unity-ui-resolver is retired with UIArchitect")
    for retired in ("unity-testing", "unity-bugfix-review", "unity-logic-review"):
        expect(not (TEMPLATES / ".claude" / "skills" / retired).exists(), f"skill {retired} duplicates the review profile and must stay retired")
    expect(not (TEMPLATES / ".claude" / "rules" / "go-04-task-decomposition.md").exists(), "go-04 conflicts with implementation-doc task cards and must stay retired")

    yaml_files = [
        path
        for path in TEMPLATES.rglob("*")
        if path.suffix.lower() in {".yaml", ".yml"}
        and path != TEMPLATES / "KnowledgeBase" / "Setting.yaml"
        and not (
            path.name == "openai.yaml"
            and path.parent.name == "agents"
            and TEMPLATES / ".agents" / "skills" in path.parents
        )
    ]
    expect(not yaml_files, "templates must use copied md/toml files except the project-owned KnowledgeBase/Setting.yaml policy")
    require_tokens(
        "templates/KnowledgeBase/Setting.yaml",
        [
            "version: 1",
            "root: KnowledgeBase/project",
            "updateMode: proposal",
            "source: git-tracked",
            'version: "0.2.0"',
            "committedChangesOnly: true",
            "requireApproval: true",
        ],
    )
    require_tokens(
        "templates/KnowledgeBase/framework/source-of-truth.md",
        ["OpenWiki", "KnowledgeBase/Setting.yaml", "Pending knowledge changes", "Feishu"],
    )

    for filename in RULE_FILES:
        require_tokens(f"templates/.claude/rules/{filename}", ["# "])

    for filename in SKILL_FILES:
        skill_id = Path(filename).stem
        require_tokens(f"templates/.claude/skills/{skill_id}/SKILL.md", ["# "])

    for skill_dir, required_files in {
        "kb-maintenance": ["SKILL.md", "agents/openai.yaml"],
        "kb-system-curator": [
            "SKILL.md",
            "agents/openai.yaml",
            "references/decomposition-rules.md",
            "references/entry-plan-template.md",
            "references/exploration-and-validation.md",
            "references/kb-gates.md",
            "references/okf-checklist.md",
        ],
        "nexus-knowledge-retrieval": ["SKILL.md", "agents/openai.yaml", "find-knowledge.mjs"],
    }.items():
        for filename in required_files:
            read(f"templates/.agents/skills/{skill_dir}/{filename}")

    print("OK: template catalog verified")


if __name__ == "__main__":
    main()
