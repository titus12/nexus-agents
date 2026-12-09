import type {
  CopyOwnership,
  Project,
  ProjectCopy,
  ProjectCopyKind,
  TemplateItem,
} from "./types";

export type WorkbenchFilterTab = "all" | "project_owned" | "nexus_managed" | "attention" | "untracked";
export type WorkbenchClientFilter = "all" | "claude" | "codex" | "opencode";

export type WorkbenchHealthSummary = {
  total: number;
  activeCount: number;
  projectOwnedCount: number;
  nexusManagedCount: number;
  retiredCount: number;
  untrackedCount: number;
  updatableCount: number;
  modifiedCount: number;
  divergedCount: number;
  driftedCount: number;
  lintIssueCount: number;
  attentionCount: number;
};

export type DiffLine = {
  kind: "header" | "hunk" | "add" | "del" | "ctx";
  text: string;
};

export type TemplateFleetEntry = {
  projectId: string;
  projectName: string;
  projectType: string;
  status: "synced" | "template_updated" | "project_modified" | "diverged" | "not_installed";
  copyId?: string;
  copyPath?: string;
};

export function effectiveOwnership(copy: ProjectCopy): CopyOwnership {
  if (copy.ownership) {
    return copy.ownership;
  }
  if (copy.origin?.templateId) {
    return "nexus_managed";
  }
  return "project_owned";
}

export function ownershipLabel(ownership: CopyOwnership): string {
  switch (ownership) {
    case "nexus_managed":
      return "Nexus 模板";
    case "project_owned":
      return "项目专属";
    case "retired_template":
      return "已退役旧模板";
    case "untracked":
      return "外部未纳管";
  }
}

export function ownershipTone(ownership: CopyOwnership): string {
  switch (ownership) {
    case "nexus_managed":
      return "teal";
    case "project_owned":
      return "purple";
    case "retired_template":
      return "red";
    case "untracked":
      return "gray";
  }
}

export function copyHasDriftedProjection(copy: ProjectCopy): boolean {
  return (copy.projections ?? []).some((p) => p.status === "drifted");
}

export function copyNeedsAttention(copy: ProjectCopy): boolean {
  const ownership = effectiveOwnership(copy);
  if (ownership === "retired_template" || ownership === "untracked") {
    return true;
  }
  if (copy.status === "template_updated" || copy.status === "diverged" || copy.status === "project_modified") {
    return true;
  }
  if (copyHasDriftedProjection(copy)) {
    return true;
  }
  return (copy.issues ?? []).length > 0;
}

export function copyBadgeInfo(copy: ProjectCopy): { label: string; tone: string } {
  const ownership = effectiveOwnership(copy);
  if (ownership === "retired_template") {
    return { label: "已退役", tone: "red" };
  }
  if (ownership === "untracked") {
    return { label: "外部工具", tone: "gray" };
  }
  if (ownership === "project_owned") {
    if (copyHasDriftedProjection(copy)) {
      return { label: "项目专属 · 漂移", tone: "orange" };
    }
    return { label: "项目专属", tone: "purple" };
  }
  switch (copy.status) {
    case "synced":
      return { label: "已同步", tone: "green" };
    case "template_updated":
      return { label: "模板可更新", tone: "purple" };
    case "diverged":
      return { label: "双向冲突", tone: "red" };
    case "project_modified":
      return { label: "本地已改", tone: "orange" };
    default:
      return { label: copy.status, tone: "gray" };
  }
}

export function summarizeWorkbenchHealth(copies: ProjectCopy[]): WorkbenchHealthSummary {
  const summary: WorkbenchHealthSummary = {
    total: copies.length,
    activeCount: 0,
    projectOwnedCount: 0,
    nexusManagedCount: 0,
    retiredCount: 0,
    untrackedCount: 0,
    updatableCount: 0,
    modifiedCount: 0,
    divergedCount: 0,
    driftedCount: 0,
    lintIssueCount: 0,
    attentionCount: 0,
  };
  for (const copy of copies) {
    const ownership = effectiveOwnership(copy);
    if (ownership === "retired_template") {
      summary.retiredCount++;
    } else if (ownership === "untracked") {
      summary.untrackedCount++;
    } else if (ownership === "project_owned") {
      summary.projectOwnedCount++;
      summary.activeCount++;
    } else {
      summary.nexusManagedCount++;
      summary.activeCount++;
    }

    if (copy.status === "template_updated") summary.updatableCount++;
    if (copy.status === "project_modified") summary.modifiedCount++;
    if (copy.status === "diverged") summary.divergedCount++;
    if (copyHasDriftedProjection(copy)) summary.driftedCount++;
    if ((copy.issues ?? []).length > 0) summary.lintIssueCount += copy.issues!.length;
    if (copyNeedsAttention(copy)) summary.attentionCount++;
  }
  return summary;
}

export function copyClients(copy: ProjectCopy): string[] {
  const clients: string[] = [];
  for (const projection of copy.projections ?? []) {
    if (projection.client && !clients.includes(projection.client)) {
      clients.push(projection.client);
    }
  }
  if (clients.length === 0) {
    const lower = (copy.path ?? "").toLowerCase();
    if (lower.startsWith(".claude/")) clients.push("claude");
    else if (lower.startsWith(".codex/") || lower.startsWith(".agents/")) clients.push("codex");
    else if (lower.startsWith(".opencode/")) clients.push("opencode");
    else clients.push("root");
  }
  return clients;
}

export function clientDisplayLabel(client: string): string {
  switch (client.toLowerCase()) {
    case "claude":
      return "Claude";
    case "codex":
      return "Codex";
    case "opencode":
      return "OpenCode";
    case "root":
      return "Root";
    default:
      return client;
  }
}

export function filterWorkbenchCopies(
  copies: ProjectCopy[],
  options: {
    tab: WorkbenchFilterTab;
    client: WorkbenchClientFilter;
    search: string;
  },
): ProjectCopy[] {
  const query = options.search.trim().toLowerCase();
  const filtered = copies.filter((copy) => {
    const ownership = effectiveOwnership(copy);
    if (options.tab === "project_owned" && ownership !== "project_owned") return false;
    if (options.tab === "nexus_managed" && ownership !== "nexus_managed") return false;
    if (options.tab === "untracked" && ownership !== "untracked") return false;
    if (options.tab === "attention" && !copyNeedsAttention(copy)) return false;

    if (options.client !== "all") {
      const clients = copyClients(copy);
      if (!clients.includes(options.client)) return false;
    }

    if (query) {
      const hay = [
        copy.name,
        copy.path,
        copy.summary ?? "",
        copy.origin?.templateId ?? "",
        copy.retiredReason ?? "",
      ]
        .join(" ")
        .toLowerCase();
      if (!hay.includes(query)) return false;
    }
    return true;
  });

  const priority = (copy: ProjectCopy): number => {
    const ownership = effectiveOwnership(copy);
    if (ownership === "project_owned") return 0;
    if (ownership === "nexus_managed") {
      if (copy.status === "diverged") return 1;
      if (copy.status === "template_updated") return 2;
      if (copy.status === "project_modified") return 3;
      return 4;
    }
    if (ownership === "untracked") return 5;
    return 6; // retired_template at bottom in "all" view so valid configs stand out first
  };

  return [...filtered].sort((a, b) => {
    const pa = priority(a);
    const pb = priority(b);
    if (pa !== pb) return pa - pb;
    return a.name.localeCompare(b.name);
  });
}

export function parseUnifiedDiffLines(diffText?: string): DiffLine[] {
  if (!diffText || !diffText.trim()) {
    return [];
  }
  return diffText.replace(/\r\n/g, "\n").split("\n").map((line) => {
    if (line.startsWith("--- ") || line.startsWith("+++ ")) {
      return { kind: "header", text: line };
    }
    if (line.startsWith("@@")) {
      return { kind: "hunk", text: line };
    }
    if (line.startsWith("+")) {
      return { kind: "add", text: line };
    }
    if (line.startsWith("-")) {
      return { kind: "del", text: line };
    }
    return { kind: "ctx", text: line };
  });
}

export function buildTemplateFleetStatus(
  template: TemplateItem,
  projects: Project[],
  projectConfigSets: Record<string, ProjectCopy[]>,
): TemplateFleetEntry[] {
  const rank: Record<TemplateFleetEntry["status"], number> = {
    diverged: 0,
    template_updated: 1,
    project_modified: 2,
    not_installed: 3,
    synced: 4,
  };
  const entries: TemplateFleetEntry[] = projects.map((project) => {
    const copies = projectConfigSets[project.id] ?? [];
    const match = copies.find(
      (copy) => copy.kind === template.kind && copy.origin?.templateId === template.id,
    );
    if (!match) {
      return {
        projectId: project.id,
        projectName: project.name,
        projectType: project.projectType || "general",
        status: "not_installed",
      };
    }
    const status: TemplateFleetEntry["status"] =
      match.status === "synced" ||
      match.status === "template_updated" ||
      match.status === "project_modified" ||
      match.status === "diverged"
        ? match.status
        : "project_modified";
    return {
      projectId: project.id,
      projectName: project.name,
      projectType: project.projectType || "general",
      status,
      copyId: match.id,
      copyPath: match.path,
    };
  });
  return entries.sort((a, b) => {
    const diff = rank[a.status] - rank[b.status];
    if (diff !== 0) return diff;
    return a.projectName.localeCompare(b.projectName);
  });
}

export function defaultCreateSkeleton(kind: ProjectCopyKind, name: string, summary: string): string {
  const slug =
    name
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "") || `custom-${kind}`;
  const desc = summary.trim() || `项目专属 ${slug} 配置说明。`;
  if (kind === "skill") {
    return `---\nname: ${slug}\ndescription: ${desc}\n---\n\n# ${slug}\n\n## 何时使用\n\n- ${desc}\n\n## 执行步骤\n\n1. \n`;
  }
  if (kind === "agent") {
    return `---\nname: ${slug}\ndescription: ${desc}\n---\n\n# ${slug}\n\n${desc}\n\n## 职责边界\n\n- \n`;
  }
  return `# ${slug}\n\n> 仅适用于当前项目，属于项目专属规则。\n\n${desc}\n\n## 约束清单\n\n- \n`;
}
