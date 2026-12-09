export type TemplateKind = "agents" | "rules" | "skills";
export type ProjectCopyKind = "agent" | "rule" | "skill";
export type SyncStatus = "synced" | "project_modified" | "template_updated" | "diverged" | "detached";
export type CopyOwnership = "nexus_managed" | "project_owned" | "retired_template" | "untracked";

export type TemplateItem = {
  id: string;
  kind: ProjectCopyKind;
  slug: string;
  name: string;
  version: number;
  summary: string;
  entry?: string;
  files?: string[];
  updatedAt: string;
  status: string;
  modelTier?: string;
  rulesCount?: number;
  skillsCount?: number;
  source?: string;
  applicableAgents?: string[];
  relatedRules?: string[];
  relatedSkills?: string[];
  tools?: string[];
  mcp?: string[];
  sourcePaths?: string[];
  content?: string;
  codexProjection?: string;
  claudeSource?: string;
};

export type TemplateInput = {
  name?: string;
  slug?: string;
  summary?: string;
  entry?: string;
  files?: string[];
  status?: string;
  content?: string;
  codexProjection?: string;
};

export type TemplateLibrary = {
  agents: TemplateItem[];
  rules: TemplateItem[];
  skills: TemplateItem[];
};

export type ConfigSummary = {
  agents: number;
  rules: number;
  skills: number;
};

export type KnowledgeSummary = {
  exists: boolean;
  root: string;
  documents: number;
  domains: number;
  workflows: number;
  issues: number;
  errors: number;
  warnings: number;
  lastModified?: string;
  lastExported?: string;
};

export type Project = {
  id: string;
  name: string;
  path: string;
  projectType: TemplateProjectType;
  status: "ready" | "draft" | string;
  updatedAt: string;
  configSummary: ConfigSummary;
  repoKey?: string;
  localPath?: string;
  localConfigPath?: string;
  localConfigIgnored?: boolean;
  knowledgeSummary?: KnowledgeSummary;
};

export type KnowledgeFrontmatter = {
  type?: string;
  title?: string;
  description?: string;
  resource?: string;
  tags?: string[];
  dependsOn?: string[];
  seeAlso?: string[];
  status?: string;
  owner?: string;
  timestamp?: string;
  routing?: {
    aliases?: {
      values?: string[];
      zh?: string[];
      en?: string[];
      pairs?: Array<{ zh?: string; en?: string }>;
    };
    keywords?: {
      values?: string[];
      zh?: string[];
      en?: string[];
    };
  };
  raw?: string;
};

export type KnowledgeDocument = {
  path: string;
  name: string;
  directory: string;
  frontmatter: KnowledgeFrontmatter;
  links: Array<{ text: string; target: string; line: number }>;
  sizeBytes: number;
  modifiedAt: string;
  reserved: boolean;
};

export type KnowledgeIssue = {
  severity: "error" | "warning" | string;
  code: string;
  path: string;
  line?: number;
  message: string;
};

export type KnowledgeValidationReport = {
  root: string;
  summary: KnowledgeSummary;
  issues: KnowledgeIssue[];
  checkedAt: string;
};

export type KnowledgeMaintenanceReport = {
  root: string;
  summary: KnowledgeSummary;
  issues: KnowledgeIssue[];
  staleDocuments: KnowledgeDocument[];
  largeDocuments: KnowledgeDocument[];
  duplicateRules: Array<{ text: string; paths: string[] }>;
  suggestedActions: string[];
  checkedAt: string;
};

export type KnowledgeRoutePreview = {
  task: string;
  matchedDomain?: string;
  requiredFiles: string[];
  optionalFiles: string[];
  reason: string;
  missingFiles: string[];
  routingDocuments: string[];
  matches?: KnowledgeContextItem[];
  terms?: string[];
  tokenBudget?: KnowledgeTokenBudget;
  loadedKnowledgeMarkdown?: string;
};

export type KnowledgeTokenBudget = {
  maxTokens: number;
  usedTokens: number;
};

export type KnowledgeContextItem = {
  projectId?: string;
  sourceId?: string;
  revision?: string;
  path: string;
  title: string;
  type?: string;
  domain?: string;
  heading?: string;
  startLine?: number;
  endLine?: number;
  score: number;
  tokens: number;
  required: boolean;
  reasons: string[];
  snippet?: string;
};

export type KnowledgeDirectoryResult = {
  query: string;
  entries: Array<{
    title: string;
    projectId: string;
    scope: "project" | "global" | "document";
    relationId?: string;
    targets: Array<{ projectId: string; path: string; symbol?: string; kind: string; purpose?: string; date?: string; status?: string }>;
  }>;
};

export type KnowledgeRetrievalResult = {
  query: string;
  mode: string;
  engine?: "gbrain" | "fts5" | string;
  scope?: "project" | "group" | string;
  projectIds?: string[];
  normalizedQuery?: string;
  sources?: Array<{
    projectId: string;
    sourceId: string;
    path: string;
    title?: string;
    revision?: string;
    score: number;
    snippet?: string;
  }>;
  degraded?: boolean;
  fallbackReason?: string;
  matchedDomain?: string;
  matchedAlias?: {
    alias?: string;
    pairedAlias?: string;
    domain?: string;
    source?: string;
  };
  confidence: number;
  terms: string[];
  required: KnowledgeContextItem[];
  optional: KnowledgeContextItem[];
  related: KnowledgeContextItem[];
  missingFiles: string[];
  omitted: Array<{ path: string; reason: string }>;
  routingDocuments: string[];
  loadedKnowledgeMarkdown: string;
  tokenBudget: KnowledgeTokenBudget;
  diagnostics?: {
    searched: Array<{
      projectId: string;
      reason: string;
      rawIndex: { state: string; refreshedAt?: string; reason?: string; truncated?: boolean };
      knowledgeBase: { engine: string; degraded: boolean; reason?: string };
      hits: { raw: number; knowledge: number };
    }>;
    notSearched: Array<{ projectId: string; reason: string }>;
    degraded: boolean;
    zeroHit: boolean;
    complete: boolean;
  };
  reason: string;
};

export type KnowledgeRenderNode = {
  path: string;
  title: string;
  type?: string;
  kind?: "directory" | "document" | string;
  indexDocument?: string;
  children?: KnowledgeRenderNode[];
};

export type KnowledgeRenderTree = {
  root: string;
  nodes: KnowledgeRenderNode[];
};

export type KnowledgeRenderedDocument = {
  path: string;
  title: string;
  frontmatter: KnowledgeFrontmatter;
  html: string;
  raw: string;
};

export type KnowledgeExportManifest = {
  projectId: string;
  projectRoot: string;
  sourceRoot: string;
  exportRoot: string;
  documentCount: number;
  sourceHash: string;
  exportedAt: string;
  summary: KnowledgeSummary;
};

export type KnowledgeExportData = {
  manifest: KnowledgeExportManifest;
  tree: KnowledgeRenderTree;
  validation: KnowledgeValidationReport;
  maintenance: KnowledgeMaintenanceReport;
};

export type ProjectInput = {
  name: string;
  path: string;
  projectType: TemplateProjectType;
  groupIds?: string[];
};

export type ProjectGroup = {
  id: string;
  name: string;
  projectIds: string[];
};

export type ProjectGroupInput = {
  name: string;
  projectIds?: string[];
};

export type TemplateProjectType = "general" | "go" | "unity" | "dotnet";

export type TemplateInitializationInput = {
  targetPath: string;
  projectType: TemplateProjectType;
};

export type TemplateInitializationWrite = {
  relativePath: string;
  sourcePath?: string;
  action: "create" | "update" | "unchanged" | "conflict" | "protected";
  reason?: string;
};

export type TemplateInitializationSummary = {
  create: number;
  update: number;
  unchanged: number;
  conflict: number;
  protected: number;
};

export type TemplateInitializationPreview = {
  planId: string;
  targetPath: string;
  projectType: TemplateProjectType;
  summary: TemplateInitializationSummary;
  writes: TemplateInitializationWrite[];
};

export type TemplateInitializationResult = {
  targetPath: string;
  projectType: TemplateProjectType;
  summary: TemplateInitializationSummary;
  writes: TemplateInitializationWrite[];
};

export type LocalDirectoryEntry = {
  name: string;
  path: string;
};

export type LocalDirectoriesResponse = {
  path: string;
  parent?: string;
  roots: LocalDirectoryEntry[];
  shortcuts: LocalDirectoryEntry[];
  entries: LocalDirectoryEntry[];
};

export type LocalDirectoryPickerResponse = {
  path: string;
  selected: boolean;
};

export type Origin = {
  templateId: string;
  baseVersion: number;
  baseHash: string;
};

export type ProjectCopyProjection = {
  client: "claude" | "codex" | "opencode" | "root" | string;
  path: string;
  hash?: string;
  status: "synced" | "drifted" | "legacy" | string;
  content?: string;
};

export type ProjectCopyIssue = {
  severity: "error" | "warning" | string;
  code: string;
  message: string;
};

export type ProjectCopy = {
  id: string;
  kind: ProjectCopyKind;
  name: string;
  origin: Origin | null;
  localVersion: number;
  syncMode: "manual";
  status: SyncStatus;
  ownership?: CopyOwnership;
  summary?: string;
  path: string;
  diff: string;
  unifiedDiff?: string;
  content?: string;
  templateContent?: string;
  retiredReason?: string;
  sourcePaths?: string[];
  projections?: ProjectCopyProjection[];
  issues?: ProjectCopyIssue[];
};

export type ProjectCopyCreateInput = {
  kind: ProjectCopyKind;
  name: string;
  slug?: string;
  summary?: string;
  content: string;
  codexContent?: string;
  targets?: string[];
};

export type ProjectCopyUpdateInput = {
  content: string;
  codexContent?: string;
  syncProjections?: boolean;
};

export type ProjectCopyPromoteInput = {
  name?: string;
  slug?: string;
  summary?: string;
  overwrite?: boolean;
};

export type ProjectCopyMutationResult = {
  project: Project;
  copy: ProjectCopy;
  copies: ProjectCopy[];
};

export type ProjectCopyDeleteResult = {
  project: Project;
  copies: ProjectCopy[];
  deletedPaths: string[];
};

export type ProjectCopyBatchDeleteResult = {
  project: Project;
  copies: ProjectCopy[];
  deletedCount: number;
  deletedPaths: string[];
};

export type ProjectCopyPromoteResult = {
  project: Project;
  copy: ProjectCopy;
  copies: ProjectCopy[];
  template: TemplateItem;
};

export type TemplateFleetPushItem = {
  projectId: string;
  projectName: string;
  action: "install" | "update" | "skip" | string;
  status: string;
  error?: string;
};

export type TemplateFleetPushResult = {
  template: TemplateItem;
  results: TemplateFleetPushItem[];
  projects: Project[];
};

export type ProjectConfigSet = Record<string, ProjectCopy[]>;

export type ProjectRescanResult = {
  project: Project;
  copies: ProjectCopy[];
};

export type ProjectTemplateSyncResult = ProjectRescanResult & {
  overwritten: number;
  created: number;
  skipped: number;
};

export type ProjectTemplateSyncAction =
  | "create"
  | "update"
  | "delete"
  | "unchanged"
  | "preserve_modified"
  | "preserve_unmanaged"
  | "skip_project_type"
  | "skip_protected";

export type ProjectTemplateSyncFile = {
  path: string;
  action: ProjectTemplateSyncAction | string;
  reason: string;
  templateHash?: string;
  targetHash?: string;
  unifiedDiff?: string;
};

export type ProjectTemplateSyncPreview = {
  planId: string;
  projectId: string;
  projectName: string;
  projectType: string;
  manifestSchemaVersion: number;
  templateRevision: string;
  lastSyncedRevision?: string;
  lastSyncedAt?: string;
  created: number;
  updated: number;
  deleted: number;
  unchanged: number;
  preserved: number;
  skipped: number;
  files: ProjectTemplateSyncFile[];
};

export type ProjectTemplateSyncApplyResult = ProjectRescanResult & {
  created: number;
  updated: number;
  deleted: number;
  unchanged: number;
  preserved: number;
  skipped: number;
  templateRevision: string;
  syncedAt: string;
};

export type ProjectTemplateReverseSyncAction =
  | "promote"
  | "conflict"
  | "unchanged"
  | "nexus_ahead"
  | "source_removed"
  | "project_missing"
  | "skip_project_type"
  | "skip_protected"
  | "skip_unsafe";

export type ProjectTemplateReverseSyncFile = {
  path: string;
  action: ProjectTemplateReverseSyncAction | string;
  reason: string;
  baseHash?: string;
  projectHash?: string;
  nexusHash?: string;
};

export type ProjectTemplateReverseSyncPreview = {
  planId: string;
  projectId: string;
  projectName: string;
  projectType: string;
  manifestSchemaVersion: number;
  templateRevision: string;
  lastSyncedRevision?: string;
  lastSyncedAt?: string;
  promoted: number;
  conflicts: number;
  unchanged: number;
  skipped: number;
  files: ProjectTemplateReverseSyncFile[];
};

export type ProjectTemplateReverseSyncApplyResult = ProjectRescanResult & {
  promoted: number;
  conflicts: number;
  unchanged: number;
  skipped: number;
  templateRevision: string;
  syncedAt: string;
};

export type BootstrapData = {
  templateLibrary: TemplateLibrary;
  projects: Project[];
  projectGroups: ProjectGroup[];
  projectConfigSets: ProjectConfigSet;
};

export type ModelRoute = {
  id: string;
  client: string;
  source: string;
  target: string;
  provider: string;
  endpoint: string;
  auth: string;
  status: string;
};

export type ModelRouteResolution = {
  routeId: string;
  client: string;
  sourceModel: string;
  targetModel: string;
  provider: string;
  endpoint: string;
  auth: string;
  passthrough: boolean;
};

export type InfrastructureItem = {
  id: "rtk" | "openwiki" | "gbrain" | "repomix" | string;
  name: string;
  kind: "token_proxy" | "code_context" | "knowledge_compiler" | "knowledge_graph" | "context_pack" | string;
  status: "ready" | "missing" | "not_installed" | "unhealthy" | "unknown" | string;
  summary: string;
  description: string;
  githubUrl: string;
  installCommand: string;
  commonCommands: string[];
  source: "built_in" | "third_party" | "custom" | string;
  installable: boolean;
  version?: string;
  executablePath?: string;
  executable?: string;
  lastCheckedAt?: string;
  output?: string;
};

export type InfrastructureResolutionCheck = {
  name: string;
  ok: boolean;
  detail?: string;
};

export type InfrastructureResolution = {
  githubUrl: string;
  repoId: number;
  fullName: string;
  defaultBranch: string;
  description?: string;
  suggestedId: string;
  suggestedName: string;
  ecosystem?: "pypi" | "npm" | string;
  package?: string;
  version?: string;
  executable?: string;
  requires?: string;
  verified: boolean;
  installable: boolean;
  reason?: string;
  installCommand?: string[];
  checks: InfrastructureResolutionCheck[];
  existingId?: string;
};

export type InfrastructureLLMStatus = {
  configured: boolean;
  model?: string;
  reason?: string;
};

export type InfrastructureJob = {
  id: string;
  githubUrl: string;
  fullName: string;
  model: string;
  status: "running" | "succeeded" | "failed" | "cancelled" | string;
  error?: string;
  executable?: string;
  summary?: string;
  steps: number;
  startedAt: string;
  endedAt?: string;
  logPath?: string;
  lines: string[];
  nextLine: number;
  item?: InfrastructureItem;
};

export type UserSkillTarget = {
  id: "claude" | "codex" | string;
  label: string;
  path: string;
  status: "installed" | "outdated" | "modified" | "unmanaged" | "not_installed" | string;
  managed: boolean;
  installedAt?: string;
};

export type UserSkillItem = {
  id: string;
  name: string;
  description: string;
  sourcePath: string;
  fileCount: number;
  sourceHash: string;
  targets: UserSkillTarget[];
};

export type KnowledgeScanRule = {
  pattern: string;
  action: "include" | "exclude";
  category?: string;
  priority?: string;
  reason?: string;
  confidence?: number;
  hard?: boolean;
};

export type KnowledgeSyncProfile = {
  version: number;
  knowledge: {
    root: string;
    language: string;
    updateMode: "proposal";
    defaultBranch: string;
  };
  discovery: {
    strategy: string;
    generatedFromRevision: string;
    generatedAt: string;
    reviewed: boolean;
    reviewedBy: string;
  };
  scan: {
    source: "git-tracked";
    rules: KnowledgeScanRule[];
    limits: { maxFileSizeKB: number; maxFilesPerRun: number };
  };
  instructions: { requiredTopics: string[]; additional: string };
  openWiki: { enabled: boolean; version: string };
  knowledgeGraph: {
    enabled: boolean;
    provider: "gbrain" | string;
    version: string;
    brain: string;
    sourceId: string;
    engine: "pglite" | string;
    transport: "stdio" | string;
    sync: {
      onProposalApplied: boolean;
      committedChangesOnly: boolean;
      retryMinutes: number;
      maxRetries: number;
    };
    export: {
      includeDomains: boolean;
      includeFeatures: boolean;
      includeCodeFacts: boolean;
      includeExternalEvidence: boolean;
    };
    query: {
      timeoutSeconds: number;
      maxResults: number;
      maxGraphDepth: number;
      shadowEnabled: boolean;
    };
    synthesis: { enabled: boolean; automatic: boolean };
    gaps: { enabled: boolean; createProposal: boolean };
  };
  schedule: { enabled: boolean; intervalMinutes: number; committedChangesOnly: boolean };
  ownership: { owners: string[]; requireApproval: boolean };
};

export type KnowledgeInventory = {
  revision: string;
  branch: string;
  trackedFiles: number;
  files: Array<{ path: string; category: string; size?: number }>;
  directoryStats: Array<{ path: string; fileCount: number; extensions: Record<string, number> }>;
  manifests: string[];
  readmes: string[];
  existingKnowledge: string[];
  extensions: Record<string, number>;
  truncated: boolean;
};

export type KnowledgeDiscoveryProposal = {
  revision: string;
  rules: KnowledgeScanRule[];
  requiredTopics: string[];
  uncertain: Array<{ path: string; reason: string; confidence: number }>;
  warnings: string[];
  aiRefined: boolean;
  inventory: KnowledgeInventory;
};

export type KnowledgeDiscoveryResponse = {
  proposal: KnowledgeDiscoveryProposal;
  profile: KnowledgeSyncProfile;
};

export type KnowledgeSyncState = {
  projectId: string;
  projectRoot: string;
  branch: string;
  lastProcessedCommit: string;
  lastKnowledgeHash: string;
  lastCheckedAt: string;
  lastSuccessfulAt: string;
  status: string;
  pendingProposalId?: string;
  compilerVersion: string;
  profileHash: string;
  lastError?: string;
};

export type KnowledgeSyncRun = {
  id: string;
  projectId: string;
  kind: string;
  trigger?: "manual" | "scheduled";
  requestedModel?: string;
  status: string;
  stage?: string;
  stageMessage?: string;
  progress?: number;
  branch: string;
  baseRevision?: string;
  targetRevision: string;
  changeClass?: string;
  reasonCode?: string;
  reason?: string;
  nextAction?: string;
  proposalId?: string;
  warnings: string[];
  error?: string;
  startedAt: string;
  updatedAt?: string;
  endedAt?: string;
};

export type KnowledgeProposalChange = {
  path: string;
  action: string;
  before?: string;
  after?: string;
  managedBy?: string;
  selected: boolean;
  applied?: boolean;
};

export type KnowledgeProposal = {
  directory?: boolean;
  requestedModel?: string;
  id: string;
  projectId: string;
  projectRoot: string;
  branch: string;
  baseRevision?: string;
  targetRevision: string;
  profileHash: string;
  compilerVersion: string;
  status: string;
  automatic?: boolean;
  changes: KnowledgeProposalChange[];
  evidence: Array<{ kind: string; source: string; summary: string; paths: string[]; revision?: string }>;
  validation: { valid: boolean; errors: string[]; warnings: string[] };
  warnings: string[];
  createdAt: string;
  resolvedAt?: string;
};

export type KnowledgeSyncResult = {
  state: KnowledgeSyncState;
  run: KnowledgeSyncRun;
  proposal?: KnowledgeProposal;
  message: string;
};

export type KnowledgeSyncProfileResponse = {
  exists: boolean;
  profile: KnowledgeSyncProfile;
};

export type KnowledgeGraphSyncState = {
  projectId: string;
  projectRoot: string;
  sourceId: string;
  providerSourceId: string;
  status: "disabled" | "uninitialized" | "pending" | "syncing" | "ready" | "degraded" | string;
  branch?: string;
  lastSyncedRevision?: string;
  pendingRevision?: string;
  lastSourceHash?: string;
  documents: number;
  documentHashes: Record<string, string>;
  lastAttemptAt?: string;
  lastSuccessfulAt?: string;
  lastError?: string;
};

export type KnowledgeGraphSyncRun = {
  id: string;
  projectId: string;
  sourceId: string;
  providerSourceId: string;
  status: string;
  revision?: string;
  sourceHash?: string;
  documents: number;
  created: number;
  updated: number;
  deleted: number;
  unchanged: number;
  attempt: number;
  error?: string;
  startedAt: string;
  endedAt?: string;
};

export type KnowledgeGraphSyncResult = {
  sourceId: string;
  providerSourceId?: string;
  documents: number;
  created: number;
  updated: number;
  deleted: number;
  unchanged: number;
};

export type KnowledgeGraphSyncResponse = {
  result: KnowledgeGraphSyncResult;
  state: KnowledgeGraphSyncState;
};

export type KnowledgeGraphSearchHit = {
  id: string;
  sourceId?: string;
  path?: string;
  title?: string;
  snippet?: string;
  score: number;
  metadata?: Record<string, unknown>;
};

export type KnowledgeGraphShadowBaseline = {
  matchedProject: boolean;
  matchedDomain?: string;
  sourceIds?: string[];
  paths: string[];
  requiredPaths: string[];
  scopedPaths?: string[];
  scopedRequiredPaths?: string[];
  missingPaths: string[];
  latencyMs: number;
  tokenCount: number;
};

export type KnowledgeGraphShadowRun = {
  id: string;
  projectId: string;
  sourceId: string;
  sourceIds?: string[];
  providerSourceId: string;
  scope?: "project" | "group" | "all" | string;
  groupId?: string;
  status: "running" | "ready" | "degraded" | string;
  query: string;
  normalizedQuery: string;
  fts5: KnowledgeGraphShadowBaseline;
  gbrain: {
    matchedProject: boolean;
    matchedDomain?: string;
    paths: string[];
    scopedPaths?: string[];
    hits: KnowledgeGraphSearchHit[];
    duplicatePaths: string[];
    latencyMs: number;
    timedOut: boolean;
    processRestarts: number;
    error?: string;
  };
  comparison: {
    domainMatched: boolean;
    pathOverlap: string[];
    requiredMatchedPaths: string[];
    missingExpectedPaths: string[];
    duplicateDocuments: string[];
    requiredDocumentPrecision: number;
    expectedDocumentCoverage: number;
  };
  startedAt: string;
  endedAt: string;
};

export type KnowledgeGraphShadowSummary = {
  projectId: string;
  runs: number;
  succeeded: number;
  degraded: number;
  timeouts: number;
  timeoutRate: number;
  domainMatchRate: number;
  averageRequiredPrecision: number;
  averageExpectedCoverage: number;
  duplicatePageRate: number;
  fts5P95LatencyMs: number;
  gbrainP95LatencyMs: number;
  maxObservedRestartCount: number;
};

export type KnowledgeGraphShadowSearchResponse = {
  retrieval: KnowledgeRetrievalResult;
  shadow: KnowledgeGraphShadowRun;
};

export type KnowledgeHistoryEntry = {
  at: string;
  commit?: string;
  ok: boolean;
  summary?: string;
  reason?: string;
};

export type KnowledgeStatus = {
  migrated: boolean;
  graph: {
    installed: boolean;
    version?: string;
    refreshedAt?: string;
    reason?: string;
    mcp: { ok: boolean; reason?: string };
  };
  sourceIndex: { state: string; files: number; truncated: boolean; refreshedAt?: string; reason?: string };
  map: {
    domains: number;
    entries: number;
    stale: number;
    generatorConfigured: boolean;
    job: { state: string; phase?: string; message?: string; done?: number; total?: number; startedAt?: string };
    maintenance: { lastHead?: string; lastError?: string };
  };
  history: Record<string, KnowledgeHistoryEntry[]>;
};

export type MigratePreflightItem = {
  id: string;
  name: string;
  ok: boolean;
  blocking: boolean;
  detail: string;
  hint: string;
};

export type MigratePreflight = {
  ok: boolean;
  items: MigratePreflightItem[];
};

export type MigrateStep = {
  id: string;
  name: string;
  status: string;
  detail?: string;
};

export type MigrateResult = {
  steps: MigrateStep[];
  mapJob?: { jobId: string };
};

export type MapReplacePreviewFile = {
  path: string;
  managedBy: string;
};

export type MapReplacePreview = {
  total: number;
  files: MapReplacePreviewFile[];
};