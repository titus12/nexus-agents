import type {
  BootstrapData,
  InfrastructureItem,
  InfrastructureJob,
  InfrastructureLLMStatus,
  InfrastructureResolution,
  KnowledgeDirectoryResult,
  KnowledgeExportData,
  KnowledgeExportManifest,
  KnowledgeGraphSyncResponse,
  KnowledgeGraphSyncRun,
  KnowledgeGraphSyncState,
  KnowledgeGraphShadowRun,
  KnowledgeGraphShadowSummary,
  KnowledgeMaintenanceReport,
  KnowledgeRenderedDocument,
  KnowledgeRetrievalResult,
  KnowledgeRenderTree,
  KnowledgeRoutePreview,
  KnowledgeValidationReport,
  KnowledgeDiscoveryResponse,
  KnowledgeProposal,
  KnowledgeSyncProfile,
  KnowledgeSyncProfileResponse,
  KnowledgeSyncResult,
  KnowledgeSyncRun,
  KnowledgeSyncState,
  KnowledgeStatus,
  MigratePreflight,
  MigrateResult,
  MapReplacePreview,
  LocalDirectoryPickerResponse,
  LocalDirectoriesResponse,
  ModelRoute,
  ModelRouteResolution,
  Project,
  ProjectCopy,
  ProjectCopyBatchDeleteResult,
  ProjectCopyCreateInput,
  ProjectCopyDeleteResult,
  ProjectCopyKind,
  ProjectCopyMutationResult,
  ProjectCopyPromoteInput,
  ProjectCopyPromoteResult,
  ProjectCopyUpdateInput,
  ProjectGroup,
  ProjectGroupInput,
  ProjectInput,
  ProjectRescanResult,
  ProjectTemplateSyncApplyResult,
  ProjectTemplateSyncPreview,
  ProjectTemplateSyncResult,
  ProjectTemplateReverseSyncApplyResult,
  ProjectTemplateReverseSyncPreview,
  TemplateFleetPushResult,
  TemplateInput,
  TemplateInitializationInput,
  TemplateInitializationPreview,
  TemplateInitializationResult,
  TemplateItem,
  TemplateKind,
  UserSkillItem,
} from "./types";

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
    readonly projectId?: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

async function fetchJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    ...init,
    headers: {
      Accept: "application/json",
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });
  if (!response.ok) {
    const body = await response.text();
    const contentType = response.headers.get("Content-Type") ?? "";
    if (contentType.includes("application/json")) {
      let payload: unknown;
      try {
        payload = JSON.parse(body);
      } catch {
        payload = undefined;
      }
      if (payload && typeof payload === "object") {
        const errorBody = payload as { message?: unknown; code?: unknown; projectId?: unknown };
        const message = typeof errorBody.message === "string" ? errorBody.message : `${path} returned ${response.status}`;
        throw new ApiError(
          message,
          response.status,
          typeof errorBody.code === "string" ? errorBody.code : undefined,
          typeof errorBody.projectId === "string" ? errorBody.projectId : undefined,
        );
      }
    }
    const message = body.trim();
    throw new Error(message || `${path} returned ${response.status}`);
  }
  if (response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

export function fetchBootstrap(): Promise<BootstrapData> {
  return fetchJSON<BootstrapData>("/api/bootstrap");
}

export function fetchProjects(): Promise<Project[]> {
  return fetchJSON<Project[]>("/api/projects");
}

export function fetchProjectKnowledgeExport(projectId: string): Promise<KnowledgeExportData> {
  return fetchJSON<KnowledgeExportData>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/export`);
}

export function refreshProjectKnowledgeExport(projectId: string): Promise<KnowledgeExportManifest> {
  return fetchJSON<KnowledgeExportManifest>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/export/refresh`, {
    method: "POST",
  });
}

export function validateProjectKnowledge(projectId: string): Promise<KnowledgeValidationReport> {
  return fetchJSON<KnowledgeValidationReport>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/validate`);
}

export function previewProjectKnowledgeRoute(projectId: string, task: string): Promise<KnowledgeRoutePreview> {
  return fetchJSON<KnowledgeRoutePreview>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/route?task=${encodeURIComponent(task)}`);
}

export function retrieveProjectKnowledge(
  projectId: string,
  query: string,
  mode = "context",
  maxTokens = 6000,
): Promise<KnowledgeRetrievalResult> {
  const params = new URLSearchParams({ q: query, mode, maxTokens: String(maxTokens) });
  return fetchJSON<KnowledgeRetrievalResult>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/retrieve?${params.toString()}`);
}

export function getKnowledgeStatus(projectId: string): Promise<KnowledgeStatus> {
  return fetchJSON<KnowledgeStatus>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/status`);
}

export function getMigratePreflight(projectId: string): Promise<MigratePreflight> {
  return fetchJSON<MigratePreflight>(`/api/projects/${encodeURIComponent(projectId)}/migrate/preflight`);
}

export function migrateProject(projectId: string): Promise<MigrateResult> {
  return fetchJSON<MigrateResult>(`/api/projects/${encodeURIComponent(projectId)}/migrate`, {
    method: "POST",
  });
}

export function getMapReplacePreview(projectId: string): Promise<MapReplacePreview> {
  return fetchJSON<MapReplacePreview>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/map/replace-preview`);
}

export function regenerateMap(projectId: string): Promise<{ jobId: string }> {
  return fetchJSON<{ jobId: string }>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/map/regenerate`, {
    method: "POST",
  });
}

export function fetchProjectKnowledgeTree(projectId: string): Promise<KnowledgeRenderTree> {
  return fetchJSON<KnowledgeRenderTree>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/render`);
}

export function fetchProjectKnowledgeDocument(projectId: string, path: string): Promise<KnowledgeRenderedDocument> {
  return fetchJSON<KnowledgeRenderedDocument>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/render?path=${encodeURIComponent(path)}`);
}

export function fetchProjectKnowledgeExportDocument(projectId: string, path: string): Promise<KnowledgeRenderedDocument> {
  return fetchJSON<KnowledgeRenderedDocument>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/export/doc?path=${encodeURIComponent(path)}`);
}

export function fetchProjectKnowledgeMaintenance(projectId: string): Promise<KnowledgeMaintenanceReport> {
  return fetchJSON<KnowledgeMaintenanceReport>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/maintenance`);
}

export function findKnowledgeDirectory(projectId: string, query: string): Promise<KnowledgeDirectoryResult> {
  const params = new URLSearchParams({ q: query });
  return fetchJSON<KnowledgeDirectoryResult>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/directory?${params}`);
}

export function fetchKnowledgeSyncProfile(projectId: string): Promise<KnowledgeSyncProfileResponse> {
  return fetchJSON<KnowledgeSyncProfileResponse>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/sync-profile`);
}

export function saveKnowledgeSyncProfile(projectId: string, profile: KnowledgeSyncProfile): Promise<KnowledgeSyncProfileResponse> {
  return fetchJSON<KnowledgeSyncProfileResponse>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/sync-profile`, {
    method: "PUT",
    body: JSON.stringify(profile),
  });
}

export function fetchKnowledgeSyncStatus(projectId: string): Promise<KnowledgeSyncState> {
  return fetchJSON<KnowledgeSyncState>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/sync-status`);
}

export function discoverKnowledgePolicy(projectId: string): Promise<KnowledgeDiscoveryResponse> {
  return fetchJSON<KnowledgeDiscoveryResponse>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/discovery-preview`, {
    method: "POST",
  });
}

export function initializeKnowledgePreview(
  projectId: string,
  input: { mode?: string; modelId?: string; externalReferences?: Array<{ url: string; kind?: string }> } = {},
): Promise<KnowledgeSyncResult> {
  return fetchJSON<KnowledgeSyncResult>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/initialize-preview`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function checkKnowledgeUpdates(projectId: string): Promise<KnowledgeSyncResult> {
  return fetchJSON<KnowledgeSyncResult>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/check-updates`, {
    method: "POST",
  });
}

export function fetchKnowledgeSyncRuns(projectId: string): Promise<KnowledgeSyncRun[]> {
  return fetchJSON<KnowledgeSyncRun[]>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/runs`);
}

export function fetchKnowledgeGraphStatus(projectId: string): Promise<KnowledgeGraphSyncState> {
  return fetchJSON<KnowledgeGraphSyncState>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/graph/status`);
}

export function fetchKnowledgeGraphRuns(projectId: string): Promise<KnowledgeGraphSyncRun[]> {
  return fetchJSON<KnowledgeGraphSyncRun[]>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/graph/runs`);
}

export function syncKnowledgeGraph(projectId: string): Promise<KnowledgeGraphSyncResponse> {
  return fetchJSON<KnowledgeGraphSyncResponse>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/graph/sync`, {
    method: "POST",
  });
}

export function rebuildKnowledgeGraph(projectId: string): Promise<KnowledgeGraphSyncResponse> {
  return fetchJSON<KnowledgeGraphSyncResponse>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/graph/rebuild`, {
    method: "POST",
  });
}

export function fetchKnowledgeGraphShadowRuns(projectId: string, limit = 50): Promise<KnowledgeGraphShadowRun[]> {
  return fetchJSON<KnowledgeGraphShadowRun[]>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/graph/shadow-runs?limit=${encodeURIComponent(String(limit))}`);
}

export function fetchKnowledgeGraphShadowSummary(projectId: string): Promise<KnowledgeGraphShadowSummary> {
  return fetchJSON<KnowledgeGraphShadowSummary>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/graph/shadow-summary`);
}

export function fetchKnowledgeProposals(projectId: string): Promise<KnowledgeProposal[]> {
  return fetchJSON<KnowledgeProposal[]>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/proposals`);
}

export function fetchKnowledgeProposal(projectId: string, proposalId: string): Promise<KnowledgeProposal> {
  return fetchJSON<KnowledgeProposal>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/proposals/${encodeURIComponent(proposalId)}`);
}

export function applyKnowledgeProposal(projectId: string, proposalId: string, paths: string[] = []): Promise<KnowledgeSyncResult> {
  return fetchJSON<KnowledgeSyncResult>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/proposals/${encodeURIComponent(proposalId)}/apply`, {
    method: "POST",
    body: JSON.stringify({ paths }),
  });
}

export function rejectKnowledgeProposal(projectId: string, proposalId: string): Promise<KnowledgeSyncResult> {
  return fetchJSON<KnowledgeSyncResult>(`/api/projects/${encodeURIComponent(projectId)}/knowledge/proposals/${encodeURIComponent(proposalId)}/reject`, {
    method: "POST",
  });
}

export function fetchLocalDirectories(path?: string): Promise<LocalDirectoriesResponse> {
  const query = path ? `?path=${encodeURIComponent(path)}` : "";
  return fetchJSON<LocalDirectoriesResponse>(`/api/local-directories${query}`);
}

export async function fetchNativeLocalDirectory(signal?: AbortSignal): Promise<LocalDirectoryPickerResponse | null> {
  const response = await fetch("/api/local-directory-picker", {
    method: "POST",
    signal,
    headers: { Accept: "application/json" },
  });
  if (response.status === 204) {
    return null;
  }
  if (!response.ok) {
    throw new Error(`/api/local-directory-picker returned ${response.status}`);
  }
  return (await response.json()) as LocalDirectoryPickerResponse;
}

export function importProject(input: ProjectInput): Promise<Project> {
  return fetchJSON<Project>("/api/projects/import", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function installGraphifyIntegration(projectId: string): Promise<MigrateResult> {
  return fetchJSON<MigrateResult>(`/api/projects/${encodeURIComponent(projectId)}/graphify/integration`, {
    method: "POST",
  });
}

export function fetchProjectGroups(): Promise<ProjectGroup[]> {
  return fetchJSON<ProjectGroup[]>("/api/project-groups");
}

export function createProjectGroup(input: ProjectGroupInput): Promise<ProjectGroup> {
  return fetchJSON<ProjectGroup>("/api/project-groups", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updateProjectGroup(groupId: string, input: ProjectGroupInput): Promise<ProjectGroup> {
  return fetchJSON<ProjectGroup>(`/api/project-groups/${encodeURIComponent(groupId)}`, {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export async function deleteProjectGroup(groupId: string): Promise<void> {
  await fetchJSON<void>(`/api/project-groups/${encodeURIComponent(groupId)}`, {
    method: "DELETE",
  });
}

export function updateProjectGroups(projectId: string, groupIds: string[]): Promise<ProjectGroup[]> {
  return fetchJSON<ProjectGroup[]>(`/api/projects/${encodeURIComponent(projectId)}/groups`, {
    method: "PUT",
    body: JSON.stringify({ groupIds }),
  });
}

export function fetchProject(projectId: string): Promise<Project> {
  return fetchJSON<Project>(`/api/projects/${encodeURIComponent(projectId)}`);
}

export async function deleteProject(projectId: string): Promise<void> {
  await fetchJSON<void>(`/api/projects/${encodeURIComponent(projectId)}`, {
    method: "DELETE",
  });
}

export function fetchProjectConfig(projectId: string, kind?: string): Promise<ProjectCopy[]> {
  const query = kind ? `?kind=${encodeURIComponent(kind)}` : "";
  return fetchJSON<ProjectCopy[]>(`/api/projects/${encodeURIComponent(projectId)}/config${query}`);
}

export function rescanProject(projectId: string): Promise<ProjectRescanResult> {
  return fetchJSON<ProjectRescanResult>(`/api/projects/${encodeURIComponent(projectId)}/rescan`, {
    method: "POST",
  });
}

export function syncProjectTemplates(projectId: string): Promise<ProjectTemplateSyncResult> {
  return fetchJSON<ProjectTemplateSyncResult>(`/api/projects/${encodeURIComponent(projectId)}/template-sync`, {
    method: "POST",
  });
}

export function previewProjectTemplateSync(projectId: string): Promise<ProjectTemplateSyncPreview> {
  return fetchJSON<ProjectTemplateSyncPreview>(`/api/projects/${encodeURIComponent(projectId)}/template-sync/preview`);
}

export function applyProjectTemplateSync(
  projectId: string,
  planId: string,
  paths?: string[],
): Promise<ProjectTemplateSyncApplyResult> {
  const payload = paths && paths.length > 0 ? { planId, paths } : { planId };
  return fetchJSON<ProjectTemplateSyncApplyResult>(`/api/projects/${encodeURIComponent(projectId)}/template-sync/apply`, {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export function previewProjectTemplateReverseSync(projectId: string): Promise<ProjectTemplateReverseSyncPreview> {
  return fetchJSON<ProjectTemplateReverseSyncPreview>(`/api/projects/${encodeURIComponent(projectId)}/template-sync/reverse-preview`);
}

export function applyProjectTemplateReverseSync(projectId: string, planId: string): Promise<ProjectTemplateReverseSyncApplyResult> {
  return fetchJSON<ProjectTemplateReverseSyncApplyResult>(`/api/projects/${encodeURIComponent(projectId)}/template-sync/reverse-apply`, {
    method: "POST",
    body: JSON.stringify({ planId }),
  });
}

export function fetchSyncPreview(projectId: string): Promise<ProjectCopy[]> {
  return fetchJSON<ProjectCopy[]>(`/api/projects/${encodeURIComponent(projectId)}/sync-preview`);
}

export function syncProjectCopy(projectId: string, copyId: string): Promise<ProjectCopy> {
  return fetchJSON<ProjectCopy>(`/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}/sync`, {
    method: "POST",
  });
}

export function detachProjectCopy(projectId: string, copyId: string): Promise<ProjectCopy> {
  return fetchJSON<ProjectCopy>(`/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}/detach`, {
    method: "POST",
  });
}

export function addProjectCopyFromTemplate(projectId: string, kind: ProjectCopyKind, templateId: string): Promise<ProjectCopy> {
  return fetchJSON<ProjectCopy>(`/api/projects/${encodeURIComponent(projectId)}/config/from-template`, {
    method: "POST",
    body: JSON.stringify({ kind, templateId }),
  });
}

export function createProjectCopy(projectId: string, input: ProjectCopyCreateInput): Promise<ProjectCopyMutationResult> {
  return fetchJSON<ProjectCopyMutationResult>(`/api/projects/${encodeURIComponent(projectId)}/config`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updateProjectCopy(
  projectId: string,
  copyId: string,
  input: ProjectCopyUpdateInput,
): Promise<ProjectCopyMutationResult> {
  return fetchJSON<ProjectCopyMutationResult>(
    `/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}`,
    {
      method: "PUT",
      body: JSON.stringify(input),
    },
  );
}

export function deleteProjectCopy(projectId: string, copyId: string): Promise<ProjectCopyDeleteResult> {
  return fetchJSON<ProjectCopyDeleteResult>(
    `/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}`,
    {
      method: "DELETE",
    },
  );
}

export function batchDeleteProjectCopies(projectId: string, copyIds: string[]): Promise<ProjectCopyBatchDeleteResult> {
  return fetchJSON<ProjectCopyBatchDeleteResult>(`/api/projects/${encodeURIComponent(projectId)}/config/batch-delete`, {
    method: "POST",
    body: JSON.stringify({ copyIds }),
  });
}

export function adoptProjectCopy(projectId: string, copyId: string): Promise<ProjectCopyMutationResult> {
  return fetchJSON<ProjectCopyMutationResult>(
    `/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}/adopt`,
    {
      method: "POST",
    },
  );
}

export function alignProjectCopyProjections(projectId: string, copyId: string): Promise<ProjectCopyMutationResult> {
  return fetchJSON<ProjectCopyMutationResult>(
    `/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}/align-projections`,
    {
      method: "POST",
    },
  );
}

export function promoteProjectCopy(
  projectId: string,
  copyId: string,
  input: ProjectCopyPromoteInput = {},
): Promise<ProjectCopyPromoteResult> {
  return fetchJSON<ProjectCopyPromoteResult>(
    `/api/projects/${encodeURIComponent(projectId)}/config/${encodeURIComponent(copyId)}/promote`,
    {
      method: "POST",
      body: JSON.stringify(input),
    },
  );
}

export function pushTemplateToProjects(
  kind: TemplateKind,
  templateId: string,
  projectIds: string[],
): Promise<TemplateFleetPushResult> {
  return fetchJSON<TemplateFleetPushResult>(
    `/api/templates/${kind}/${encodeURIComponent(templateId)}/push`,
    {
      method: "POST",
      body: JSON.stringify({ projectIds }),
    },
  );
}

export function fetchTemplates(kind: TemplateKind): Promise<TemplateItem[]> {
  return fetchJSON<TemplateItem[]>(`/api/templates/${kind}`);
}

export function previewTemplateInitialization(input: TemplateInitializationInput): Promise<TemplateInitializationPreview> {
  return fetchJSON<TemplateInitializationPreview>("/api/templates/initialize/preview", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function applyTemplateInitialization(planId: string): Promise<TemplateInitializationResult> {
  return fetchJSON<TemplateInitializationResult>("/api/templates/initialize/apply", {
    method: "POST",
    body: JSON.stringify({ planId }),
  });
}

export function createTemplate(kind: TemplateKind, input: TemplateInput): Promise<TemplateItem> {
  return fetchJSON<TemplateItem>(`/api/templates/${kind}`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updateTemplate(kind: TemplateKind, templateId: string, input: TemplateInput): Promise<TemplateItem> {
  return fetchJSON<TemplateItem>(`/api/templates/${kind}/${encodeURIComponent(templateId)}`, {
    method: "PUT",
    body: JSON.stringify(input),
  });
}

export async function deleteTemplate(kind: TemplateKind, templateId: string): Promise<void> {
  await fetchJSON<void>(`/api/templates/${kind}/${encodeURIComponent(templateId)}`, {
    method: "DELETE",
  });
}

export function fetchModelRoutes(): Promise<ModelRoute[]> {
  return fetchJSON<ModelRoute[]>("/api/model-routes");
}

export function resolveModelRoute(client: string, model: string): Promise<ModelRouteResolution> {
  const query = new URLSearchParams({ client, model });
  return fetchJSON<ModelRouteResolution>(`/api/model-routes/resolve?${query.toString()}`);
}

export function fetchInfrastructure(): Promise<InfrastructureItem[]> {
  return fetchJSON<InfrastructureItem[]>("/api/infrastructure");
}

export function fetchInfrastructureCatalog(): Promise<InfrastructureItem[]> {
  return fetchJSON<InfrastructureItem[]>("/api/infrastructure/catalog");
}

export function checkInfrastructure(id: string): Promise<InfrastructureItem> {
  return fetchJSON<InfrastructureItem>(`/api/infrastructure/${encodeURIComponent(id)}/check`, {
    method: "POST",
  });
}

export function installInfrastructure(id: string): Promise<InfrastructureItem> {
  return fetchJSON<InfrastructureItem>(`/api/infrastructure/${encodeURIComponent(id)}/install`, {
    method: "POST",
  });
}

export function updateInfrastructure(id: string): Promise<InfrastructureItem> {
  return fetchJSON<InfrastructureItem>(`/api/infrastructure/${encodeURIComponent(id)}/update`, {
    method: "POST",
  });
}

export function fetchInfrastructureLLM(): Promise<InfrastructureLLMStatus> {
  return fetchJSON<InfrastructureLLMStatus>("/api/infrastructure/llm");
}

export function resolveInfrastructure(githubUrl: string): Promise<InfrastructureResolution> {
  return fetchJSON<InfrastructureResolution>("/api/infrastructure/resolve", {
    method: "POST",
    body: JSON.stringify({ githubUrl }),
  });
}

export function installCustomInfrastructure(githubUrl: string): Promise<InfrastructureItem> {
  return fetchJSON<InfrastructureItem>("/api/infrastructure/custom", {
    method: "POST",
    body: JSON.stringify({ githubUrl }),
  });
}

export function startAgentInfrastructureInstall(githubUrl: string): Promise<InfrastructureJob> {
  return fetchJSON<InfrastructureJob>("/api/infrastructure/agent-install", {
    method: "POST",
    body: JSON.stringify({ githubUrl }),
  });
}

export function fetchInfrastructureJob(id: string, since: number): Promise<InfrastructureJob> {
  return fetchJSON<InfrastructureJob>(`/api/infrastructure/jobs/${encodeURIComponent(id)}?since=${since}`);
}

export function cancelInfrastructureJob(id: string): Promise<InfrastructureJob> {
  return fetchJSON<InfrastructureJob>(`/api/infrastructure/jobs/${encodeURIComponent(id)}/cancel`, {
    method: "POST",
  });
}

export function fetchUserSkills(): Promise<UserSkillItem[]> {
  return fetchJSON<UserSkillItem[]>("/api/user-skills");
}

export function installUserSkill(id: string): Promise<UserSkillItem> {
  return fetchJSON<UserSkillItem>(`/api/user-skills/${encodeURIComponent(id)}/install`, {
    method: "POST",
  });
}

export function uninstallUserSkill(id: string): Promise<UserSkillItem> {
  return fetchJSON<UserSkillItem>(`/api/user-skills/${encodeURIComponent(id)}/uninstall`, {
    method: "POST",
  });
}
