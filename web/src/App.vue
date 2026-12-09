<script setup lang="ts">
import { computed, defineComponent, h, onMounted, ref, type PropType, type VNode } from "vue";
import { NDataTable } from "naive-ui";
import {
  ApiError,
  addProjectCopyFromTemplate,
  adoptProjectCopy,
  alignProjectCopyProjections,
  applyTemplateInitialization,
  applyKnowledgeProposal,
  batchDeleteProjectCopies,
  checkKnowledgeUpdates,
  createProjectCopy,
  createTemplate,
  deleteProject as deleteProjectApi,
  deleteProjectCopy,
  deleteTemplate,
  detachProjectCopy,
  fetchBootstrap,
  fetchInfrastructure,
  fetchInfrastructureCatalog,
  fetchInfrastructureJob,
  fetchInfrastructureLLM,
  fetchKnowledgeProposals,
  fetchUserSkills,
  installUserSkill,
  uninstallUserSkill,
  fetchKnowledgeSyncProfile,
  fetchKnowledgeSyncRuns,
  fetchKnowledgeSyncStatus,
  fetchLocalDirectories,
  fetchNativeLocalDirectory,
  fetchModelRoutes,
  fetchProjectConfig,
  fetchProjectKnowledgeExport,
  fetchProjectKnowledgeExportDocument,
  getKnowledgeStatus,
  getMigratePreflight,
  migrateProject,
  getMapReplacePreview,
  regenerateMap,
  retrieveProjectKnowledge,
  findKnowledgeDirectory,
  previewTemplateInitialization,
  promoteProjectCopy,
  pushTemplateToProjects,
  refreshProjectKnowledgeExport,
  fetchSyncPreview,
  installCustomInfrastructure,
  installInfrastructure,
  importProject,
  resolveInfrastructure,
  startAgentInfrastructureInstall,
  cancelInfrastructureJob,
  initializeKnowledgePreview,
  discoverKnowledgePolicy,
  installGraphifyIntegration,
  rebuildKnowledgeGraph,
  resolveModelRoute,
  rejectKnowledgeProposal,
  rescanProject,
  syncProjectCopy,
  previewProjectTemplateSync,
  applyProjectTemplateSync,
  previewProjectTemplateReverseSync,
  applyProjectTemplateReverseSync,
  saveKnowledgeSyncProfile,
  updateProjectCopy,
  updateProjectGroups,
  updateTemplate,
  updateInfrastructure,
} from "./api";
import { projectDeleteImpactMessage, upsertProject } from "./project-state";
import { knowledgeJobPercent } from "./knowledge-progress";
import {
  buildTemplateFleetStatus,
  clientDisplayLabel,
  copyBadgeInfo,
  copyClients,
  copyHasDriftedProjection,
  defaultCreateSkeleton,
  effectiveOwnership,
  filterWorkbenchCopies,
  ownershipLabel,
  ownershipTone,
  parseUnifiedDiffLines,
  summarizeWorkbenchHealth,
  type TemplateFleetEntry,
  type WorkbenchClientFilter,
  type WorkbenchFilterTab,
} from "./harness-workbench";
import type {
  BootstrapData,
  InfrastructureItem,
  InfrastructureJob,
  InfrastructureLLMStatus,
  InfrastructureResolution,
  KnowledgeDirectoryResult,
  KnowledgeExportData,
  KnowledgeIssue,
  KnowledgeMaintenanceReport,
  KnowledgeRenderedDocument,
  KnowledgeRetrievalResult,
  KnowledgeRenderNode,
  KnowledgeRenderTree,
  KnowledgeValidationReport,
  KnowledgeDiscoveryResponse,
  KnowledgeProposal,
  KnowledgeSyncProfile,
  KnowledgeSyncRun,
  KnowledgeSyncState,
  KnowledgeStatus,
  KnowledgeHistoryEntry,
  MigratePreflight,
  MapReplacePreview,
  MapReplacePreviewFile,
  LocalDirectoryEntry,
  LocalDirectoriesResponse,
  ModelRoute,
  ModelRouteResolution,
  Project,
  ProjectCopy,
  ProjectCopyKind,
  ProjectGroup,
  ProjectInput,
  ProjectTemplateSyncFile,
  ProjectTemplateSyncPreview,
  ProjectTemplateReverseSyncPreview,
  SyncStatus,
  TemplateFleetPushItem,
  TemplateInput,
  TemplateInitializationPreview,
  TemplateInitializationResult,
  TemplateProjectType,
  TemplateItem,
  TemplateKind,
  TemplateLibrary,
  UserSkillItem,
} from "./types";

type Page =
  | "projects"
  | "agents"
  | "rules"
  | "skills"
  | "user-skills"
  | "infrastructure"
  | "model-routes"
  | "project-detail"
  | "project-agents"
  | "project-rules"
  | "project-skills"
  | "project-knowledge";

type DrawerMode =
  | "template"
  | "project-copy"
  | "sync-preview"
  | "template-sync-preview"
  | "template-reverse-preview"
  | "route"
  | "proxy-test"
  | "infrastructure"
  | "infrastructure-catalog"
  | null;

const KnowledgeTreeView = defineComponent({
  name: "KnowledgeTreeView",
  props: {
    nodes: { type: Array as PropType<KnowledgeRenderNode[]>, required: true },
    selectedPath: { type: String, default: "" },
  },
  emits: ["open"],
  setup(props, { emit }) {
    const manuallyOpen = ref<Set<string>>(new Set());
    const manuallyClosed = ref<Set<string>>(new Set());
    const nodeContainsSelected = (node: KnowledgeRenderNode): boolean => {
      const target = node.kind === "directory" ? node.indexDocument || "" : node.path;
      return target === props.selectedPath || (node.children ?? []).some(nodeContainsSelected);
    };
    const isOpen = (node: KnowledgeRenderNode) =>
      node.kind !== "directory" ||
      manuallyOpen.value.has(node.path) ||
      (!manuallyClosed.value.has(node.path) && nodeContainsSelected(node));
    const toggleDirectory = (node: KnowledgeRenderNode) => {
      const nextOpen = new Set(manuallyOpen.value);
      const nextClosed = new Set(manuallyClosed.value);
      if (isOpen(node)) {
        nextOpen.delete(node.path);
        nextClosed.add(node.path);
      } else {
        nextClosed.delete(node.path);
        nextOpen.add(node.path);
      }
      manuallyOpen.value = nextOpen;
      manuallyClosed.value = nextClosed;
    };
    const renderNodes = (nodes: KnowledgeRenderNode[], depth = 0): VNode[] =>
      nodes.map((node) => {
        const target = node.kind === "directory" ? node.indexDocument || "" : node.path;
        const active = !!target && props.selectedPath === target;
        const isDirectory = node.kind === "directory";
        const open = isOpen(node);
        return h("div", { class: ["kb-tree-entry", isDirectory ? "directory" : "document"] }, [
          h("div", { class: ["kb-tree-row", { active }], style: { paddingLeft: `${4 + depth * 14}px` } }, [
            h(
              "button",
              {
                class: ["kb-tree-toggle", { hidden: !isDirectory }],
                type: "button",
                onClick: () => isDirectory && toggleDirectory(node),
                title: open ? "Collapse" : "Expand",
              },
              isDirectory ? (open ? "⌄" : "›") : "",
            ),
            h(
              "button",
              {
                class: ["kb-tree-button", { active, disabled: !target }],
                type: "button",
                disabled: !target,
                onClick: () => target && emit("open", node),
              },
              [
                h("span", { class: "kb-tree-title" }, node.title),
                node.type && !isDirectory ? h("span", { class: "kb-tree-type" }, node.type) : null,
              ],
            ),
          ]),
          ...(node.children?.length && open ? renderNodes(node.children, depth + 1) : []),
        ]);
      });
    return () => h("div", { class: "kb-tree-view" }, renderNodes(props.nodes));
  },
});

const emptyLibrary: TemplateLibrary = {
  agents: [],
  rules: [],
  skills: [],
};

const activePage = ref<Page>("projects");
const selectedProjectId = ref("");
const COLLAPSED_PROJECTS_STORAGE_KEY = "nexus.sidebar.collapsed-projects";

function readCollapsedProjectIds(): Set<string> {
  try {
    const raw = window.localStorage.getItem(COLLAPSED_PROJECTS_STORAGE_KEY);
    if (!raw) return new Set();
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return new Set();
    return new Set(parsed.filter((value): value is string => typeof value === "string"));
  } catch {
    return new Set();
  }
}

const collapsedProjectIds = ref<Set<string>>(readCollapsedProjectIds());
const loading = ref(true);
const error = ref("");
const toast = ref("");
const drawerMode = ref<DrawerMode>(null);
const showImportModal = ref(false);
const importBusy = ref(false);
const importError = ref("");
const importProgress = ref({ stage: "", percent: 0, indeterminate: false });
const showTemplateInitializerModal = ref(false);
const templateInitializerBusy = ref(false);
const templateInitializerError = ref("");
const showDirectoryBrowser = ref(false);
const directoryBrowser = ref<LocalDirectoriesResponse | null>(null);
const directoryBrowserLoading = ref(false);
const directoryBrowserError = ref("");
const directoryAddress = ref("");
const selectedDirectoryPath = ref("");
const nativePickerTimeout = 2500;

const templateLibrary = ref<TemplateLibrary>(emptyLibrary);
const projects = ref<Project[]>([]);
const projectGroups = ref<ProjectGroup[]>([]);
const projectConfigSets = ref<Record<string, ProjectCopy[]>>({});
const projectTemplateSyncing = ref(false);
const projectTemplateSyncPreview = ref<ProjectTemplateSyncPreview | null>(null);
const projectTemplateSyncError = ref("");
const projectTemplateReverseSyncPreview = ref<ProjectTemplateReverseSyncPreview | null>(null);
const projectTemplateReverseSyncError = ref("");
const infrastructureItems = ref<InfrastructureItem[]>([]);
const availableInfrastructureItems = ref<InfrastructureItem[]>([]);
const infraCandidatePicked = ref(false);
const modelRoutes = ref<ModelRoute[]>([]);

const selectedTemplateKind = ref<TemplateKind>("agents");
const selectedTemplate = ref<TemplateItem | null>(null);
const templateForm = ref<TemplateInput>({});
const templateDrawerTab = ref<"editor" | "fleet">("editor");
const selectedFleetProjectIds = ref<string[]>([]);
const fleetPushBusy = ref(false);
const fleetPushResults = ref<TemplateFleetPushItem[]>([]);
const selectedProjectCopy = ref<ProjectCopy | null>(null);
const syncPreview = ref<ProjectCopy[]>([]);

// Harness workbench state
const workbenchTab = ref<WorkbenchFilterTab>("all");
const workbenchClientFilter = ref<WorkbenchClientFilter>("all");
const workbenchSearch = ref("");
const batchSelectMode = ref(false);
const selectedBatchCopyIds = ref<string[]>([]);
const showBatchDeleteModal = ref(false);
const batchDeleteBusy = ref(false);
const batchDeleteError = ref("");

// Project copy drawer editor / diff / promote state
const copyDrawerTab = ref<"content" | "diff" | "files">("content");
const copyEditing = ref(false);
const copyEditorContent = ref("");
const copyEditorCodexContent = ref("");
const copyEditorSyncProjections = ref(true);
const copyActionBusy = ref(false);
const copyActionError = ref("");
const showPromotePanel = ref(false);
const promoteForm = ref({ name: "", slug: "", summary: "", overwrite: false });

// Create project-owned config modal state
const showCreateCopyModal = ref(false);
const createCopyBusy = ref(false);
const createCopyError = ref("");
const createCopyForm = ref<{
  kind: ProjectCopyKind;
  name: string;
  slug: string;
  summary: string;
  targets: string[];
  content: string;
  codexContent: string;
}>({
  kind: "rule",
  name: "",
  slug: "",
  summary: "",
  targets: ["claude", "codex"],
  content: "",
  codexContent: "",
});

// Add from template library modal state
const showAddFromTemplateModal = ref(false);
const addTemplateSearch = ref("");
const addTemplateBusyId = ref("");
const addTemplateError = ref("");

// Fine-grained Sync Center state
const selectedSyncPaths = ref<string[]>([]);
const expandedSyncDiffPaths = ref<string[]>([]);
const knowledgeExport = ref<KnowledgeExportData | null>(null);
const knowledgeDocument = ref<KnowledgeRenderedDocument | null>(null);
const knowledgeDirectory = ref<KnowledgeDirectoryResult | null>(null);
const knowledgeRouteTask = ref("");
const selectedKnowledgePath = ref("");
const knowledgeSearch = ref("");
const activeKnowledgeView = ref<"docs" | "sync" | "check" | "routing" | "maintenance" | "source">("docs");
const knowledgeBusy = ref(false);
type KnowledgeOperationKind = "adopt" | "enrich" | "initialize" | "check" | "auto-enrich";
type KnowledgeOperationState = {
  operation: KnowledgeOperationKind;
  usesOpenWiki: boolean;
  startedAt: number;
  elapsedSeconds: number;
  progressRun: KnowledgeSyncRun | null;
  graphRebuildInProgress: boolean;
};
const knowledgeOperationsByProject = ref<Record<string, KnowledgeOperationState>>({});
const currentKnowledgeOperation = computed(() => {
  const projectId = currentProject.value?.id;
  return projectId ? knowledgeOperationsByProject.value[projectId] ?? null : null;
});
const knowledgeError = ref("");
const knowledgeStatus = ref<KnowledgeStatus | null>(null);
const knowledgeStatusError = ref("");
const knowledgeMigratePreflight = ref<MigratePreflight | null>(null);
const knowledgeMigrateBusy = ref(false);
const knowledgeMigrateMessage = ref("");
const knowledgeReplacePreview = ref<MapReplacePreview | null>(null);
const knowledgeRegenerateBusy = ref(false);
const knowledgeRegenerateSubmitting = ref(false);
const knowledgeRegenerateMessage = ref("");
const knowledgeQuery = ref("");
const knowledgeQueryResult = ref<KnowledgeRetrievalResult | null>(null);
const knowledgeQueryError = ref("");
const knowledgeQueryBusy = ref(false);
const knowledgeHistoryKinds = ["graph", "map", "regenerate", "migrate"] as const;
let knowledgeStatusTimer: ReturnType<typeof setTimeout> | null = null;
let knowledgeClockTimer: ReturnType<typeof setInterval> | null = null;
const knowledgeClock = ref(Date.now());
const knowledgeStatusLoading = ref(false);

function stopKnowledgeStatusPolling() {
  if (knowledgeStatusTimer !== null) {
    clearTimeout(knowledgeStatusTimer);
    knowledgeStatusTimer = null;
  }
  if (knowledgeClockTimer !== null) {
    clearInterval(knowledgeClockTimer);
    knowledgeClockTimer = null;
  }
}

async function loadKnowledgeStatus(projectId = currentProject.value?.id ?? "", options: { silent?: boolean } = {}) {
  if (!projectId || (!options.silent && knowledgeStatusLoading.value)) return;
  // Background polling stays silent so the refresh button does not blink every
  // couple of seconds while a map task runs.
  if (!options.silent) knowledgeStatusLoading.value = true;
  try {
    const status = await getKnowledgeStatus(projectId);
    if (currentProject.value?.id !== projectId || activePage.value !== "project-knowledge") return;
    knowledgeStatus.value = status;
    knowledgeStatusError.value = "";
    scheduleKnowledgeStatusPolling(projectId, status);
  } catch (err) {
    knowledgeStatusError.value = errorMessage(err);
  } finally {
    if (!options.silent) knowledgeStatusLoading.value = false;
  }
}

function scheduleKnowledgeStatusPolling(projectId: string, status: KnowledgeStatus) {
  stopKnowledgeStatusPolling();
  if (status.map.job.state !== "running") return;
  knowledgeClock.value = Date.now();
  knowledgeClockTimer = setInterval(() => {
    knowledgeClock.value = Date.now();
  }, 1000);
  knowledgeStatusTimer = setTimeout(() => {
    void loadKnowledgeStatus(projectId, { silent: true });
  }, 2000);
}

// The regenerate request is accepted slightly before the job shows up as
// running, so poll once more even if the immediate status read still looks idle.
function pollKnowledgeStatusSoon(projectId: string, delay = 1500) {
  if (knowledgeStatusTimer !== null) {
    clearTimeout(knowledgeStatusTimer);
  }
  if (knowledgeClockTimer === null) {
    knowledgeClock.value = Date.now();
    knowledgeClockTimer = setInterval(() => {
      knowledgeClock.value = Date.now();
    }, 1000);
  }
  knowledgeStatusTimer = setTimeout(() => {
    void loadKnowledgeStatus(projectId, { silent: true });
  }, delay);
}

function formatKnowledgeElapsed(startedAt: string | undefined): string {
  if (!startedAt) return "-";
  const started = Date.parse(startedAt);
  if (Number.isNaN(started)) return "-";
  const seconds = Math.max(0, Math.floor((knowledgeClock.value - started) / 1000));
  const minutes = Math.floor(seconds / 60);
  return minutes > 0 ? `${minutes} 分 ${seconds % 60} 秒` : `${seconds} 秒`;
}

const knowledgePhaseSteps = [
  { id: "scan", label: "扫描" },
  { id: "generate", label: "生成" },
  { id: "convert", label: "转换" },
  { id: "write", label: "写入" },
] as const;

const knowledgeQueryExamples = ["LoadUid", "RtmClient", "WebGL"];

const knowledgePreviewExpanded = ref(false);
const knowledgeHistoryExpanded = ref<Record<string, boolean>>({});

const knowledgeJob = computed(() => knowledgeStatus.value?.map.job ?? null);

const knowledgeReplaceSummary = computed(() => {
  const files = knowledgeReplacePreview.value?.files ?? [];
  const handwritten = files.filter((file) => isHandwrittenKnowledgeMapFile(file)).length;
  return { total: files.length, handwritten, managed: files.length - handwritten };
});

const knowledgePreviewFiles = computed(() => {
  const files = knowledgeReplacePreview.value?.files ?? [];
  return knowledgePreviewExpanded.value ? files : files.slice(0, 8);
});

function knowledgePhaseIndex(phase: string | undefined): number {
  switch (phase) {
    case "plan":
    case "generate":
      return 1;
    case "convert":
      return 2;
    case "write":
      return 3;
    case "done":
      return knowledgePhaseSteps.length;
    default:
      return 0;
  }
}

function knowledgePhaseLabel(phase: string | undefined): string {
  switch (phase) {
    case "plan":
      return "规划领域";
    case "generate":
      return "生成导航";
    case "convert":
      return "转换地图";
    case "write":
      return "写入文档";
    case "done":
      return "完成";
    default:
      return "扫描文件";
  }
}

// knowledgeJobPercent blends the phase into a single 0-100 number so the bar
// moves forward instead of restarting when OpenWiki finishes one phase.
const knowledgeJobProgress = computed(() => knowledgeJobPercent(knowledgeJob.value));

const knowledgeJobPercentValue = computed(() => {
  const value = knowledgeJobProgress.value;
  return value === null ? null : Math.round(value);
});

const knowledgeOperationVisible = computed(() => knowledgeJob.value?.state === "running");

// Before the job shows up in the status response there is nothing live to show:
// reusing the previous run's phase, percent or elapsed time would look like the
// new run is already finished.
const knowledgeDisplayPhase = computed(() => (knowledgeOperationVisible.value ? knowledgeJob.value?.phase : undefined));
const knowledgeDisplayPercent = computed(() => (knowledgeOperationVisible.value ? knowledgeJobPercentValue.value : null));

const knowledgeStarting = computed(() => knowledgeRegenerateSubmitting.value);

const knowledgeOperationShown = computed(() => knowledgeOperationVisible.value || knowledgeStarting.value);

function useKnowledgeQueryExample(value: string) {
  knowledgeQuery.value = value;
  void runKnowledgeQuery();
}

function knowledgeHistoryEntries(kind: string): KnowledgeHistoryEntry[] {
  const entries = knowledgeStatus.value?.history[kind] ?? [];
  return knowledgeHistoryExpanded.value[kind] ? entries : entries.slice(0, 5);
}

function toggleKnowledgeHistory(kind: string) {
  knowledgeHistoryExpanded.value = {
    ...knowledgeHistoryExpanded.value,
    [kind]: !knowledgeHistoryExpanded.value[kind],
  };
}

function knowledgeHitCount(result: KnowledgeRetrievalResult | null, key: "raw" | "knowledge"): number {
  return (result?.diagnostics?.searched ?? []).reduce((total, item) => total + (item.hits?.[key] ?? 0), 0);
}

async function loadKnowledgeMigratePreflight() {
  if (!currentProject.value) return;
  knowledgeMigrateBusy.value = true;
  knowledgeMigrateMessage.value = "";
  try {
    knowledgeMigratePreflight.value = await getMigratePreflight(currentProject.value.id);
  } catch (err) {
    knowledgeMigrateMessage.value = errorMessage(err);
  } finally {
    knowledgeMigrateBusy.value = false;
  }
}

async function runKnowledgeMigrate() {
  if (!currentProject.value || !knowledgeMigratePreflight.value?.ok) return;
  const projectId = currentProject.value.id;
  knowledgeMigrateBusy.value = true;
  knowledgeMigrateMessage.value = "正在迁移...";
  try {
    const result = await migrateProject(projectId);
    knowledgeMigrateMessage.value = result.steps.map((step) => `${step.name}: ${step.status}`).join("；");
    knowledgeMigratePreflight.value = null;
    await loadKnowledgeStatus(projectId);
  } catch (err) {
    knowledgeMigrateMessage.value = errorMessage(err);
  } finally {
    knowledgeMigrateBusy.value = false;
  }
}

async function prepareKnowledgeRegenerate() {
  if (!currentProject.value) return;
  knowledgeRegenerateBusy.value = true;
  knowledgeRegenerateMessage.value = "";
  knowledgePreviewExpanded.value = false;
  try {
    knowledgeReplacePreview.value = await getMapReplacePreview(currentProject.value.id);
  } catch (err) {
    knowledgeRegenerateMessage.value = errorMessage(err);
  } finally {
    knowledgeRegenerateBusy.value = false;
  }
}

function cancelKnowledgeRegenerate() {
  knowledgeReplacePreview.value = null;
}

async function confirmKnowledgeRegenerate() {
  if (!currentProject.value) return;
  const projectId = currentProject.value.id;
  knowledgeRegenerateBusy.value = true;
  knowledgeRegenerateSubmitting.value = true;
  knowledgeReplacePreview.value = null;
  try {
    await regenerateMap(projectId);
    knowledgeRegenerateMessage.value = "";
    await loadKnowledgeStatus(projectId, { silent: true });
    // Keep the "starting" card on screen until the job is really visible as
    // running, otherwise it flickers away between the request and the poll.
    for (let attempt = 0; attempt < 5 && knowledgeStatus.value?.map.job.state !== "running"; attempt += 1) {
      await new Promise((resolve) => setTimeout(resolve, 800));
      await loadKnowledgeStatus(projectId, { silent: true });
    }
    if (knowledgeStatus.value?.map.job.state !== "running") {
      pollKnowledgeStatusSoon(projectId, 1200);
    }
  } catch (err) {
    knowledgeRegenerateMessage.value = errorMessage(err);
  } finally {
    knowledgeRegenerateBusy.value = false;
    knowledgeRegenerateSubmitting.value = false;
  }
}

async function runKnowledgeQuery() {
  if (!currentProject.value || !knowledgeQuery.value.trim() || knowledgeQueryBusy.value) return;
  knowledgeQueryBusy.value = true;
  knowledgeQueryError.value = "";
  try {
    knowledgeQueryResult.value = await retrieveProjectKnowledge(currentProject.value.id, knowledgeQuery.value.trim(), "context", 6000);
  } catch (err) {
    knowledgeQueryError.value = errorMessage(err);
    knowledgeQueryResult.value = null;
  } finally {
    knowledgeQueryBusy.value = false;
  }
}

function knowledgeHistoryLabel(kind: string): string {
  switch (kind) {
    case "graph":
      return "图谱刷新";
    case "map":
      return "地图维护";
    case "regenerate":
      return "重新生成";
    case "migrate":
      return "迁移";
    default:
      return kind;
  }
}

function isHandwrittenKnowledgeMapFile(file: MapReplacePreviewFile): boolean {
  return file.managedBy !== "nexus-map";
}

function knowledgeSearchedProjectIds(result: KnowledgeRetrievalResult | null): string {
  const searched = result?.diagnostics?.searched ?? [];
  return searched.map((item) => item.projectId).join(", ") || "-";
}

function knowledgeNotSearchedText(result: KnowledgeRetrievalResult | null): string {
  const notSearched = result?.diagnostics?.notSearched ?? [];
  return notSearched.map((item) => `${item.projectId || "-"}: ${item.reason}`).join("; ") || "-";
}
const knowledgeSyncProfile = ref<KnowledgeSyncProfile | null>(null);
const knowledgeSyncProfileExists = ref(false);
const knowledgeSyncStatus = ref<KnowledgeSyncState | null>(null);
const knowledgeDiscovery = ref<KnowledgeDiscoveryResponse | null>(null);
const knowledgeSyncRuns = ref<KnowledgeSyncRun[]>([]);
const knowledgeRunGroups = computed(() => {
  const regular: KnowledgeSyncRun[] = [];
  const routine: KnowledgeSyncRun[] = [];
  for (const run of knowledgeSyncRuns.value) {
    const quietCheck = run.kind === "check" && run.status === "succeeded" && run.trigger !== "manual"
      && !run.error && !run.warnings.length
      && ["pending_proposal_valid", "head_unchanged"].includes(run.reasonCode ?? "");
    (quietCheck ? routine : regular).push(run);
  }
  return [{ routine: false, runs: regular }, { routine: true, runs: routine }].filter((group) => group.runs.length);
});
const projectHasRunningInitialization = computed(() =>
  currentKnowledgeOperation.value?.operation === "initialize"
  || knowledgeSyncRuns.value.some((run) => run.kind === "initialize" && run.status === "running"),
);
const knowledgeProposals = ref<KnowledgeProposal[]>([]);
const selectedKnowledgeProposal = ref<KnowledgeProposal | null>(null);
const selectedKnowledgeProposalPaths = ref<string[]>([]);
const applyingKnowledgeProposal = ref(false);
const knowledgeProposalFeedback = ref<{ projectId: string; proposalId: string; message: string; failed: boolean } | null>(null);
const currentKnowledgeProposalFeedback = computed(() => {
  const feedback = knowledgeProposalFeedback.value;
  return feedback && feedback.projectId === currentProject.value?.id
    && feedback.proposalId === selectedKnowledgeProposal.value?.id ? feedback : null;
});
const knowledgeProposalPending = computed(() =>
  ["pending", "partially_applied"].includes(selectedKnowledgeProposal.value?.status ?? ""),
);
const knowledgeProposalCanApply = computed(() => {
  const validation = selectedKnowledgeProposal.value?.validation;
  return knowledgeProposalPending.value && !!validation?.valid && validation.errors.length === 0;
});
const knowledgeProposalRemaining = computed(() =>
  selectedKnowledgeProposal.value?.changes.filter((change) => !change.applied).length ?? 0,
);
const knowledgeProposalActionBusy = computed(() =>
  applyingKnowledgeProposal.value || knowledgeBusy.value || !!currentKnowledgeOperation.value,
);
const knowledgeExternalReferences = ref("");
const knowledgeGenerationModel = ref("");
const selectedRoute = ref<ModelRoute | null>(null);
const proxyResult = ref<ModelRouteResolution | null>(null);
const proxyError = ref("");
const routeSaveFeedback = ref("");
const selectedInfrastructure = ref<InfrastructureItem | null>(null);
const infrastructureBusy = ref(false);
const infrastructureFeedback = ref("");
const infraGitHubUrl = ref("");
const infraResolution = ref<InfrastructureResolution | null>(null);
const infraInstallResult = ref<InfrastructureItem | null>(null);
const infraResolving = ref(false);
const infraResolveError = ref("");
const infraActionError = ref("");
const infraLLM = ref<InfrastructureLLMStatus | null>(null);
const infraJob = ref<InfrastructureJob | null>(null);
const infraJobRunning = computed(() => infraJob.value?.status === "running");
let infraJobTimer: number | undefined;
let infraJobCursor = 0;
let infraJobPolling = false;
const userSkills = ref<UserSkillItem[]>([]);
const userSkillBusyId = ref("");
const importForm = ref<ProjectInput>({
  name: "",
  path: "",
  projectType: "general",
});
const importGroupIds = ref<string[]>([]);
const projectGroupMembershipIds = ref<string[]>([]);

const templateInitializerForm = ref<{ targetPath: string; projectType: TemplateProjectType }>({
  targetPath: "",
  projectType: "general",
});
const templateInitializerPreview = ref<TemplateInitializationPreview | null>(null);
const templateInitializerResult = ref<TemplateInitializationResult | null>(null);
const directorySelectionTarget = ref<"import" | "template-initializer">("import");

const syncOrder: SyncStatus[] = ["synced", "template_updated", "project_modified", "diverged", "detached"];

const projectResourceKindByPage: Partial<Record<Page, ProjectCopyKind>> = {
  "project-agents": "agent",
  "project-rules": "rule",
  "project-skills": "skill",
};

const templateKindByPage: Partial<Record<Page, TemplateKind>> = {
  agents: "agents",
  rules: "rules",
  skills: "skills",
};

const currentProject = computed(() => {
  return projects.value.find((project) => project.id === selectedProjectId.value) ?? projects.value[0];
});

const currentProjectGroups = computed(() => {
  const projectId = currentProject.value?.id;
  if (!projectId) return [];
  return projectGroups.value.filter((group) => group.projectIds.includes(projectId));
});

const currentProjectCopies = computed(() => {
  if (!currentProject.value) return [];
  return projectConfigSets.value[currentProject.value.id] ?? [];
});

const currentProjectResourceCopies = computed(() => {
  const kind = projectResourceKindByPage[activePage.value];
  if (!kind) return currentProjectCopies.value;
  return currentProjectCopies.value.filter((copy) => copy.kind === kind);
});

const currentProjectResourceKind = computed<ProjectCopyKind>(() => {
  return projectResourceKindByPage[activePage.value] ?? "rule";
});

const currentProjectHealth = computed(() => summarizeWorkbenchHealth(currentProjectCopies.value));

const currentProjectResourceHealth = computed(() => summarizeWorkbenchHealth(currentProjectResourceCopies.value));

const filteredProjectResourceCopies = computed(() => {
  return filterWorkbenchCopies(currentProjectResourceCopies.value, {
    tab: workbenchTab.value,
    client: workbenchClientFilter.value,
    search: workbenchSearch.value,
  });
});

const selectedBatchCopies = computed(() => {
  const wanted = new Set(selectedBatchCopyIds.value);
  return currentProjectResourceCopies.value.filter((copy) => wanted.has(copy.id));
});

const selectedBatchDeletePaths = computed(() => {
  const paths = new Set<string>();
  for (const copy of selectedBatchCopies.value) {
    if (copy.projections?.length) {
      for (const proj of copy.projections) {
        if (proj.path) paths.add(proj.path);
      }
    } else if (copy.path) {
      paths.add(copy.path);
    }
    for (const src of copy.sourcePaths ?? []) {
      if (src) paths.add(src);
    }
  }
  return [...paths].sort();
});

const availableTemplatesForCurrentKind = computed(() => {
  const kindMap: Record<ProjectCopyKind, TemplateKind> = {
    agent: "agents",
    rule: "rules",
    skill: "skills",
  };
  const items = templateLibrary.value[kindMap[currentProjectResourceKind.value]] ?? [];
  const query = addTemplateSearch.value.trim().toLowerCase();
  const installedIds = new Set(
    currentProjectResourceCopies.value
      .map((copy) => copy.origin?.templateId)
      .filter((id): id is string => Boolean(id)),
  );
  return items
    .filter((item) => {
      if (!query) return true;
      return `${item.name} ${item.id} ${item.summary}`.toLowerCase().includes(query);
    })
    .map((item) => ({
      item,
      installed: installedIds.has(item.id),
    }));
});

const selectedTemplateFleet = computed<TemplateFleetEntry[]>(() => {
  if (!selectedTemplate.value) return [];
  return buildTemplateFleetStatus(selectedTemplate.value, projects.value, projectConfigSets.value);
});

const selectedCopyDiffLines = computed(() => parseUnifiedDiffLines(selectedProjectCopy.value?.unifiedDiff));

const selectedCopyOwnership = computed(() =>
  selectedProjectCopy.value ? effectiveOwnership(selectedProjectCopy.value) : "project_owned",
);

function projectHealthFor(projectId: string) {
  return summarizeWorkbenchHealth(projectConfigSets.value[projectId] ?? []);
}

function projectKindHealthFor(projectId: string, kind: ProjectCopyKind) {
  const copies = (projectConfigSets.value[projectId] ?? []).filter((copy) => copy.kind === kind);
  return summarizeWorkbenchHealth(copies);
}

const currentTemplateKind = computed(() => templateKindByPage[activePage.value] ?? "agents");

const currentTemplateItems = computed<TemplateItem[]>(() => {
  const kind = templateKindByPage[activePage.value];
  return kind ? templateLibrary.value[kind] : [];
});

const syncSummary = computed(() => {
  return syncOrder.map((status) => ({
    status,
    count: currentProjectCopies.value.filter((copy) => copy.status === status).length,
  }));
});

const focusCopies = computed(() => {
  const priority: Record<SyncStatus, number> = {
    template_updated: 0,
    diverged: 1,
    project_modified: 2,
    detached: 3,
    synced: 4,
  };
  return [...currentProjectCopies.value]
    .sort((left, right) => priority[left.status] - priority[right.status])
    .slice(0, 5);
});

const breadcrumb = computed(() => {
  if (activePage.value.startsWith("project-") && currentProject.value) {
    const leaf =
      activePage.value === "project-detail"
        ? "Overview"
        : activePage.value.replace("project-", "").replace(/^\w/, (char) => char.toUpperCase());
    return ["Projects", currentProject.value.name, leaf];
  }
  if (activePage.value === "infrastructure") return ["System", "Infrastructure"];
  if (activePage.value === "user-skills") return ["System", "Global Skills"];
  if (activePage.value === "model-routes") return ["System", "Model Proxy"];
  if (activePage.value === "projects") return ["Projects"];
  return ["Template Library", pageTitle(activePage.value)];
});

function formatShortDate(value: string): string {
  if (!value) return "-";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return `${String(date.getMonth() + 1).padStart(2, "0")}/${String(date.getDate()).padStart(2, "0")}`;
}

function formatDateTime(value: string): string {
  if (!value) return "-";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString();
}


const templateDrawerReadOnly = computed(() => false);

function pageTitle(page: Page): string {
  const titles: Record<Page, string> = {
    projects: "Projects",
    agents: "Agents",
    rules: "Rules",
    skills: "Skills",
    "user-skills": "Global Skills",
    infrastructure: "Infrastructure",
    "model-routes": "Model Proxy",
    "project-detail": "Overview",
    "project-agents": "Agents",
    "project-rules": "Rules",
    "project-skills": "Skills",
    "project-knowledge": "Knowledge Base",
  };
  return titles[page];
}

function kindLabel(kind: string): string {
  return {
    agent: "Agent",
    agents: "Agent",
    rule: "Rule",
    rules: "Rule",
    skill: "Skill",
    skills: "Skill",
  }[kind] ?? kind;
}

function templateUsageCount(templateId: string): number {
  return Object.values(projectConfigSets.value)
    .flat()
    .filter((copy) => copy.origin?.templateId === templateId).length;
}

function templateFooterChips(item: TemplateItem): string[] {
  if (item.kind === "agent") {
    return [item.modelTier ?? "model route", `${item.rulesCount ?? 0} rules`, `${item.skillsCount ?? 0} skills`];
  }
  if (item.kind === "skill") {
    const agentCount = item.applicableAgents?.length ?? 0;
    return agentCount > 0 ? [`${agentCount} roles`, `v${item.version}`] : [`v${item.version}`];
  }
  if (item.kind === "rule") {
    return [`v${item.version}`];
  }
  return [`v${item.version}`];
}

function agentModelClass(item: TemplateItem): string {
  if (item.kind !== "agent") return "";
  return modelClassForTier(item.modelTier);
}

function projectCopyModelClass(copy: ProjectCopy): string {
  if (copy.kind !== "agent") return "";
  return modelClassForTier(templateForProjectCopy(copy)?.modelTier);
}

function modelClassForTier(modelTier?: string): string {
  const normalized = (modelTier ?? "").toLowerCase();
  if (normalized.includes("mini") || normalized.includes("flash")) return "model-mini";
  if (normalized.includes("5.4") || normalized.includes("pro") || normalized.includes("deepseek") || normalized.includes("glm")) return "model-pro";
  return "model-direct";
}

function templateForProjectCopy(copy: ProjectCopy): TemplateItem | undefined {
  const kindMap: Record<ProjectCopyKind, TemplateKind> = {
    agent: "agents",
    rule: "rules",
    skill: "skills",
  };
  const templateId = copy.origin?.templateId;
  if (!templateId) return undefined;
  return templateLibrary.value[kindMap[copy.kind]].find((item) => item.id === templateId);
}

function projectCopySummary(copy: ProjectCopy): string {
  const ownership = effectiveOwnership(copy);
  if (ownership === "retired_template" && copy.retiredReason) return copy.retiredReason;
  if (copy.summary) return copy.summary;
  const template = templateForProjectCopy(copy);
  if (template?.summary) return template.summary;
  if (copy.status === "template_updated") return "上游模板有新版本，打开抽屉查看文本差异并决定是否同步。";
  if (copy.status === "project_modified") return "项目副本相对模板有本地修改，可在抽屉中对比差异或反向提交。";
  if (copy.status === "diverged") return "模板与项目副本双方均已修改，请打开抽屉查看差异决定合并方向。";
  if (ownership === "untracked") return "外部工具或未纳管客户端配置，可收编为项目专属或直接删除。";
  if (copy.status === "detached") return "项目专属配置，不会在模板同步中被覆盖。";
  return "已与 Nexus 模板保持同步的配置副本。";
}

function projectCopyMeta(copy: ProjectCopy): string[] {
  const ownership = effectiveOwnership(copy);
  const origin =
    ownership === "retired_template"
      ? "已退役旧模板"
      : ownership === "untracked"
        ? "外部未纳管"
        : copy.origin?.templateId
          ? `来自 ${copy.origin.templateId}`
          : "项目专属";
  const clients = copyClients(copy).map(clientDisplayLabel).join(" · ");
  const issuesCount = copy.issues?.length ?? 0;
  return issuesCount > 0 ? [origin, clients, `⚠ ${issuesCount} 项体检`] : [origin, clients];
}

function projectCopyFooterChips(copy: ProjectCopy): string[] {
  const template = templateForProjectCopy(copy);
  if (template) {
    return templateFooterChips(template);
  }
  return [`local v${copy.localVersion}`, copy.syncMode];
}

function inputValue(event: Event): string {
  return (event.target as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement).value;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function projectCopyCount(kind: ProjectCopyKind): number {
  return currentProjectCopies.value.filter((copy) => copy.kind === kind).length;
}

function groupsForProject(projectId: string): ProjectGroup[] {
  return projectGroups.value.filter((group) => group.projectIds.includes(projectId));
}

function statusTone(status: string): string {
  if (status === "synced" || status === "ready" || status === "active" || status === "installed") return "green";
  if (status === "template_updated" || status === "outdated") return "purple";
  if (status === "project_modified" || status === "draft") return "orange";
  if (status === "diverged" || status === "modified" || status === "unmanaged") return "red";
  return "gray";
}

function templateSyncActionLabel(action: string): string {
  const labels: Record<string, string> = {
    create: "新增",
    update: "更新",
    delete: "删除旧模板",
    unchanged: "一致",
    preserve_modified: "保留本地修改",
    preserve_unmanaged: "保留项目文件",
    skip_project_type: "项目类型不匹配",
    skip_protected: "受保护",
  };
  return labels[action] ?? action;
}

function templateSyncActionTone(action: string): string {
  if (action === "delete" || action === "preserve_modified") return "orange";
  if (action === "update") return "purple";
  if (action === "create") return "green";
  if (action === "preserve_unmanaged") return "teal";
  return "gray";
}

function templateReverseSyncActionLabel(action: string): string {
  const labels: Record<string, string> = {
    promote: "提交到 Nexus",
    conflict: "两边都有修改",
    unchanged: "内容一致",
    nexus_ahead: "Nexus 有更新",
    source_removed: "Nexus 已移除",
    project_missing: "项目文件缺失",
    skip_project_type: "项目类型不匹配",
    skip_protected: "受保护",
    skip_unsafe: "路径不安全",
  };
  return labels[action] ?? action;
}

function templateReverseSyncActionTone(action: string): string {
  if (action === "promote") return "green";
  if (action === "conflict" || action === "source_removed") return "orange";
  if (action === "nexus_ahead") return "purple";
  return "gray";
}

function kindIcon(kind: string): string {
  return (
    {
      agent: "asset-icon-employee",
      agents: "asset-icon-employee",
      rule: "asset-icon-handbook",
      rules: "asset-icon-handbook",
      skill: "asset-icon-manual",
      skills: "asset-icon-manual",
    }[kind] ?? "asset-icon-process"
  );
}

function openPage(page: Page) {
  if (page !== "project-knowledge") stopKnowledgeStatusPolling();
  activePage.value = page;
  drawerMode.value = null;
}

function syncProjectGroupSelection(projectId: string) {
  const groups = projectGroups.value.filter((group) => group.projectIds.includes(projectId));
  projectGroupMembershipIds.value = groups.map((group) => group.id);
}

function isProjectExpanded(projectId: string) {
  return !collapsedProjectIds.value.has(projectId);
}

function persistCollapsedProjectIds() {
  try {
    window.localStorage.setItem(COLLAPSED_PROJECTS_STORAGE_KEY, JSON.stringify([...collapsedProjectIds.value]));
  } catch {
    // Storage may be unavailable (private mode); the collapse still works for this session.
  }
}

function setProjectExpanded(projectId: string, expanded: boolean) {
  const next = new Set(collapsedProjectIds.value);
  if (expanded) next.delete(projectId);
  else next.add(projectId);
  collapsedProjectIds.value = next;
  persistCollapsedProjectIds();
}

function expandProjectTree(projectId: string) {
  if (!isProjectExpanded(projectId)) setProjectExpanded(projectId, true);
}

function toggleProjectTree(projectId: string) {
  setProjectExpanded(projectId, !isProjectExpanded(projectId));
}

function handleProjectRootClick(projectId: string) {
  toggleProjectTree(projectId);
}

function openProject(projectId: string) {
  selectedProjectId.value = projectId;
  expandProjectTree(projectId);
  syncProjectGroupSelection(projectId);
  activePage.value = "project-detail";
  drawerMode.value = null;
}

async function openProjectResource(projectId: string, page: Page) {
  if (page === "project-knowledge") {
    stopKnowledgeStatusPolling();
    knowledgeStatus.value = null;
    knowledgeStatusError.value = "";
    knowledgeMigratePreflight.value = null;
    knowledgeMigrateMessage.value = "";
    knowledgeReplacePreview.value = null;
    knowledgePreviewExpanded.value = false;
    knowledgeRegenerateMessage.value = "";
    knowledgeQuery.value = "";
    knowledgeQueryResult.value = null;
    knowledgeQueryError.value = "";
  }
  selectedProjectId.value = projectId;
  syncProjectGroupSelection(projectId);
  activePage.value = page;
  drawerMode.value = null;
  workbenchTab.value = "all";
  workbenchClientFilter.value = "all";
  workbenchSearch.value = "";
  batchSelectMode.value = false;
  selectedBatchCopyIds.value = [];
  if (page === "project-knowledge") {
    await loadKnowledgeStatus(projectId);
    return;
  }
  const copies = await fetchProjectConfig(projectId);
  projectConfigSets.value = {
    ...projectConfigSets.value,
    [projectId]: copies,
  };
}

async function loadKnowledgeExport(projectId = currentProject.value?.id ?? "", openDocs = true) {
  if (!projectId) return;
  knowledgeBusy.value = true;
  if (currentProject.value?.id === projectId) knowledgeError.value = "";
  try {
    const exported = await fetchProjectKnowledgeExport(projectId);
    if (currentProject.value?.id !== projectId) return;
    knowledgeExport.value = exported;
    knowledgeDocument.value = null;
    selectedKnowledgePath.value = "";
    await openDefaultKnowledgeDocument(projectId, openDocs);
  } catch (error) {
    if (currentProject.value?.id === projectId) {
      knowledgeError.value = error instanceof Error ? error.message : String(error);
    }
  } finally {
    knowledgeBusy.value = false;
  }
}

async function loadKnowledgeSync(projectId = currentProject.value?.id ?? "") {
  if (!projectId) return;
  knowledgeBusy.value = true;
  if (currentProject.value?.id === projectId) knowledgeError.value = "";
  try {
    const [profileResponse, status, runs, proposals] = await Promise.all([
      fetchKnowledgeSyncProfile(projectId),
      fetchKnowledgeSyncStatus(projectId),
      fetchKnowledgeSyncRuns(projectId),
      fetchKnowledgeProposals(projectId),
    ]);
    const runningRun = runs.find((run) => run.status === "running") ?? null;
    const operationState = knowledgeOperationsByProject.value[projectId];
    if (operationState) {
      const progressRun = runningRun
        ?? runs.find((run) => run.id === operationState.progressRun?.id)
        ?? operationState.progressRun;
      updateKnowledgeOperation(projectId, { progressRun }, operationState.startedAt);
    }
    if (currentProject.value?.id !== projectId) return;
    knowledgeSyncProfile.value = profileResponse.profile;
    knowledgeSyncProfileExists.value = profileResponse.exists;
    knowledgeSyncStatus.value = status;
    knowledgeSyncRuns.value = runs;
    knowledgeProposals.value = proposals;
    selectedKnowledgeProposal.value =
      proposals.find((proposal) => proposal.id === status.pendingProposalId) ??
      proposals.find((proposal) => ["pending", "partially_applied"].includes(proposal.status)) ??
      proposals[0] ??
      null;
    selectedKnowledgeProposalPaths.value =
      selectedKnowledgeProposal.value?.changes.filter((change) => change.selected && !change.applied).map((change) => change.path) ?? [];
  } catch (error) {
    if (currentProject.value?.id === projectId) {
      knowledgeError.value = error instanceof Error ? error.message : String(error);
    }
  } finally {
    knowledgeBusy.value = false;
  }
}

async function discoverKnowledgePolicyForCurrentProject() {
  if (!currentProject.value) return;
  knowledgeBusy.value = true;
  knowledgeError.value = "";
  try {
    knowledgeDiscovery.value = await discoverKnowledgePolicy(currentProject.value.id);
    knowledgeSyncProfile.value = knowledgeDiscovery.value.profile;
    activeKnowledgeView.value = "sync";
  } catch (error) {
    knowledgeError.value = error instanceof Error ? error.message : String(error);
  } finally {
    knowledgeBusy.value = false;
  }
}

async function saveKnowledgePolicyForCurrentProject() {
  if (!currentProject.value || !knowledgeSyncProfile.value) return;
  knowledgeBusy.value = true;
  knowledgeError.value = "";
  try {
    const profile: KnowledgeSyncProfile = {
      ...knowledgeSyncProfile.value,
      discovery: {
        ...knowledgeSyncProfile.value.discovery,
        reviewed: true,
        reviewedBy: knowledgeSyncProfile.value.discovery.reviewedBy || "local-developer",
      },
    };
    const response = await saveKnowledgeSyncProfile(currentProject.value.id, profile);
    knowledgeSyncProfile.value = response.profile;
    knowledgeSyncProfileExists.value = response.exists;
    showToast("扫描策略已保存到 KnowledgeBase/Setting.yaml");
  } catch (error) {
    knowledgeError.value = error instanceof Error ? error.message : String(error);
  } finally {
    knowledgeBusy.value = false;
  }
}

function parsedKnowledgeExternalReferences() {
  return knowledgeExternalReferences.value
    .split(/\r?\n/)
    .map((url) => url.trim())
    .filter(Boolean)
    .slice(0, 10)
    .map((url) => ({ url, kind: "feishu" }));
}

function updateKnowledgeOperation(projectId: string, patch: Partial<KnowledgeOperationState>, expectedStartedAt?: number) {
  const operation = knowledgeOperationsByProject.value[projectId];
  if (!operation || (expectedStartedAt !== undefined && operation.startedAt !== expectedStartedAt)) return;
  knowledgeOperationsByProject.value = {
    ...knowledgeOperationsByProject.value,
    [projectId]: { ...operation, ...patch },
  };
}

function removeKnowledgeOperation(projectId: string, expectedStartedAt: number) {
  const operation = knowledgeOperationsByProject.value[projectId];
  if (!operation || operation.startedAt !== expectedStartedAt) return;
  const next = { ...knowledgeOperationsByProject.value };
  delete next[projectId];
  knowledgeOperationsByProject.value = next;
}

function findOtherOpenWikiOwner(projectId: string) {
  return Object.entries(knowledgeOperationsByProject.value)
    .find(([activeProjectId, operation]) => activeProjectId !== projectId && operation.usesOpenWiki)?.[0] ?? "";
}

function openWikiBusyMessage(projectId: string) {
  const projectName = projects.value.find((project) => project.id === projectId)?.name ?? projectId;
  return `${projectName} 项目正在初始化，请稍后再试。`;
}

function handleOpenWikiBusyError(error: unknown, requestedProjectId: string) {
  if (!(error instanceof ApiError) || error.code !== "openwiki_busy" || !error.projectId) return false;
  const message = openWikiBusyMessage(error.projectId);
  showToast(message);
  if (currentProject.value?.id === requestedProjectId) knowledgeError.value = message;
  return true;
}

function knowledgeOperationLabel(operation = currentKnowledgeOperation.value?.operation) {
  if (currentKnowledgeOperation.value?.graphRebuildInProgress) {
    return "正在将已有 Knowledge Rebuild Index 同步到 GBrain";
  }
  switch (operation) {
    case "adopt":
      return "正在采用现有知识库";
    case "enrich":
      return "正在检查并补全知识库";
    case "initialize":
      return "正在生成初始化 Proposal";
    case "check":
      return "正在检查 Git 更新";
    case "auto-enrich":
      return "正在检查提交并生成待审核 Proposal";
    default:
      return "";
  }
}

function knowledgeStageLabel(stage?: string) {
  const labels: Record<string, string> = {
    preparing: "正在准备任务",
    loading_profile: "正在读取 KnowledgeBase/Setting.yaml",
    reading_git: "正在读取 Git 提交信息",
    scanning_repository: "正在扫描项目文件",
    fetching_external_evidence: "正在抓取外部参考资料",
    preparing_knowledge: "正在准备知识库输入",
    compiling_openwiki: "OpenWiki 正在生成 Proposal",
    validating_proposal: "正在校验生成内容",
    generating_proposal: "正在生成 Proposal",
    completed: "Proposal 已生成",
    cancelled: "任务已取消",
    failed: "任务失败",
  };
  return labels[stage ?? ""] ?? "正在等待服务响应";
}

function knowledgeRunStageLabel(run: KnowledgeSyncRun) {
  if (run.stage || run.status === "running") return knowledgeStageLabel(run.stage);
  if (run.status === "succeeded") {
    if (run.kind === "check") return "检查已完成";
    if (run.kind === "apply") return "文件已应用";
    return "已完成";
  }
  return run.status === "cancelled" ? "任务已取消" : "任务失败";
}

function knowledgeProgressLabel(operation = currentKnowledgeOperation.value) {
  if (operation?.graphRebuildInProgress) {
    return "正在幂等导出并索引 GBrain";
  }
  const run = operation?.progressRun;
  if (!run) return "正在提交初始化任务";
  if (run.stage === "compiling_openwiki") {
    const detail = run.stageMessage ? `：${run.stageMessage}` : "";
    const percent = run.stageMessage && typeof run.progress === "number" ? ` (${run.progress}%)` : "";
    return `${knowledgeStageLabel(run.stage)}${detail}${percent}`;
  }
  const progress = typeof run.progress === "number" ? ` (${run.progress}%)` : "";
  return `${knowledgeStageLabel(run.stage)}${progress}`;
}

function knowledgeProgressIsIndeterminate(operation = currentKnowledgeOperation.value) {
  return operation?.graphRebuildInProgress
    || !operation?.progressRun
    || (operation.progressRun.stage === "compiling_openwiki" && !operation.progressRun.stageMessage);
}

function formatKnowledgeOperationElapsed(operation = currentKnowledgeOperation.value) {
  const total = Math.max(0, operation?.elapsedSeconds ?? 0);
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;
  return minutes > 0 ? `${minutes} 分 ${seconds} 秒` : `${seconds} 秒`;
}

async function pollKnowledgeProgress(projectId: string, startedAt: number) {
  while (knowledgeOperationsByProject.value[projectId]?.startedAt === startedAt) {
    try {
      const runs = await fetchKnowledgeSyncRuns(projectId);
      const operation = knowledgeOperationsByProject.value[projectId];
      if (operation?.startedAt !== startedAt) return;
      if (currentProject.value?.id === projectId) knowledgeSyncRuns.value = runs;
      updateKnowledgeOperation(projectId, {
        progressRun: runs.find((run) => run.status === "running")
          ?? runs.find((run) => run.id === operation.progressRun?.id)
          ?? operation.progressRun,
        elapsedSeconds: Math.floor((Date.now() - startedAt) / 1000),
      }, startedAt);
    } catch {
      // The primary request will surface any actionable failure. Keep the progress panel visible while it runs.
    }
    await new Promise<void>((resolve) => window.setTimeout(resolve, 1000));
  }
}

async function runKnowledgeInitialization(mode = "initialize") {
  if (!currentProject.value) return;
  const projectId = currentProject.value.id;
  const operation: KnowledgeOperationKind = mode === "adopt" ? "adopt" : (mode === "enrich" ? "enrich" : "initialize");
  const existingOperation = knowledgeOperationsByProject.value[projectId];
  if (existingOperation && !(operation === "initialize" && existingOperation.operation === "initialize")) return;
  if (operation !== "adopt") {
    const ownerProjectId = findOtherOpenWikiOwner(projectId);
    if (ownerProjectId) {
      const message = openWikiBusyMessage(ownerProjectId);
      showToast(message);
      knowledgeError.value = message;
      return;
    }
  }
  const startedAt = Date.now();
  knowledgeOperationsByProject.value = {
    ...knowledgeOperationsByProject.value,
    [projectId]: {
      operation,
      usesOpenWiki: operation !== "adopt",
      startedAt,
      elapsedSeconds: 0,
      progressRun: null,
      graphRebuildInProgress: false,
    },
  };
  knowledgeError.value = "";
  const progressPolling = pollKnowledgeProgress(projectId, startedAt);
  try {
    const result = await initializeKnowledgePreview(projectId, {
      mode,
      modelId: mode === "adopt" ? undefined : knowledgeGenerationModel.value || undefined,
      externalReferences: mode === "adopt" ? [] : parsedKnowledgeExternalReferences(),
    });
    if (knowledgeOperationsByProject.value[projectId]?.startedAt !== startedAt) return;
    updateKnowledgeOperation(projectId, { usesOpenWiki: false }, startedAt);
    if (currentProject.value?.id === projectId) showToast(result.message);
    await loadKnowledgeSync(projectId);
    if (result.proposal && currentProject.value?.id === projectId) {
      selectedKnowledgeProposal.value = result.proposal;
      selectedKnowledgeProposalPaths.value = result.proposal.changes.filter((change) => change.selected && !change.applied).map((change) => change.path);
    }
    if (mode === "enrich" && !result.proposal?.directory) {
      // Check and enrich only creates a pending Proposal. Keep that review gate
      // intact, and independently rebuild the already-approved project index.
      // GBrain uses stable source/page IDs, so repeating this operation is an
      // idempotent upsert rather than creating duplicate knowledge pages.
      const exported = await fetchProjectKnowledgeExport(projectId);
      if (currentProject.value?.id === projectId) knowledgeExport.value = exported;
      const hasApprovedProjectKnowledge = flattenKnowledgeNodes(exported.tree.nodes).some(
        (node) => node.kind === "document" && node.path.startsWith("KnowledgeBase/project/"),
      );
      if (hasApprovedProjectKnowledge) {
        updateKnowledgeOperation(projectId, { graphRebuildInProgress: true }, startedAt);
        try {
          await rebuildKnowledgeGraph(projectId);
          if (currentProject.value?.id === projectId) showToast("检查并补全完成；已有 Approved Knowledge Rebuild Index 已幂等同步到 GBrain。");
        } finally {
          updateKnowledgeOperation(projectId, { graphRebuildInProgress: false }, startedAt);
        }
      } else {
        if (currentProject.value?.id === projectId) showToast("检查并补全完成；当前没有可导入 GBrain 的 Approved Knowledge Rebuild Index。");
      }
    }
  } catch (error) {
    if (
      knowledgeOperationsByProject.value[projectId]?.startedAt === startedAt
      && !handleOpenWikiBusyError(error, projectId)
      && currentProject.value?.id === projectId
    ) {
      knowledgeError.value = error instanceof Error ? error.message : String(error);
    }
  } finally {
    updateKnowledgeOperation(projectId, { graphRebuildInProgress: false }, startedAt);
    removeKnowledgeOperation(projectId, startedAt);
    await progressPolling;
  }
}

async function checkKnowledgeUpdatesForCurrentProject() {
  if (!currentProject.value) return;
  const projectId = currentProject.value.id;
  if (knowledgeOperationsByProject.value[projectId]) return;
  const ownerProjectId = findOtherOpenWikiOwner(projectId);
  if (ownerProjectId) {
    const message = openWikiBusyMessage(ownerProjectId);
    showToast(message);
    knowledgeError.value = message;
    return;
  }
  const startedAt = Date.now();
  knowledgeOperationsByProject.value = {
    ...knowledgeOperationsByProject.value,
    [projectId]: {
      operation: "auto-enrich",
      usesOpenWiki: true,
      startedAt,
      elapsedSeconds: 0,
      progressRun: null,
      graphRebuildInProgress: false,
    },
  };
  knowledgeError.value = "";
  const progressPolling = pollKnowledgeProgress(projectId, startedAt);
  try {
    const result = await checkKnowledgeUpdates(projectId);
    updateKnowledgeOperation(projectId, { usesOpenWiki: false }, startedAt);
    if (currentProject.value?.id === projectId) showToast(result.message);
    await loadKnowledgeSync(projectId);
    if (result.proposal && currentProject.value?.id === projectId) {
      selectedKnowledgeProposal.value = result.proposal;
      selectedKnowledgeProposalPaths.value = result.proposal.changes.filter((change) => change.selected && !change.applied).map((change) => change.path);
    }
  } catch (error) {
    if (!handleOpenWikiBusyError(error, projectId) && currentProject.value?.id === projectId) {
      knowledgeError.value = error instanceof Error ? error.message : String(error);
    }
  } finally {
    removeKnowledgeOperation(projectId, startedAt);
    await progressPolling;
  }
}

function selectKnowledgeProposal(proposal: KnowledgeProposal) {
  selectedKnowledgeProposal.value = proposal;
  selectedKnowledgeProposalPaths.value = proposal.changes.filter((change) => change.selected && !change.applied).map((change) => change.path);
}

function toggleKnowledgeProposalPath(path: string) {
  if (selectedKnowledgeProposal.value?.changes.find((change) => change.path === path)?.applied) return;
  const selected = new Set(selectedKnowledgeProposalPaths.value);
  if (selected.has(path)) selected.delete(path);
  else selected.add(path);
  selectedKnowledgeProposalPaths.value = [...selected];
}

async function applySelectedKnowledgeProposal() {
  const projectId = currentProject.value?.id;
  const proposalId = selectedKnowledgeProposal.value?.id;
  const paths = [...selectedKnowledgeProposalPaths.value];
  if (!projectId || !proposalId || knowledgeProposalActionBusy.value || !knowledgeProposalCanApply.value || !paths.length) return;
  applyingKnowledgeProposal.value = true;
  knowledgeProposalFeedback.value = null;
  knowledgeError.value = "";
  try {
    const result = await applyKnowledgeProposal(projectId, proposalId, paths);
    if (currentProject.value?.id !== projectId) return;
    knowledgeSyncStatus.value = result.state;
    const updatedProposal = result.proposal;
    if (updatedProposal) {
      knowledgeProposals.value = knowledgeProposals.value.map((proposal) =>
        proposal.id === proposalId ? updatedProposal : proposal,
      );
      selectKnowledgeProposal(updatedProposal);
    }
    const remaining = updatedProposal?.changes.filter((change) => !change.applied).length ?? 0;
    const message = remaining
      ? `已应用 ${paths.length} 个文件，剩余 ${remaining} 个文件待审核。`
      : `已应用 ${paths.length} 个文件。`;
    knowledgeProposalFeedback.value = { projectId, proposalId, message, failed: false };
    await Promise.all([loadKnowledgeSync(projectId), loadKnowledgeExport(projectId, false)]);
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    knowledgeProposalFeedback.value = { projectId, proposalId, message: `应用失败：${message}`, failed: true };
  } finally {
    applyingKnowledgeProposal.value = false;
  }
}

async function rejectSelectedKnowledgeProposal() {
  if (!currentProject.value || !selectedKnowledgeProposal.value) return;
  knowledgeBusy.value = true;
  knowledgeError.value = "";
  try {
    const result = await rejectKnowledgeProposal(currentProject.value.id, selectedKnowledgeProposal.value.id);
    showToast(result.message);
    await loadKnowledgeSync(currentProject.value.id);
  } catch (error) {
    knowledgeError.value = error instanceof Error ? error.message : String(error);
  } finally {
    knowledgeBusy.value = false;
  }
}

async function refreshKnowledgeExportForCurrentProject() {
  if (!currentProject.value) return;
  knowledgeBusy.value = true;
  knowledgeError.value = "";
  try {
    await refreshProjectKnowledgeExport(currentProject.value.id);
    knowledgeExport.value = await fetchProjectKnowledgeExport(currentProject.value.id);
    knowledgeDocument.value = null;
    selectedKnowledgePath.value = "";
    await openDefaultKnowledgeDocument();
  } catch (error) {
    knowledgeError.value = error instanceof Error ? error.message : String(error);
  } finally {
    knowledgeBusy.value = false;
  }
}

async function openKnowledgeDocument(path: string, projectId = "", openDocs = true) {
  const targetProjectId = projectId || currentProject.value?.id;
  if (!targetProjectId) return;
  const document = await fetchProjectKnowledgeExportDocument(targetProjectId, path);
  if (currentProject.value?.id !== targetProjectId) return;
  knowledgeDocument.value = document;
  selectedKnowledgePath.value = path;
  if (openDocs) activeKnowledgeView.value = "docs";
}

async function openDefaultKnowledgeDocument(projectId = currentProject.value?.id ?? "", openDocs = true) {
  if (!projectId || currentProject.value?.id !== projectId) return;
  const path = findDefaultKnowledgePath(knowledgeExport.value?.tree);
  if (path) {
    await openKnowledgeDocument(path, projectId, openDocs);
  }
}

async function searchKnowledgeForCurrentProject() {
  const projectId = currentProject.value?.id;
  if (!projectId) return;
  const query = knowledgeRouteTask.value.trim();
  if (!query) {
    knowledgeError.value = "请输入问题或关键词。";
    return;
  }
  knowledgeBusy.value = true;
  knowledgeError.value = "";
  knowledgeDirectory.value = null;
  try {
    const result = await findKnowledgeDirectory(projectId, query);
    if (currentProject.value?.id === projectId) knowledgeDirectory.value = result;
  } catch (error) {
    if (currentProject.value?.id === projectId) knowledgeError.value = error instanceof Error ? error.message : String(error);
  } finally {
    knowledgeBusy.value = false;
  }
}

async function copyText(text: string) {
  await navigator.clipboard?.writeText(text);
  showToast("已复制");
}

function knowledgeTreeNodes(tree?: KnowledgeRenderTree | null) {
  return filterKnowledgeNodes(tree?.nodes ?? [], knowledgeSearch.value);
}

function filterKnowledgeNodes(nodes: KnowledgeRenderNode[], query: string): KnowledgeRenderNode[] {
  const trimmed = query.trim().toLowerCase();
  if (!trimmed) return nodes;
  const filtered: KnowledgeRenderNode[] = [];
  for (const node of nodes) {
    const children = filterKnowledgeNodes(node.children ?? [], trimmed);
    const matches = `${node.title} ${node.path} ${node.type ?? ""}`.toLowerCase().includes(trimmed);
    if (matches || children.length > 0) {
      filtered.push({ ...node, children });
    }
  }
  return filtered;
}

function findDefaultKnowledgePath(tree?: KnowledgeRenderTree | null): string {
  const nodes = tree?.nodes ?? [];
  const flattened = flattenKnowledgeNodes(nodes);
  return (
    flattened.find((node) => node.path === "KnowledgeBase/index.md")?.path ||
    flattened.find((node) => node.path === "KnowledgeBase/README.md")?.path ||
    flattened.find((node) => node.kind === "document")?.path ||
    ""
  );
}

function flattenKnowledgeNodes(nodes: KnowledgeRenderNode[]): KnowledgeRenderNode[] {
  const out: KnowledgeRenderNode[] = [];
  for (const node of nodes) {
    out.push(node);
    out.push(...flattenKnowledgeNodes(node.children ?? []));
  }
  return out;
}

function knowledgeNodeTarget(node: KnowledgeRenderNode): string {
  return node.kind === "directory" ? node.indexDocument || "" : node.path;
}

function knowledgeNodeClass(node: KnowledgeRenderNode) {
  const target = knowledgeNodeTarget(node);
  return {
    active: !!target && selectedKnowledgePath.value === target,
    directory: node.kind === "directory",
    document: node.kind !== "directory",
  };
}

async function openKnowledgeNode(node: KnowledgeRenderNode) {
  const target = knowledgeNodeTarget(node);
  if (target) {
    await openKnowledgeDocument(target);
  }
}

async function onKnowledgeRenderedClick(event: MouseEvent) {
  const target = event.target as HTMLElement | null;
  const link = target?.closest("[data-kb-link]") as HTMLElement | null;
  const rawTarget = link?.dataset.kbLink;
  if (!rawTarget || !knowledgeDocument.value) return;
  event.preventDefault();
  const resolved = resolveKnowledgeLink(knowledgeDocument.value.path, rawTarget);
  if (resolved) {
    await openKnowledgeDocument(resolved);
  }
}

function resolveKnowledgeLink(fromPath: string, target: string): string {
  const cleanTarget = target.split("#")[0];
  if (!cleanTarget || cleanTarget.startsWith("http://") || cleanTarget.startsWith("https://")) {
    return "";
  }
  const baseParts = fromPath.split("/").slice(0, -1);
  for (const part of cleanTarget.split("/")) {
    if (!part || part === ".") continue;
    if (part === "..") {
      baseParts.pop();
    } else {
      baseParts.push(part);
    }
  }
  return baseParts.join("/");
}

function knowledgeValidationIssues(validation?: KnowledgeValidationReport | null): KnowledgeIssue[] {
  return validation?.issues ?? [];
}

function currentKnowledgeIssues(): KnowledgeIssue[] {
  return knowledgeValidationIssues(knowledgeExport.value?.validation).filter((issue) => issue.path === selectedKnowledgePath.value);
}

function knowledgeHeadings() {
  const html = knowledgeDocument.value?.html ?? "";
  const headings: Array<{ level: string; text: string }> = [];
  const pattern = /<h([1-3])>(.*?)<\/h\1>/g;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(html)) !== null) {
    headings.push({ level: match[1], text: match[2].replace(/<[^>]+>/g, "") });
  }
  return headings;
}

function knowledgeSiteStatus() {
  const summary = knowledgeExport.value?.manifest.summary;
  if (!summary?.exists) return "Missing";
  if (summary.errors > 0) return `${summary.errors} errors`;
  if (summary.warnings > 0) return `${summary.warnings} warnings`;
  return "Healthy";
}

function knowledgeSourceText() {
  if (!knowledgeExport.value) return "";
  return JSON.stringify({
    manifest: knowledgeExport.value.manifest,
    currentDocument: knowledgeDocument.value
      ? {
          path: knowledgeDocument.value.path,
          frontmatter: knowledgeDocument.value.frontmatter,
          raw: knowledgeDocument.value.raw,
        }
      : null,
  }, null, 2);
}

function knowledgeMaintenance(maintenance?: KnowledgeMaintenanceReport | null) {
  return {
    staleDocuments: maintenance?.staleDocuments ?? [],
    largeDocuments: maintenance?.largeDocuments ?? [],
    duplicateRules: maintenance?.duplicateRules ?? [],
    suggestedActions: maintenance?.suggestedActions ?? [],
  };
}

function openTemplateDrawer(kind: TemplateKind, item: TemplateItem) {
  selectedTemplateKind.value = kind;
  selectedTemplate.value = item;
  templateDrawerTab.value = "editor";
  selectedFleetProjectIds.value = [];
  fleetPushResults.value = [];
  templateForm.value = {
    name: item.name,
    slug: item.slug,
    summary: item.summary,
    entry: item.entry,
    files: item.files ? [...item.files] : [],
    status: item.status,
    content: item.content ?? "",
    codexProjection: item.codexProjection ?? "",
  };
  drawerMode.value = "template";
}

function openProjectCopyDrawer(copy: ProjectCopy) {
  selectedProjectCopy.value = copy;
  copyEditing.value = false;
  copyActionError.value = "";
  showPromotePanel.value = false;
  copyEditorContent.value = copy.content ?? "";
  const codexProj = (copy.projections ?? []).find((p) => p.client === "codex" && p.path.toLowerCase().endsWith(".toml"));
  copyEditorCodexContent.value = codexProj?.content ?? "";
  copyEditorSyncProjections.value = true;
  promoteForm.value = {
    name: copy.name,
    slug: copy.name
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, ""),
    summary: copy.summary ?? "",
    overwrite: false,
  };
  copyDrawerTab.value = copy.unifiedDiff ? "diff" : "content";
  drawerMode.value = "project-copy";
}

async function openSyncPreviewDrawer() {
  if (!currentProject.value) return;
  syncPreview.value = await fetchSyncPreview(currentProject.value.id);
  drawerMode.value = "sync-preview";
}

function defaultSelectedSyncPaths(files: ProjectTemplateSyncFile[]): string[] {
  return files
    .filter((f) => f.action === "create" || f.action === "update" || f.action === "delete")
    .map((f) => f.path);
}

function isSyncFileSelectable(file: ProjectTemplateSyncFile): boolean {
  return (
    file.action === "create" ||
    file.action === "update" ||
    file.action === "delete" ||
    file.action === "preserve_modified" ||
    file.action === "preserve_unmanaged"
  );
}

function toggleSyncPathSelection(path: string) {
  const next = new Set(selectedSyncPaths.value);
  if (next.has(path)) next.delete(path);
  else next.add(path);
  selectedSyncPaths.value = [...next];
}

function selectSyncPreset(preset: "safe" | "delete_only" | "updates_only" | "clear") {
  const files = projectTemplateSyncPreview.value?.files ?? [];
  if (preset === "clear") {
    selectedSyncPaths.value = [];
    return;
  }
  if (preset === "delete_only") {
    selectedSyncPaths.value = files.filter((f) => f.action === "delete").map((f) => f.path);
    return;
  }
  if (preset === "updates_only") {
    selectedSyncPaths.value = files
      .filter((f) => f.action === "create" || f.action === "update")
      .map((f) => f.path);
    return;
  }
  selectedSyncPaths.value = defaultSelectedSyncPaths(files);
}

function toggleSyncDiffExpand(path: string) {
  const next = new Set(expandedSyncDiffPaths.value);
  if (next.has(path)) next.delete(path);
  else next.add(path);
  expandedSyncDiffPaths.value = [...next];
}

async function openProjectTemplateSyncPreview() {
  if (!currentProject.value || projectTemplateSyncing.value) return;
  projectTemplateSyncing.value = true;
  projectTemplateSyncError.value = "";
  try {
    const preview = await previewProjectTemplateSync(currentProject.value.id);
    projectTemplateSyncPreview.value = preview;
    selectedSyncPaths.value = defaultSelectedSyncPaths(preview.files);
    expandedSyncDiffPaths.value = [];
    drawerMode.value = "template-sync-preview";
  } catch (err) {
    projectTemplateSyncError.value = err instanceof Error ? err.message : String(err);
    showToast(`模板同步预览失败：${projectTemplateSyncError.value}`);
  } finally {
    projectTemplateSyncing.value = false;
  }
}

async function openProjectTemplateReverseSyncPreview() {
  if (!currentProject.value || projectTemplateSyncing.value) return;
  projectTemplateSyncing.value = true;
  projectTemplateReverseSyncError.value = "";
  try {
    projectTemplateReverseSyncPreview.value = await previewProjectTemplateReverseSync(currentProject.value.id);
    drawerMode.value = "template-reverse-preview";
  } catch (err) {
    projectTemplateReverseSyncError.value = err instanceof Error ? err.message : String(err);
    showToast(`反向同步预览失败：${projectTemplateReverseSyncError.value}`);
  } finally {
    projectTemplateSyncing.value = false;
  }
}

function openRouteDrawer(route: ModelRoute) {
  selectedRoute.value = route;
  proxyResult.value = null;
  proxyError.value = "";
  routeSaveFeedback.value = "";
  drawerMode.value = "route";
}

function openInfrastructureDrawer(item: InfrastructureItem) {
  selectedInfrastructure.value = item;
  infrastructureFeedback.value = item.output ?? "";
  drawerMode.value = "infrastructure";
}

function openInfrastructureCatalog() {
  selectedInfrastructure.value = null;
  infraCandidatePicked.value = false;
  infrastructureFeedback.value = "";
  infraResolveError.value = "";
  infraActionError.value = "";
  drawerMode.value = "infrastructure-catalog";
  void fetchInfrastructureLLM()
    .then((status) => {
      infraLLM.value = status;
    })
    .catch((err) => {
      infraLLM.value = { configured: false, reason: err instanceof Error ? err.message : "无法读取 LLM 配置" };
    });
  if (infraJob.value?.status === "running") startInfraJobPolling(infraJob.value.id);
}

async function resolveInfrastructureAddress() {
  const address = infraGitHubUrl.value.trim();
  if (!address || infraResolving.value) return;
  infraResolving.value = true;
  infraCandidatePicked.value = false;
  infraResolveError.value = "";
  infraActionError.value = "";
  infraInstallResult.value = null;
  infraResolution.value = null;
  try {
    infraResolution.value = await resolveInfrastructure(address);
  } catch (err) {
    infraResolveError.value = err instanceof Error ? err.message : "解析失败。";
  } finally {
    infraResolving.value = false;
  }
}

async function installResolvedInfrastructure() {
  const resolution = infraResolution.value;
  if (!resolution?.installable || infrastructureBusy.value) return;
  const command = (resolution.installCommand ?? []).join(" ");
  if (!window.confirm(`在这台 Nexus Agents 主机上执行：
${command}

仓库：${resolution.fullName}
是否继续？`)) return;
  infrastructureBusy.value = true;
  infraActionError.value = "";
  infraInstallResult.value = null;
  try {
    const item = await installCustomInfrastructure(resolution.githubUrl);
    replaceInfrastructureItem(item);
    infraInstallResult.value = item;
    if (item.status === "ready") infraResolution.value = { ...resolution, existingId: item.id };
    showToast(item.status === "ready" ? `已添加 ${item.name}` : `${item.name} 安装未成功，状态：${item.status}`);
  } catch (err) {
    infraActionError.value = err instanceof Error ? err.message : "安装失败。";
  } finally {
    infrastructureBusy.value = false;
  }
}

async function startAgentInstall() {
  const resolution = infraResolution.value;
  const llm = infraLLM.value;
  if (!resolution || !llm?.configured || infraJobRunning.value) return;
  const warning = [
    `让 LLM（${llm.model ?? "已配置的模型"}）自主安装 ${resolution.fullName}？`,
    "",
    "模型会在这台机器上执行它自己决定的命令，这些命令来自仓库 README 等不可信内容。",
    "Nexus 会拦截明显危险的命令、只给命令放行白名单环境变量（不含 API 密钥）、限制步数和时长，并记录完整日志；但这不是沙箱。",
    "只对你信任的仓库使用。",
  ].join("\n");
  if (!window.confirm(warning)) return;
  infraActionError.value = "";
  try {
    const job = await startAgentInfrastructureInstall(resolution.githubUrl);
    infraJob.value = { ...job, lines: [] };
    infraJobCursor = 0;
    startInfraJobPolling(job.id);
  } catch (err) {
    infraActionError.value = err instanceof Error ? err.message : "无法启动 LLM 安装。";
  }
}

function startInfraJobPolling(jobId: string) {
  stopInfraJobPolling();
  infraJobTimer = window.setInterval(() => void pollInfraJob(jobId), 1500);
  void pollInfraJob(jobId);
}

function stopInfraJobPolling() {
  if (infraJobTimer !== undefined) window.clearInterval(infraJobTimer);
  infraJobTimer = undefined;
}

async function pollInfraJob(jobId: string) {
  if (infraJobPolling) return;
  infraJobPolling = true;
  try {
    const snapshot = await fetchInfrastructureJob(jobId, infraJobCursor);
    const previousLines = infraJob.value?.id === jobId ? infraJob.value.lines : [];
    infraJob.value = { ...snapshot, lines: [...previousLines, ...snapshot.lines] };
    infraJobCursor = snapshot.nextLine;
    if (snapshot.status !== "running") {
      stopInfraJobPolling();
      if (snapshot.status === "succeeded" && snapshot.item) {
        replaceInfrastructureItem(snapshot.item);
        showToast(`已添加 ${snapshot.item.name}`);
      }
    }
  } catch (err) {
    stopInfraJobPolling();
    infraActionError.value = err instanceof Error ? err.message : "读取安装进度失败。";
  } finally {
    infraJobPolling = false;
  }
}

async function cancelAgentInstall() {
  const job = infraJob.value;
  if (!job || job.status !== "running") return;
  try {
    await cancelInfrastructureJob(job.id);
  } catch (err) {
    infraActionError.value = err instanceof Error ? err.message : "取消失败。";
  }
}

function selectInfrastructureCandidate(candidate: InfrastructureItem) {
  infraCandidatePicked.value = true;
  selectedInfrastructure.value = candidate;
  infrastructureFeedback.value = candidate.output ?? "";
}

function replaceInfrastructureItem(item: InfrastructureItem) {
  const existing = infrastructureItems.value.some((current) => current.id === item.id);
  infrastructureItems.value = existing
    ? infrastructureItems.value.map((current) => (current.id === item.id ? item : current))
    : [...infrastructureItems.value, item];
  availableInfrastructureItems.value = availableInfrastructureItems.value.map((current) => (current.id === item.id ? item : current));
  selectedInfrastructure.value = item;
  infrastructureFeedback.value = item.output ?? "";
}

async function installSelectedInfrastructure() {
  if (!selectedInfrastructure.value) return;
  const target = selectedInfrastructure.value;
  if (!window.confirm(`Install ${target.name} on this Nexus Agents host?`)) return;
  infrastructureBusy.value = true;
  infrastructureFeedback.value = `Installing ${target.name}...`;
  try {
    replaceInfrastructureItem(await installInfrastructure(target.id));
    drawerMode.value = "infrastructure";
    showToast(`Installed ${target.name}`);
  } catch (err) {
    infrastructureFeedback.value = err instanceof Error ? err.message : "Infrastructure install failed.";
  } finally {
    infrastructureBusy.value = false;
  }
}

async function updateSelectedInfrastructure() {
  if (!selectedInfrastructure.value) return;
  const target = selectedInfrastructure.value;
  if (!window.confirm(`Update ${target.name} on this Nexus Agents host?`)) return;
  infrastructureBusy.value = true;
  infrastructureFeedback.value = `Updating ${target.name}...`;
  try {
    replaceInfrastructureItem(await updateInfrastructure(target.id));
    showToast(`Updated ${target.name}`);
  } catch (err) {
    infrastructureFeedback.value = err instanceof Error ? err.message : "Infrastructure update failed.";
  } finally {
    infrastructureBusy.value = false;
  }
}

function openInfrastructureGitHub() {
  if (!selectedInfrastructure.value) return;
  window.open(selectedInfrastructure.value.githubUrl, "_blank", "noopener,noreferrer");
}

function replaceUserSkill(item: UserSkillItem) {
  userSkills.value = userSkills.value.map((current) => (current.id === item.id ? item : current));
}

function userSkillInstalledCount(item: UserSkillItem): number {
  return item.targets.filter((target) => target.status === "installed").length;
}

function userSkillManaged(item: UserSkillItem): boolean {
  return item.targets.some((target) => target.managed);
}

function userSkillActionLabel(item: UserSkillItem): string {
  if (item.targets.every((target) => target.status === "installed")) return "Reinstall";
  if (item.targets.some((target) => target.status === "outdated" || target.status === "modified" || target.status === "unmanaged")) {
    return "Overwrite";
  }
  return "Install";
}

async function installUserSkillAction(item: UserSkillItem) {
  if (!window.confirm(`Install ${item.name} to ~/.claude/skills and ~/.codex/skills? Existing folders will be replaced.`)) return;
  userSkillBusyId.value = item.id;
  try {
    replaceUserSkill(await installUserSkill(item.id));
    showToast(`Installed ${item.name}`);
  } catch (err) {
    showToast(err instanceof Error ? err.message : "User skill install failed.");
  } finally {
    userSkillBusyId.value = "";
  }
}

async function uninstallUserSkillAction(item: UserSkillItem) {
  if (!window.confirm(`Remove ${item.name} from ~/.claude/skills and ~/.codex/skills?`)) return;
  userSkillBusyId.value = item.id;
  try {
    replaceUserSkill(await uninstallUserSkill(item.id));
    showToast(`Uninstalled ${item.name}`);
  } catch (err) {
    showToast(err instanceof Error ? err.message : "User skill uninstall failed.");
  } finally {
    userSkillBusyId.value = "";
  }
}

async function refreshUserSkills() {
  try {
    userSkills.value = await fetchUserSkills();
  } catch (err) {
    showToast(err instanceof Error ? err.message : "User skill refresh failed.");
  }
}

async function openProxyTest(route: ModelRoute) {
  selectedRoute.value = route;
  proxyResult.value = null;
  proxyError.value = "";
  drawerMode.value = "proxy-test";
  await runProxyTest();
}

function closeDrawer() {
  stopInfraJobPolling();
  drawerMode.value = null;
}

async function refreshBootstrap() {
  applyBootstrap(await fetchBootstrap());
}

async function rescanCurrentProject() {
  if (!currentProject.value) return;
  const result = await rescanProject(currentProject.value.id);
  projects.value = upsertProject(projects.value, result.project);
  projectConfigSets.value = {
    ...projectConfigSets.value,
    [result.project.id]: result.copies,
  };
  selectedProjectId.value = result.project.id;
  showToast(`已重新扫描项目：${result.project.name}`);
}

async function syncCurrentProjectTemplates() {
  await openProjectTemplateSyncPreview();
}

async function applyCurrentProjectTemplateSync() {
  const project = currentProject.value;
  const plan = projectTemplateSyncPreview.value;
  if (!project || !plan || projectTemplateSyncing.value) return;
  projectTemplateSyncing.value = true;
  projectTemplateSyncError.value = "";
  try {
    const result = await applyProjectTemplateSync(
      project.id,
      plan.planId,
      selectedSyncPaths.value.length > 0 ? selectedSyncPaths.value : undefined,
    );
    projects.value = upsertProject(projects.value, result.project);
    projectConfigSets.value = {
      ...projectConfigSets.value,
      [result.project.id]: result.copies,
    };
    selectedProjectId.value = result.project.id;
    projectTemplateSyncPreview.value = null;
    selectedSyncPaths.value = [];
    drawerMode.value = null;
    showToast("同步完成：新增 " + result.created + "，更新 " + result.updated + "，删除旧模板 " + result.deleted + "，保留 " + result.preserved + "，跳过 " + result.skipped + "。");
  } catch (err) {
    projectTemplateSyncError.value = err instanceof Error ? err.message : String(err);
  } finally {
    projectTemplateSyncing.value = false;
  }
}

async function applyCurrentProjectTemplateReverseSync() {
  const project = currentProject.value;
  const plan = projectTemplateReverseSyncPreview.value;
  if (!project || !plan || projectTemplateSyncing.value || plan.promoted === 0) return;
  projectTemplateSyncing.value = true;
  projectTemplateReverseSyncError.value = "";
  try {
    const result = await applyProjectTemplateReverseSync(project.id, plan.planId);
    projects.value = upsertProject(projects.value, result.project);
    projectConfigSets.value = {
      ...projectConfigSets.value,
      [result.project.id]: result.copies,
    };
    selectedProjectId.value = result.project.id;
    projectTemplateReverseSyncPreview.value = null;
    drawerMode.value = null;
    showToast(`已提交 ${result.promoted} 项到 Nexus 模板；${result.conflicts} 项冲突未覆盖。`);
  } catch (err) {
    projectTemplateReverseSyncError.value = err instanceof Error ? err.message : String(err);
  } finally {
    projectTemplateSyncing.value = false;
  }
}

function replaceProjectCopy(projectId: string, copy: ProjectCopy) {
  const copies = projectConfigSets.value[projectId] ?? [];
  projectConfigSets.value = {
    ...projectConfigSets.value,
    [projectId]: copies.map((item) => (item.id === copy.id ? copy : item)),
  };
  selectedProjectCopy.value = copy;
}

async function createTemplateForCurrentPage() {
  const kind = currentTemplateKind.value;
  const label = kindLabel(kind);
  const item = await createTemplate(kind, {
    name: `new-${label.toLowerCase()}-${currentTemplateItems.value.length + 1}`,
    summary: `New ${label} template created from Nexus Agents.`,
    entry: kind === "skills" ? "templates/.claude/skills/new-skill/SKILL.md" : `templates/.claude/${kind}/new.md`,
    files: kind === "skills" ? ["templates/.claude/skills/new-skill/SKILL.md"] : [],
  });
  templateLibrary.value = {
    ...templateLibrary.value,
    [kind]: [...templateLibrary.value[kind], item],
  };
  showToast(`已创建 ${label} 模板：${item.name}`);
  openTemplateDrawer(kind, item);
}

async function saveTemplateDrawer() {
  if (!selectedTemplate.value) return;
  const updated = await updateTemplate(selectedTemplateKind.value, selectedTemplate.value.id, templateForm.value);
  templateLibrary.value = {
    ...templateLibrary.value,
    [selectedTemplateKind.value]: templateLibrary.value[selectedTemplateKind.value].map((item) =>
      item.id === updated.id ? updated : item,
    ),
  };
  selectedTemplate.value = updated;
  showToast(`已保存模板并落盘：${updated.name}`);
}

function toggleFleetProjectSelection(projectId: string) {
  const next = new Set(selectedFleetProjectIds.value);
  if (next.has(projectId)) next.delete(projectId);
  else next.add(projectId);
  selectedFleetProjectIds.value = [...next];
}

function selectFleetPreset(preset: "updatable" | "missing" | "all" | "clear") {
  if (preset === "clear") {
    selectedFleetProjectIds.value = [];
    return;
  }
  const entries = selectedTemplateFleet.value;
  if (preset === "updatable") {
    selectedFleetProjectIds.value = entries
      .filter((e) => e.status === "template_updated" || e.status === "project_modified" || e.status === "diverged")
      .map((e) => e.projectId);
    return;
  }
  if (preset === "missing") {
    selectedFleetProjectIds.value = entries.filter((e) => e.status === "not_installed").map((e) => e.projectId);
    return;
  }
  selectedFleetProjectIds.value = entries.filter((e) => e.status !== "synced").map((e) => e.projectId);
}

async function pushSelectedTemplateToFleet() {
  if (!selectedTemplate.value || selectedFleetProjectIds.value.length === 0 || fleetPushBusy.value) return;
  fleetPushBusy.value = true;
  fleetPushResults.value = [];
  try {
    const result = await pushTemplateToProjects(
      selectedTemplateKind.value,
      selectedTemplate.value.id,
      selectedFleetProjectIds.value,
    );
    fleetPushResults.value = result.results;
    const currentId = selectedProjectId.value;
    await refreshBootstrap();
    if (currentId) selectedProjectId.value = currentId;
    selectedFleetProjectIds.value = [];
    const okCount = result.results.filter((r) => !r.error).length;
    showToast(`已推送模板 ${result.template.name} 到 ${okCount}/${result.results.length} 个项目。`);
  } catch (err) {
    showToast(`批量推送失败：${errorMessage(err)}`);
  } finally {
    fleetPushBusy.value = false;
  }
}

async function deleteSelectedTemplate() {
  if (!selectedTemplate.value) return;
  const templateID = selectedTemplate.value.id;
  await deleteTemplate(selectedTemplateKind.value, templateID);
  templateLibrary.value = {
    ...templateLibrary.value,
    [selectedTemplateKind.value]: templateLibrary.value[selectedTemplateKind.value].filter((item) => item.id !== templateID),
  };
  closeDrawer();
  showToast(`已删除模板：${templateID}`);
}

async function openDirectoryBrowser() {
  showDirectoryBrowser.value = true;
  directoryBrowserError.value = "";
  if (!directoryBrowser.value) {
    void browseDirectory();
  }
}

function applyProjectDirectory(path: string) {
  if (directorySelectionTarget.value === "template-initializer") {
    templateInitializerForm.value.targetPath = path;
    templateInitializerPreview.value = null;
    templateInitializerResult.value = null;
    return;
  }
  importForm.value.path = path;
  if (!importForm.value.name) {
    importForm.value.name = baseNameFromPath(path);
  }
}

async function chooseProjectDirectory(target: "import" | "template-initializer" = "import") {
  directorySelectionTarget.value = target;
  directoryBrowserError.value = "";
  showToast("正在打开系统目录选择器...");
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), nativePickerTimeout);
  try {
    const selected = await fetchNativeLocalDirectory(controller.signal);
    if (!selected) {
      return;
    }
    applyProjectDirectory(selected.path);
  } catch {
    showToast("系统目录选择器未响应，已打开内置选择器");
    await openDirectoryBrowser();
  } finally {
    window.clearTimeout(timeout);
  }
}

function openTemplateInitializer() {
  templateInitializerError.value = "";
  templateInitializerPreview.value = null;
  templateInitializerResult.value = null;
  showTemplateInitializerModal.value = true;
}

async function previewTemplateInitializer() {
  templateInitializerBusy.value = true;
  templateInitializerError.value = "";
  templateInitializerResult.value = null;
  try {
    templateInitializerPreview.value = await previewTemplateInitialization(templateInitializerForm.value);
  } catch (err) {
    templateInitializerPreview.value = null;
    templateInitializerError.value = errorMessage(err);
  } finally {
    templateInitializerBusy.value = false;
  }
}

async function applyTemplateInitializer() {
  templateInitializerBusy.value = true;
  templateInitializerError.value = "";
  templateInitializerResult.value = null;
  let importedProject: Project | null = null;
  try {
    let preview = templateInitializerPreview.value;
    if (!preview) {
      preview = await previewTemplateInitialization(templateInitializerForm.value);
      templateInitializerPreview.value = preview;
    }

    const result = await applyTemplateInitialization(preview.planId);
    templateInitializerResult.value = result;
    templateInitializerPreview.value = null;
    showToast("正在导入新项目...");
    importedProject = await importProject({
      name: baseNameFromPath(result.targetPath),
      path: result.targetPath,
      projectType: result.projectType,
    });
    showToast("正在安装 graphify 官方集成...");
    await installGraphifyIntegration(importedProject.id);
    await finishProjectImport(importedProject);
    showTemplateInitializerModal.value = false;
    showToast(`已创建 ${result.summary.create} 个文件，并自动导入项目：${importedProject.name}。`);
  } catch (err) {
    const message = errorMessage(err);
    templateInitializerError.value = importedProject
      ? `AI 配置和项目导入已完成，但 graphify 官方集成安装失败：${message}`
      : templateInitializerResult.value
        ? `AI 配置已创建，但自动导入项目失败：${message}`
        : message;
  } finally {
    templateInitializerBusy.value = false;
  }
}

async function browseDirectory(path?: string) {
  directoryBrowserLoading.value = true;
  directoryBrowserError.value = "";
  try {
    directoryBrowser.value = await fetchLocalDirectories(path);
    directoryAddress.value = directoryBrowser.value.path;
    selectedDirectoryPath.value = directoryBrowser.value.path;
  } catch (err) {
    directoryBrowserError.value = err instanceof Error ? err.message : "目录不可访问";
  } finally {
    directoryBrowserLoading.value = false;
  }
}

function selectDirectory(path: string) {
  selectedDirectoryPath.value = path;
  directoryAddress.value = path;
}

function openSelectedDirectory() {
  if (!selectedDirectoryPath.value) return;
  void browseDirectory(selectedDirectoryPath.value);
}

function browseDirectoryEntry(entry: LocalDirectoryEntry) {
  selectDirectory(entry.path);
  void browseDirectory(entry.path);
}

function submitDirectoryAddress() {
  const path = directoryAddress.value.trim();
  if (!path) {
    void browseDirectory();
    return;
  }
  void browseDirectory(path);
}

function useBrowsedDirectory() {
  const selectedPath = selectedDirectoryPath.value || directoryBrowser.value?.path || "";
  if (!selectedPath) return;
  applyProjectDirectory(selectedPath);
  closeDirectoryBrowser();
}

function openImportProjectModal() {
  importGroupIds.value = [];
  importError.value = "";
  importProgress.value = { stage: "", percent: 0, indeterminate: false };
  importForm.value = {
    name: "",
    path: "",
    projectType: "general",
  };
  showImportModal.value = true;
}

function closeDirectoryBrowser() {
  showDirectoryBrowser.value = false;
  directoryBrowserError.value = "";
}

function baseNameFromPath(path: string): string {
  const normalized = path.replace(/[\\\/]+$/, "");
  return normalized.split(/[\\\/]/).pop() || "imported-project";
}

function setImportProgress(stage: string, percent: number, indeterminate = false) {
  importProgress.value = {
    stage,
    percent: Math.max(0, Math.min(100, percent)),
    indeterminate,
  };
}

async function importProjectAction() {
  if (importBusy.value) return;
  importBusy.value = true;
  importError.value = "";
  setImportProgress("正在导入项目", 8);
  let project: Project | null = null;
  try {
    project = await importProject({ ...importForm.value, groupIds: [...importGroupIds.value] });
    showToast("正在同步项目 AI 配置并安装 graphify 官方集成...");

    setImportProgress("正在检查项目 AI 配置", 16);
    const initializationPreview = await previewTemplateInitialization({
      targetPath: project.localPath || project.path,
      projectType: project.projectType,
    });
    if (!initializationPreview.planId) {
      throw new Error("项目 AI 配置初始化计划无效");
    }
    // Apply is intentionally run even when the preview is all unchanged/conflict:
    // the backend rechecks every target and keeps the operation idempotent.
    setImportProgress("正在写入 AI 配置和 graphify MCP 配置", 28);
    const initializationResult = await applyTemplateInitialization(initializationPreview.planId);
    setImportProgress("正在安装 graphify 官方集成", 46);
    const integration = await installGraphifyIntegration(project.id);
    // Import scans the project before initialization. Rescan so the newly
    // materialized AI files are reflected in the project and config copies.
    setImportProgress("正在刷新项目配置", 62);
    project = (await rescanProject(project.id)).project;

    setImportProgress("正在完成项目导入", 96);
    await finishProjectImport(project);
    showImportModal.value = false;
    importGroupIds.value = [];
    setImportProgress("导入完成", 100);
    showToast(
      `已导入项目：${project.name}；AI 配置 ${initializationResult.summary.create + initializationResult.summary.update} 项，graphify 官方集成 ${integration.steps.filter((step) => step.status === "ok").length} 项`,
    );
  } catch (err) {
    if (project) {
      // The project record is already persisted by /api/projects/import. Keep it
      // visible even if a local template or graphify dependency is unavailable.
      try {
        project = (await rescanProject(project.id)).project;
      } catch {
        // Keep the original imported project when the post-import rescan fails.
      }
      try {
        await finishProjectImport(project);
      } catch {
        // Preserve the original setup error for the user.
      }
      importError.value = `项目已导入，但 AI 配置、graphify 官方集成或 GBrain 初始化失败：${errorMessage(err)}`;
    } else {
      importError.value = errorMessage(err);
    }
  } finally {
    importBusy.value = false;
  }
}

async function finishProjectImport(project: Project) {
  const copies = await fetchProjectConfig(project.id);
  await refreshBootstrap();
  projects.value = upsertProject(projects.value, project);
  projectConfigSets.value = { ...projectConfigSets.value, [project.id]: copies };
  selectedProjectId.value = project.id;
  projectGroupMembershipIds.value = projectGroups.value.filter((group) => group.projectIds.includes(project.id)).map((group) => group.id);
  activePage.value = "project-detail";
}

async function saveCurrentProjectGroups() {
  if (!currentProject.value) return;
  const projectId = currentProject.value.id;
  await updateProjectGroups(projectId, projectGroupMembershipIds.value);
  await refreshBootstrap();
  selectedProjectId.value = projectId;
  projectGroupMembershipIds.value = currentProjectGroups.value.map((group) => group.id);
  showToast("Project Groups updated.");
}

async function deleteProjectAction(project: Project) {
  if (!window.confirm(projectDeleteImpactMessage(project))) {
    return;
  }
  await deleteProjectApi(project.id);
  projects.value = projects.value.filter((item) => item.id !== project.id);
  const nextSets = { ...projectConfigSets.value };
  delete nextSets[project.id];
  projectConfigSets.value = nextSets;
  if (selectedProjectId.value === project.id) {
    selectedProjectId.value = projects.value[0]?.id ?? "";
    activePage.value = "projects";
  }
  showToast(`已移除项目：${project.name}`);
}

async function syncSelectedProjectCopy() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const copy = await syncProjectCopy(currentProject.value.id, selectedProjectCopy.value.id);
    replaceProjectCopy(currentProject.value.id, copy);
    copyEditorContent.value = copy.content ?? "";
    copyEditing.value = false;
    showToast(`已同步模板到项目副本：${copy.name}`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

async function detachSelectedProjectCopy() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const copy = await detachProjectCopy(currentProject.value.id, selectedProjectCopy.value.id);
    replaceProjectCopy(currentProject.value.id, copy);
    showToast(`已解除模板关联并转为项目专属：${copy.name}`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

function applyProjectCopyMutation(project: Project, copies: ProjectCopy[], nextCopy?: ProjectCopy | null) {
  projects.value = upsertProject(projects.value, project);
  projectConfigSets.value = {
    ...projectConfigSets.value,
    [project.id]: copies,
  };
  if (nextCopy !== undefined) {
    selectedProjectCopy.value = nextCopy;
  }
}

async function saveProjectCopyEdits() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const hasCodexToml = (selectedProjectCopy.value.projections ?? []).some(
      (p) => p.client === "codex" && p.path.toLowerCase().endsWith(".toml"),
    );
    const result = await updateProjectCopy(currentProject.value.id, selectedProjectCopy.value.id, {
      content: copyEditorContent.value,
      codexContent: hasCodexToml ? copyEditorCodexContent.value : undefined,
      syncProjections: copyEditorSyncProjections.value,
    });
    applyProjectCopyMutation(result.project, result.copies, result.copy);
    copyEditorContent.value = result.copy.content ?? "";
    copyEditing.value = false;
    showToast(`已保存配置修改：${result.copy.name}`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

async function deleteSelectedProjectCopy() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  const copy = selectedProjectCopy.value;
  const paths = copy.projections?.map((p) => p.path) ?? [copy.path];
  if (!window.confirm(`确定彻底删除配置「${copy.name}」吗？\n\n将删除磁盘文件：\n${paths.join("\n")}`)) {
    return;
  }
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const result = await deleteProjectCopy(currentProject.value.id, copy.id);
    applyProjectCopyMutation(result.project, result.copies, null);
    selectedBatchCopyIds.value = selectedBatchCopyIds.value.filter((id) => id !== copy.id);
    drawerMode.value = null;
    showToast(`已删除 ${copy.name}（共清理 ${result.deletedPaths.length} 个文件）`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

async function adoptSelectedProjectCopy() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const result = await adoptProjectCopy(currentProject.value.id, selectedProjectCopy.value.id);
    applyProjectCopyMutation(result.project, result.copies, result.copy);
    showToast(`已收编为项目专属配置：${result.copy.name}`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

async function alignSelectedProjectCopyProjections() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const result = await alignProjectCopyProjections(currentProject.value.id, selectedProjectCopy.value.id);
    applyProjectCopyMutation(result.project, result.copies, result.copy);
    showToast(`已对齐多客户端投影：${result.copy.name}`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

async function promoteSelectedProjectCopy() {
  if (!selectedProjectCopy.value || !currentProject.value || copyActionBusy.value) return;
  copyActionBusy.value = true;
  copyActionError.value = "";
  try {
    const result = await promoteProjectCopy(currentProject.value.id, selectedProjectCopy.value.id, {
      name: promoteForm.value.name.trim() || undefined,
      slug: promoteForm.value.slug.trim() || undefined,
      summary: promoteForm.value.summary.trim() || undefined,
      overwrite: promoteForm.value.overwrite,
    });
    const kindMap: Record<ProjectCopyKind, TemplateKind> = {
      agent: "agents",
      rule: "rules",
      skill: "skills",
    };
    const collection = kindMap[result.template.kind];
    const existing = templateLibrary.value[collection].some((t) => t.id === result.template.id);
    templateLibrary.value = {
      ...templateLibrary.value,
      [collection]: existing
        ? templateLibrary.value[collection].map((t) => (t.id === result.template.id ? result.template : t))
        : [...templateLibrary.value[collection], result.template],
    };
    applyProjectCopyMutation(result.project, result.copies, result.copy);
    showPromotePanel.value = false;
    showToast(`已升格发布为 Nexus 公共模板：${result.template.name}`);
  } catch (err) {
    copyActionError.value = errorMessage(err);
  } finally {
    copyActionBusy.value = false;
  }
}

function openCreateCopyModal() {
  const kind = currentProjectResourceKind.value;
  createCopyError.value = "";
  createCopyForm.value = {
    kind,
    name: "",
    slug: "",
    summary: "",
    targets: kind === "rule" ? ["claude"] : ["claude", "codex"],
    content: defaultCreateSkeleton(kind, "", ""),
    codexContent: kind === "agent" ? 'name = "custom-agent"\nmodel = "gpt-6-luna"\nmodel_reasoning_effort = "high"\n' : "",
  };
  showCreateCopyModal.value = true;
}

function refreshCreateCopySkeleton() {
  const f = createCopyForm.value;
  const slug =
    (f.slug || f.name)
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "") || `custom-${f.kind}`;
  f.content = defaultCreateSkeleton(f.kind, slug, f.summary);
  if (f.kind === "agent") {
    f.codexContent = `name = "${slug}"\nmodel = "gpt-6-luna"\nmodel_reasoning_effort = "high"\n`;
  }
}

async function submitCreateProjectCopy() {
  if (!currentProject.value || createCopyBusy.value) return;
  const f = createCopyForm.value;
  if (!f.name.trim() && !f.slug.trim()) {
    createCopyError.value = "请填写配置名称或标识（slug）。";
    return;
  }
  createCopyBusy.value = true;
  createCopyError.value = "";
  try {
    const result = await createProjectCopy(currentProject.value.id, {
      kind: f.kind,
      name: f.name.trim() || f.slug.trim(),
      slug: f.slug.trim() || undefined,
      summary: f.summary.trim() || undefined,
      targets: f.targets,
      content: f.content,
      codexContent: f.kind === "agent" ? f.codexContent : undefined,
    });
    applyProjectCopyMutation(result.project, result.copies);
    showCreateCopyModal.value = false;
    showToast(`已创建项目专属${kindLabel(f.kind)}：${result.copy.name}`);
    openProjectCopyDrawer(result.copy);
  } catch (err) {
    createCopyError.value = errorMessage(err);
  } finally {
    createCopyBusy.value = false;
  }
}

function openAddFromTemplateModal() {
  addTemplateSearch.value = "";
  addTemplateError.value = "";
  addTemplateBusyId.value = "";
  showAddFromTemplateModal.value = true;
}

async function addTemplateToCurrentProject(item: TemplateItem) {
  if (!currentProject.value || addTemplateBusyId.value) return;
  addTemplateBusyId.value = item.id;
  addTemplateError.value = "";
  try {
    const added = await addProjectCopyFromTemplate(currentProject.value.id, item.kind, item.id);
    const rescanned = await rescanProject(currentProject.value.id);
    applyProjectCopyMutation(rescanned.project, rescanned.copies);
    showToast(`已添加模板到项目：${added.name}`);
  } catch (err) {
    addTemplateError.value = errorMessage(err);
  } finally {
    addTemplateBusyId.value = "";
  }
}

function toggleBatchSelectMode() {
  batchSelectMode.value = !batchSelectMode.value;
  if (!batchSelectMode.value) {
    selectedBatchCopyIds.value = [];
  }
}

function toggleBatchCopySelection(copyId: string) {
  const next = new Set(selectedBatchCopyIds.value);
  if (next.has(copyId)) next.delete(copyId);
  else next.add(copyId);
  selectedBatchCopyIds.value = [...next];
}

function selectAllRetiredInCurrentPage() {
  const retiredIds = currentProjectResourceCopies.value
    .filter((copy) => effectiveOwnership(copy) === "retired_template")
    .map((copy) => copy.id);
  batchSelectMode.value = true;
  selectedBatchCopyIds.value = retiredIds;
}

function openBatchCleanupRetired() {
  selectAllRetiredInCurrentPage();
  if (selectedBatchCopyIds.value.length === 0) {
    showToast("当前分类没有已退役旧模板需要清理。");
    return;
  }
  batchDeleteError.value = "";
  showBatchDeleteModal.value = true;
}

function openBatchDeleteSelected() {
  if (selectedBatchCopyIds.value.length === 0) return;
  batchDeleteError.value = "";
  showBatchDeleteModal.value = true;
}

async function confirmBatchDelete() {
  if (!currentProject.value || selectedBatchCopyIds.value.length === 0 || batchDeleteBusy.value) return;
  batchDeleteBusy.value = true;
  batchDeleteError.value = "";
  try {
    const result = await batchDeleteProjectCopies(currentProject.value.id, selectedBatchCopyIds.value);
    applyProjectCopyMutation(result.project, result.copies);
    showBatchDeleteModal.value = false;
    batchSelectMode.value = false;
    selectedBatchCopyIds.value = [];
    if (selectedProjectCopy.value && !result.copies.some((c) => c.id === selectedProjectCopy.value?.id)) {
      selectedProjectCopy.value = null;
      if (drawerMode.value === "project-copy") drawerMode.value = null;
    }
    showToast(`已清理 ${result.deletedCount} 项配置（共删除 ${result.deletedPaths.length} 个文件）。`);
  } catch (err) {
    batchDeleteError.value = errorMessage(err);
  } finally {
    batchDeleteBusy.value = false;
  }
}

async function runProxyTest() {
  if (!selectedRoute.value) return;
  proxyResult.value = null;
  proxyError.value = "";
  const model = modelForRoute(selectedRoute.value);
  const client = selectedRoute.value.client.startsWith("Codex") ? "codex" : "claude";
  try {
    proxyResult.value = await resolveModelRoute(client, model);
  } catch (err) {
    proxyError.value = err instanceof Error ? err.message : "route test failed";
  }
}

async function runProxyFailureTest() {
  proxyResult.value = null;
  proxyError.value = "";
  try {
    await resolveModelRoute("codex", "unknown-model");
    proxyError.value = "Unexpected success for failure sample.";
  } catch (err) {
    proxyError.value = err instanceof Error ? err.message : "route test failed";
  }
}

function saveRouteMock() {
  routeSaveFeedback.value = "路由配置已模拟保存，实际 API key 仍只读取运行时环境变量。";
  showToast("模型路由已模拟保存");
}

function modelForRoute(route: ModelRoute): string {
  if (route.source === "claude-*") return "claude-sonnet-4";
  if (route.source === "deepseek-*") return "deepseek-v4-pro";
  if (route.source === "glm-*") return "glm-5.2";
  return route.source;
}

function showToast(message: string) {
  toast.value = message;
  window.setTimeout(() => {
    if (toast.value === message) toast.value = "";
  }, 1800);
}

async function loadData() {
  loading.value = true;
  error.value = "";
  const failures: string[] = [];

  const results = await Promise.allSettled([
    fetchBootstrap(),
    fetchModelRoutes(),
    fetchInfrastructure(),
    fetchInfrastructureCatalog(),
    fetchUserSkills(),
  ]);
  const [bootstrap, routeList, infraList, infraCatalog, userSkillList] = results;

  if (bootstrap.status === "fulfilled") {
    applyBootstrap(bootstrap.value);
  } else {
    failures.push(errorMessage(bootstrap.reason));
  }

  if (routeList.status === "fulfilled") {
    modelRoutes.value = routeList.value;
  } else {
    failures.push(errorMessage(routeList.reason));
  }

  if (infraList.status === "fulfilled") {
    infrastructureItems.value = infraList.value;
  } else {
    failures.push(errorMessage(infraList.reason));
  }

  if (infraCatalog.status === "fulfilled") {
    availableInfrastructureItems.value = infraCatalog.value;
  } else {
    failures.push(errorMessage(infraCatalog.reason));
  }

  if (userSkillList.status === "fulfilled") {
    userSkills.value = userSkillList.value;
  } else {
    failures.push(errorMessage(userSkillList.reason));
  }

  error.value = failures.length > 0 ? failures.join("; ") : "";
  loading.value = false;
}

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err || "Failed to load Nexus Agents data.");
}

function applyBootstrap(data: BootstrapData) {
  templateLibrary.value = data.templateLibrary ?? emptyLibrary;
  projects.value = data.projects ?? [];
  projectGroups.value = data.projectGroups ?? [];
  projectConfigSets.value = data.projectConfigSets ?? {};
  selectedProjectId.value = projects.value[0]?.id ?? selectedProjectId.value;
  if (selectedProjectId.value) {
    syncProjectGroupSelection(selectedProjectId.value);
  }
}

onMounted(loadData);
</script>

<template>
  <div class="app">
    <aside class="sidebar">
      <div class="sidebar-logo">
        <div class="logo-icon">N</div>
        <div>
          <div class="logo-text">Nexus Agents</div>
          <div class="logo-sub">AI Development Console</div>
        </div>
      </div>

      <div class="sidebar-section">
        <div class="sidebar-label">Template Library</div>
        <button class="sidebar-item" :class="{ active: activePage === 'agents' }" type="button" @click="openPage('agents')">
          <span class="sidebar-icon">A</span><span>Agents</span>
        </button>
        <button class="sidebar-item" :class="{ active: activePage === 'rules' }" type="button" @click="openPage('rules')">
          <span class="sidebar-icon">R</span><span>Rules</span>
        </button>
        <button class="sidebar-item" :class="{ active: activePage === 'skills' }" type="button" @click="openPage('skills')">
          <span class="sidebar-icon">S</span><span>Skills</span>
        </button>
      </div>

      <div class="sidebar-section">
        <div class="sidebar-label">System</div>
        <button class="sidebar-item" :class="{ active: activePage === 'infrastructure' }" type="button" @click="openPage('infrastructure')">
          <span class="sidebar-icon">I</span><span>Infrastructure</span>
        </button>
        <button class="sidebar-item" :class="{ active: activePage === 'user-skills' }" type="button" @click="openPage('user-skills')">
          <span class="sidebar-icon">G</span><span>Global Skills</span>
        </button>
        <button class="sidebar-item" :class="{ active: activePage === 'model-routes' }" type="button" @click="openPage('model-routes')">
          <span class="sidebar-icon">M</span><span>Model Proxy</span>
        </button>
      </div>

      <div class="sidebar-section compact">
        <div class="sidebar-label">Projects</div>
        <button class="sidebar-item" :class="{ active: activePage === 'projects' }" type="button" @click="openPage('projects')">
          <span class="sidebar-icon">P</span><span>All Projects</span>
        </button>
      </div>
      <div class="project-list">
        <div v-for="project in projects" :key="project.id" class="project-tree-item" :class="{ collapsed: !isProjectExpanded(project.id) }">
          <button
            class="project-entry project-root"
            :class="{ active: selectedProjectId === project.id && activePage.startsWith('project-') }"
            type="button"
            :aria-expanded="isProjectExpanded(project.id)"
            :title="isProjectExpanded(project.id) ? '收起子项' : '展开子项'"
            @click="handleProjectRootClick(project.id)"
          >
            <span class="project-caret" aria-hidden="true"></span>
            <span class="project-dot" :class="project.status"></span>
            <span class="project-name">{{ project.name }}</span>
            <span class="project-mini-group">
              <span v-if="projectHealthFor(project.id).retiredCount > 0" class="project-mini-warn" :title="`${projectHealthFor(project.id).retiredCount} 项已退役旧模板待清理`">⚠{{ projectHealthFor(project.id).retiredCount }}</span>
              <span class="project-mini">{{ projectHealthFor(project.id).activeCount }}</span>
            </span>
          </button>
          <div v-show="isProjectExpanded(project.id)" class="project-children">
            <button class="project-child" :class="{ active: selectedProjectId === project.id && activePage === 'project-detail' }" type="button" @click="openProject(project.id)">Overview</button>
            <button class="project-child project-child-row" :class="{ active: selectedProjectId === project.id && activePage === 'project-agents' }" type="button" @click="openProjectResource(project.id, 'project-agents')">
              <span>Agents</span>
              <span class="project-child-badges">
                <span v-if="projectKindHealthFor(project.id, 'agent').retiredCount > 0" class="project-mini-warn">⚠{{ projectKindHealthFor(project.id, 'agent').retiredCount }}</span>
                <span class="project-child-count">{{ projectKindHealthFor(project.id, 'agent').activeCount }}</span>
              </span>
            </button>
            <button class="project-child project-child-row" :class="{ active: selectedProjectId === project.id && activePage === 'project-rules' }" type="button" @click="openProjectResource(project.id, 'project-rules')">
              <span>Rules</span>
              <span class="project-child-badges">
                <span v-if="projectKindHealthFor(project.id, 'rule').retiredCount > 0" class="project-mini-warn">⚠{{ projectKindHealthFor(project.id, 'rule').retiredCount }}</span>
                <span class="project-child-count">{{ projectKindHealthFor(project.id, 'rule').activeCount }}</span>
              </span>
            </button>
            <button class="project-child project-child-row" :class="{ active: selectedProjectId === project.id && activePage === 'project-skills' }" type="button" @click="openProjectResource(project.id, 'project-skills')">
              <span>Skills</span>
              <span class="project-child-badges">
                <span v-if="projectKindHealthFor(project.id, 'skill').retiredCount > 0" class="project-mini-warn">⚠{{ projectKindHealthFor(project.id, 'skill').retiredCount }}</span>
                <span class="project-child-count">{{ projectKindHealthFor(project.id, 'skill').activeCount }}</span>
              </span>
            </button>
            <button class="project-child" :class="{ active: selectedProjectId === project.id && activePage === 'project-knowledge' }" type="button" @click="openProjectResource(project.id, 'project-knowledge')">Knowledge Base</button>
          </div>
        </div>
      </div>
    </aside>

    <main class="main">
      <header class="topbar">
        <nav class="breadcrumb">
          <template v-for="(part, index) in breadcrumb" :key="part">
            <span :class="index === breadcrumb.length - 1 ? 'breadcrumb-current' : 'breadcrumb-link'">{{ part }}</span>
            <span v-if="index < breadcrumb.length - 1" class="breadcrumb-sep">/</span>
          </template>
        </nav>
      </header>

      <section class="content">
        <div v-if="loading" class="panel panel-pad">Loading Nexus Agents...</div>
        <div v-else-if="error" class="panel panel-pad error-text">{{ error }}</div>

        <template v-else>
          <section v-if="activePage === 'projects'" class="page active">
            <div class="page-header">
              <div class="page-description">统一导入和管理项目自己的 Agents、Rules、Skills 配置副本，模板同步保持手动触发。</div>
              <div class="page-actions">
                <button class="btn-secondary" type="button" @click="openTemplateInitializer">快速配置新项目</button>
                <button class="btn-primary" type="button" @click="openImportProjectModal">导入项目</button>
              </div>
            </div>
            <div class="stats-row">
              <div class="stat-card"><div class="stat-icon purple">P</div><div><div class="stat-num">{{ projects.length }}</div><div class="stat-label">Managed projects</div></div></div>
              <div class="stat-card"><div class="stat-icon teal">A</div><div><div class="stat-num">{{ projects[0]?.configSummary.agents ?? 0 }}</div><div class="stat-label">Imported agents</div></div></div>
              <div class="stat-card"><div class="stat-icon orange">R</div><div><div class="stat-num">{{ projects[0]?.configSummary.rules ?? 0 }}</div><div class="stat-label">Active rules</div></div></div>
              <div class="stat-card"><div class="stat-icon pink">S</div><div><div class="stat-num">{{ projects[0]?.configSummary.skills ?? 0 }}</div><div class="stat-label">Shared skills</div></div></div>
            </div>
            <div class="table-wrap">
              <table>
                <thead><tr><th>Project</th><th>Groups</th><th>Status</th><th>Agents</th><th>Rules</th><th>Skills</th><th>Updated</th><th></th></tr></thead>
                <tbody>
                  <tr v-for="project in projects" :key="project.id">
                    <td><button class="link-btn" type="button" @click="openProject(project.id)">{{ project.name }}</button><div class="dim mono">{{ project.path }}</div></td>
                    <td><div class="knowledge-terms"><span v-for="group in groupsForProject(project.id)" :key="group.id" class="chip chip-purple">{{ group.name }}</span><span v-if="groupsForProject(project.id).length === 0" class="muted">standalone</span></div></td>
                    <td><span class="chip" :class="`chip-${statusTone(project.status)}`">{{ project.status }}</span></td>
                    <td>{{ project.configSummary.agents }}</td>
                    <td>{{ project.configSummary.rules }}</td>
                    <td>{{ project.configSummary.skills }}</td>
                    <td class="muted">{{ project.updatedAt }}</td>
                    <td class="row-actions">
                      <button class="link-btn" type="button" @click="openProject(project.id)">详情</button>
                      <button class="link-btn danger" type="button" @click="deleteProjectAction(project)">删除</button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <section v-else-if="activePage === 'agents' || activePage === 'rules' || activePage === 'skills'" class="page active">
            <div class="page-header">
              <div class="page-description">这里是全局模板库。项目会复制模板生成自己的 Project Config Set 副本，后续通过手动同步追踪版本差异。</div>
              <button class="btn-primary" type="button" @click="createTemplateForCurrentPage">新建 {{ pageTitle(activePage) }}</button>
            </div>
            <div class="asset-grid">
              <article v-for="item in currentTemplateItems" :key="item.id" class="asset-card" :class="[item.kind, agentModelClass(item)]">
                <div class="asset-card-header">
                  <div class="asset-icon" :class="kindIcon(item.kind)" aria-hidden="true"></div>
                  <div>
                    <div class="asset-title">{{ item.name }}</div>
                    <div class="asset-meta">Template Library / {{ item.entry || item.slug }}</div>
                  </div>
                  <span class="chip" :class="`chip-${statusTone(item.status)}`">{{ item.status }}</span>
                </div>
                <div class="asset-card-body">
                  <div class="asset-desc">{{ item.summary }}</div>
                  <div class="asset-template-meta">
                    <span v-if="item.kind === 'agent'">{{ item.modelTier }}</span>
                    <span v-else-if="item.kind === 'rule'">{{ item.source || item.entry }}</span>
                    <span v-else-if="item.kind === 'skill'">{{ item.source || item.entry }}</span>
                    <span v-else>v{{ item.version }}</span>
                    <span>{{ templateUsageCount(item.id) }} projects</span>
                    <span>{{ item.updatedAt }}</span>
                  </div>
                </div>
                <div class="asset-card-footer">
                  <div class="asset-chip-row"><span v-for="chip in templateFooterChips(item)" :key="chip" class="chip chip-teal">{{ chip }}</span></div>
                  <button class="link-btn" type="button" @click="openTemplateDrawer(currentTemplateKind, item)">查看</button>
                </div>
              </article>
            </div>
          </section>

          <section v-else-if="activePage === 'project-detail' && currentProject" class="page active">
            <div class="page-header">
              <div class="page-description">{{ currentProject.name }} 的 Harness 配置总览：区分 Nexus 公共模板、项目专属配置与已退役旧模板，支持在同步中心按文件勾选应用与对比 Diff。</div>
              <div class="page-actions">
                <button class="btn-primary" type="button" :disabled="projectTemplateSyncing" @click="syncCurrentProjectTemplates">{{ projectTemplateSyncing ? "加载中..." : "同步中心（Sync & Diff）" }}</button>
                <button class="btn-secondary" type="button" @click="rescanCurrentProject">重新扫描</button>
                <button class="btn-secondary" type="button" @click="openSyncPreviewDrawer">副本清单</button>
                <button class="btn-secondary danger" type="button" @click="deleteProjectAction(currentProject)">从 Nexus 移除</button>
              </div>
            </div>
            <div v-if="currentProjectHealth.retiredCount > 0 || currentProjectHealth.updatableCount > 0 || currentProjectHealth.driftedCount > 0" class="workbench-health-banner">
              <div class="workbench-health-copy">
                <strong>Harness 配置待治理</strong>
                <span>
                  <template v-if="currentProjectHealth.retiredCount > 0">检测到 <b>{{ currentProjectHealth.retiredCount }}</b> 项已退役旧模板</template>
                  <template v-if="currentProjectHealth.retiredCount > 0 && (currentProjectHealth.updatableCount > 0 || currentProjectHealth.driftedCount > 0)"> · </template>
                  <template v-if="currentProjectHealth.updatableCount > 0"><b>{{ currentProjectHealth.updatableCount }}</b> 项上游模板可更新</template>
                  <template v-if="currentProjectHealth.updatableCount > 0 && currentProjectHealth.driftedCount > 0"> · </template>
                  <template v-if="currentProjectHealth.driftedCount > 0"><b>{{ currentProjectHealth.driftedCount }}</b> 组多端投影漂移</template>
                </span>
              </div>
              <div class="workbench-health-actions">
                <button class="btn-primary" type="button" :disabled="projectTemplateSyncing" @click="openProjectTemplateSyncPreview">打开同步中心处理</button>
              </div>
            </div>
            <section class="panel panel-pad local-import-panel">
              <div class="detail-list">
                <div><span>local path</span><strong class="mono">{{ currentProject.localPath || currentProject.path }}</strong></div>
                <div><span>project type</span><strong>{{ currentProject.projectType || 'general' }}</strong></div>
                <div><span>repo key</span><strong class="mono">{{ currentProject.repoKey || '-' }}</strong></div>
                <div><span>local config</span><strong class="mono">{{ currentProject.localConfigPath || '.nexus' }}</strong></div>
                <div><span>git ignore</span><strong>{{ currentProject.localConfigIgnored ? 'ignored' : 'not ignored' }}</strong></div>
              </div>
              <div class="project-group-membership">
                <div>
                  <strong>项目组</strong>
                  <p class="muted">项目组由 Nexus 统一维护；这里只选择已有项目组，不允许临时输入名称。项目知识仍然只索引一次。</p>
                </div>
                <div class="project-group-options">
                  <label v-for="group in projectGroups" :key="group.id" class="project-group-option">
                    <input v-model="projectGroupMembershipIds" type="checkbox" :value="group.id" />
                    <span>{{ group.name }}</span>
                  </label>
                  <span v-if="projectGroups.length === 0" class="empty-inline">当前没有可用的项目组。</span>
                </div>
                <button class="btn-secondary" type="button" @click="saveCurrentProjectGroups">保存项目组</button>
              </div>
            </section>
            <div class="stats-row">
              <div class="stat-card"><div class="stat-icon purple">A</div><div><div class="stat-num">{{ currentProject.configSummary.agents }}</div><div class="stat-label">Agents</div></div></div>
              <div class="stat-card"><div class="stat-icon teal">R</div><div><div class="stat-num">{{ currentProject.configSummary.rules }}</div><div class="stat-label">Rules</div></div></div>
              <div class="stat-card"><div class="stat-icon orange">S</div><div><div class="stat-num">{{ currentProject.configSummary.skills }}</div><div class="stat-label">Skills</div></div></div>
            </div>
            <div class="grid-2 project-overview-grid">
              <section class="panel">
                <div class="panel-header"><div><div class="panel-title">同步状态</div><div class="drawer-subtitle">按 Project Config Set 聚合。</div></div></div>
                <div class="panel-body project-sync-summary">
                  <div v-for="entry in syncSummary" :key="entry.status" class="sync-summary-card">
                    <div class="sync-summary-head"><span class="chip" :class="`chip-${statusTone(entry.status)}`">{{ entry.status }}</span></div>
                    <div class="sync-summary-count">{{ entry.count }}</div>
                  </div>
                </div>
              </section>
              <section class="panel">
                <div class="panel-header"><div><div class="panel-title">资源入口</div><div class="drawer-subtitle">进入项目自己的配置副本。</div></div></div>
                <div class="panel-body project-kind-summary">
                  <button class="project-kind-card" type="button" @click="openProjectResource(currentProject.id, 'project-agents')"><span class="asset-icon asset-icon-employee"></span><span><strong>Agents</strong><span>{{ projectCopyCount('agent') }} tracked</span></span><b>{{ currentProject.configSummary.agents }}</b></button>
                  <button class="project-kind-card" type="button" @click="openProjectResource(currentProject.id, 'project-rules')"><span class="asset-icon asset-icon-handbook"></span><span><strong>Rules</strong><span>{{ projectCopyCount('rule') }} tracked</span></span><b>{{ currentProject.configSummary.rules }}</b></button>
                  <button class="project-kind-card" type="button" @click="openProjectResource(currentProject.id, 'project-skills')"><span class="asset-icon asset-icon-manual"></span><span><strong>Skills</strong><span>{{ projectCopyCount('skill') }} tracked</span></span><b>{{ currentProject.configSummary.skills }}</b></button>
                </div>
              </section>
            </div>
          </section>

                              <section v-else-if="activePage === 'project-knowledge' && currentProject" class="page active">
            <div class="knowledge-page">
              <header class="knowledge-hero">
                <div>
                  <div class="kiso-eyebrow">Knowledge Map</div>
                  <h2>{{ currentProject.name }}</h2>
                  <p class="muted">检索只使用原文索引、graphify 结构图和轻量地图。迁移、重新生成、状态与诊断都在这里。</p>
                </div>
                <div class="knowledge-hero-actions">
                  <span v-if="knowledgeStatus" class="chip" :class="knowledgeStatus.migrated ? 'chip-green' : 'chip-orange'">{{ knowledgeStatus.migrated ? "已迁移" : "未迁移" }}</span>
                  <span v-if="knowledgeStatus && knowledgeStatus.map.job.state === 'running'" class="chip chip-running"><span class="knowledge-running-dot"></span>生成中</span>
                  <button class="btn-secondary" type="button" :disabled="knowledgeStatusLoading" @click="loadKnowledgeStatus()">{{ knowledgeStatusLoading ? "刷新中..." : "刷新状态" }}</button>
                </div>
              </header>
              <div v-if="knowledgeStatusLoading && !knowledgeStatus" class="empty-inline">正在读取知识库状态...</div>
              <div v-if="knowledgeStatusError" class="empty-state danger">{{ knowledgeStatusError }}</div>

              <div v-if="knowledgeOperationShown" class="knowledge-operation is-running">
                <div class="knowledge-operation-head">
                  <span class="chip chip-running">
                    <span class="knowledge-running-dot"></span>
                    {{ knowledgeOperationVisible ? "运行中" : "启动中" }}
                  </span>
                  <div class="knowledge-operation-title">
                    <strong>{{ knowledgeOperationVisible ? knowledgePhaseLabel(knowledgeJob?.phase) : "正在启动地图任务" }}</strong>
                    <small>{{ knowledgeOperationVisible ? (knowledgeJob?.message || "OpenWiki 正在生成地图") : "正在提交重新生成请求，请稍候" }}</small>
                  </div>
                  <div class="knowledge-operation-meta">
                    <span v-if="knowledgeOperationVisible && knowledgeJob?.startedAt">已运行 {{ formatKnowledgeElapsed(knowledgeJob?.startedAt) }}</span>
                    <span v-if="knowledgeDisplayPercent !== null">{{ knowledgeDisplayPercent }}%</span>
                  </div>
                </div>
                <ol class="knowledge-steps">
                  <li
                    v-for="(step, index) in knowledgePhaseSteps"
                    :key="step.id"
                    :class="{
                      done: index < knowledgePhaseIndex(knowledgeDisplayPhase),
                      active: index === knowledgePhaseIndex(knowledgeDisplayPhase),
                    }"
                  >
                    <span class="knowledge-step-dot"></span>
                    {{ step.label }}
                  </li>
                </ol>
                <div
                  class="knowledge-progress-track"
                  :class="{ determinate: knowledgeDisplayPercent !== null }"
                  role="progressbar"
                  :aria-valuenow="knowledgeDisplayPercent ?? undefined"
                  aria-valuemin="0"
                  aria-valuemax="100"
                  aria-label="Knowledge map progress"
                >
                  <span v-if="knowledgeDisplayPercent !== null" class="knowledge-progress-fill" :style="{ width: knowledgeDisplayPercent + '%' }"></span>
                  <span v-else class="knowledge-progress-indeterminate"></span>
                </div>
                <p class="knowledge-operation-hint">任务在后台运行，可以离开本页；成功后旧地图会被整体替换，失败则保持原样。</p>
              </div>

              <div v-if="knowledgeStatus" class="stats-row">
                <div class="stat-card"><div class="stat-icon purple">G</div><div><div class="stat-num">{{ knowledgeStatus.graph.installed ? "已装" : "未装" }}</div><div class="stat-label">Graphify</div></div></div>
                <div class="stat-card"><div class="stat-icon orange">S</div><div><div class="stat-num">{{ knowledgeStatus.sourceIndex.files }}</div><div class="stat-label">原文文件</div></div></div>
                <div class="stat-card"><div class="stat-icon purple">M</div><div><div class="stat-num">{{ knowledgeStatus.map.entries }}</div><div class="stat-label">地图条目 · {{ knowledgeStatus.map.stale }} 过期</div></div></div>
              </div>

              <div v-if="knowledgeStatus" class="knowledge-layout">
                <div class="knowledge-column">
                  <section class="panel">
                    <div class="panel-header">
                      <div class="panel-title">检索状态</div>
                      <span v-if="knowledgeStatus.map.job.state === 'running'" class="chip chip-running"><span class="knowledge-running-dot"></span>运行中</span>
                    </div>
                    <div class="panel-body">
                      <div class="knowledge-sync-facts">
                        <div><span>迁移</span><strong>{{ knowledgeStatus.migrated ? "已迁移" : "未迁移" }}</strong></div>
                        <div><span>graphify</span><strong>{{ knowledgeStatus.graph.installed ? (knowledgeStatus.graph.version || "已安装") : "未安装" }}</strong></div>
                        <div><span>graphify MCP</span><strong>{{ knowledgeStatus.graph.mcp.ok ? "可用" : (knowledgeStatus.graph.mcp.reason || "不可用") }}</strong></div>
                        <div><span>原文索引</span><strong>{{ knowledgeStatus.sourceIndex.state || "unknown" }} · {{ knowledgeStatus.sourceIndex.files }} 文件{{ knowledgeStatus.sourceIndex.truncated ? " · 已截断" : "" }}</strong></div>
                        <div><span>地图</span><strong>{{ knowledgeStatus.map.domains }} 领域 · {{ knowledgeStatus.map.entries }} 条目</strong></div>
                        <div><span>OpenWiki 生成器</span><strong>{{ knowledgeStatus.map.generatorConfigured ? "已配置" : "未配置" }}</strong></div>
                      </div>
                      <p v-if="knowledgeStatus.graph.reason" class="muted">{{ knowledgeStatus.graph.reason }}</p>
                      <p v-if="knowledgeStatus.graph.refreshedAt" class="muted">图谱刷新：{{ formatDateTime(knowledgeStatus.graph.refreshedAt) }}</p>
                      <p v-if="knowledgeStatus.sourceIndex.reason" class="muted">{{ knowledgeStatus.sourceIndex.reason }}</p>
                      <p v-if="knowledgeStatus.map.maintenance.lastHead" class="muted">最近维护提交：{{ knowledgeStatus.map.maintenance.lastHead.slice(0, 12) }}</p>
                      <p v-if="knowledgeStatus.map.maintenance.lastError" class="notice danger">{{ knowledgeStatus.map.maintenance.lastError }}</p>
                    </div>
                  </section>

                  <section v-if="!knowledgeStatus.migrated" class="panel">
                    <div class="panel-header"><div class="panel-title">迁移到 graphify 官方集成</div></div>
                    <div class="panel-body">
                      <p class="muted">迁移前会逐项检查依赖；迁移会写入配置与 graphify 官方集成（AGENTS.md 段落、各助手的提示 hook、git hook 自动重建图），清理旧版遗留的 .codegraph/ 索引与对应配置，并建图；地图在迁移后异步生成。</p>
                      <div class="knowledge-sync-actions">
                        <button class="btn-secondary" type="button" :disabled="knowledgeMigrateBusy" @click="loadKnowledgeMigratePreflight">{{ knowledgeMigrateBusy ? "检查中..." : "检查依赖" }}</button>
                        <button class="btn-primary" type="button" :disabled="knowledgeMigrateBusy || !knowledgeMigratePreflight?.ok" @click="runKnowledgeMigrate">{{ knowledgeMigrateBusy ? "迁移中..." : "一键迁移" }}</button>
                      </div>
                      <div v-if="knowledgeMigrateBusy" class="knowledge-job-banner">
                        <div class="knowledge-job-head"><span class="chip chip-running"><span class="knowledge-running-dot"></span>运行中</span><strong>正在写入配置、安装官方集成并建图</strong></div>
                        <p class="muted">通常需要几十秒到几分钟，请保持页面打开。</p>
                        <div class="knowledge-progress-track"><span class="knowledge-progress-indeterminate"></span></div>
                      </div>
                      <div v-if="knowledgeMigratePreflight" class="knowledge-policy-list">
                        <div v-for="item in knowledgeMigratePreflight.items" :key="item.id" class="knowledge-policy-row">
                          <span class="chip" :class="item.ok ? 'chip-green' : (item.blocking ? 'chip-red' : 'chip-orange')">{{ item.ok ? "ok" : (item.blocking ? "缺少" : "提示") }}</span>
                          <strong>{{ item.name }}</strong>
                          <span>{{ item.detail }}</span>
                          <small v-if="!item.ok">{{ item.hint }}</small>
                        </div>
                      </div>
                      <p v-if="knowledgeMigrateMessage" class="notice">{{ knowledgeMigrateMessage }}</p>
                    </div>
                  </section>

                  <section v-else class="panel">
                    <div class="panel-header">
                      <div>
                        <div class="panel-title">轻量地图</div>
                        <div class="drawer-subtitle">由 OpenWiki 导航页转换，写入 KnowledgeBase/project/domains。</div>
                      </div>
                      <span class="chip chip-gray">{{ knowledgeStatus.map.domains }} 领域 · {{ knowledgeStatus.map.entries }} 条目</span>
                    </div>
                    <div class="panel-body">
                      <div class="knowledge-sync-actions knowledge-map-actions">
                        <button class="btn-primary" type="button" :disabled="knowledgeRegenerateBusy || knowledgeStatus.map.job.state === 'running'" @click="prepareKnowledgeRegenerate">
                          <span v-if="knowledgeRegenerateBusy" class="btn-spinner" aria-hidden="true"></span>
                          {{ knowledgeStatus.map.job.state === "running" ? "重新生成中..." : (knowledgeRegenerateSubmitting ? "正在启动..." : (knowledgeRegenerateBusy ? "读取替换范围..." : "重新生成地图")) }}
                        </button>
                        <button class="btn-secondary" type="button" :disabled="knowledgeStatusLoading" @click="loadKnowledgeStatus()">刷新状态</button>
                        <span v-if="knowledgeStatus.map.stale > 0" class="chip chip-orange">{{ knowledgeStatus.map.stale }} 个条目已过期</span>
                      </div>

                      <div v-if="knowledgeStatus.map.job.state === 'done' && knowledgeStatus.map.job.message" class="knowledge-result-banner success">
                        <span class="chip chip-green">完成</span>
                        <div>
                          <strong>地图已生成并替换旧文档</strong>
                          <small>{{ knowledgeStatus.map.job.message }}<template v-if="knowledgeStatus.map.job.startedAt"> · {{ formatDateTime(knowledgeStatus.map.job.startedAt) }}</template></small>
                        </div>
                      </div>

                      <div v-else-if="knowledgeStatus.map.job.state === 'failed'" class="knowledge-result-banner failed">
                        <span class="chip chip-red">失败</span>
                        <div>
                          <strong>上次生成失败，旧地图已保留</strong>
                          <small>{{ knowledgeStatus.map.job.message || "未知原因" }}</small>
                        </div>
                      </div>

                      <div v-if="knowledgeReplacePreview" class="knowledge-confirm-card">
                        <div class="knowledge-confirm-head">
                          <div>
                            <strong>确认替换地图文档</strong>
                            <p class="muted">OpenWiki 重新生成成功后，会整体替换下列文件；取消不会写入任何内容。</p>
                          </div>
                        </div>
                        <div class="knowledge-confirm-summary">
                          <span class="chip chip-gray">共 {{ knowledgeReplaceSummary.total }} 个文件</span>
                          <span class="chip chip-teal">Nexus 管理 {{ knowledgeReplaceSummary.managed }}</span>
                          <span v-if="knowledgeReplaceSummary.handwritten" class="chip chip-orange">手写文档 {{ knowledgeReplaceSummary.handwritten }}</span>
                        </div>
                        <div v-if="!knowledgeReplaceSummary.total" class="empty-inline">当前没有旧地图文档，将直接生成。</div>
                        <ul v-else class="knowledge-list knowledge-confirm-list">
                          <li v-for="file in knowledgePreviewFiles" :key="file.path">
                            <code>{{ file.path }}</code>
                            <span v-if="isHandwrittenKnowledgeMapFile(file)" class="chip chip-orange">手写</span>
                          </li>
                        </ul>
                        <button
                          v-if="knowledgeReplaceSummary.total > 8"
                          class="link-btn knowledge-confirm-toggle"
                          type="button"
                          @click="knowledgePreviewExpanded = !knowledgePreviewExpanded"
                        >
                          {{ knowledgePreviewExpanded ? "收起文件列表" : `展开全部 ${knowledgeReplaceSummary.total} 个文件` }}
                        </button>
                        <div class="knowledge-sync-actions">
                          <button class="btn-secondary" type="button" @click="cancelKnowledgeRegenerate">取消</button>
                          <button class="btn-primary" type="button" :disabled="knowledgeRegenerateBusy" @click="confirmKnowledgeRegenerate">
                            <span v-if="knowledgeRegenerateBusy" class="btn-spinner" aria-hidden="true"></span>
                            {{ knowledgeRegenerateBusy ? "正在启动..." : "确认取代" }}
                          </button>
                        </div>
                      </div>

                      <p v-if="knowledgeRegenerateMessage" class="notice danger">{{ knowledgeRegenerateMessage }}</p>
                      <p v-if="!knowledgeReplacePreview" class="muted knowledge-map-note">生成期间会调用 OpenWiki，通常需要几分钟；旧地图在成功前保持不变。</p>
                    </div>
                  </section>
                </div>

                <div class="knowledge-column">
                  <section class="panel">
                    <div class="panel-header">
                      <div class="panel-title">检索试查</div>
                      <button v-if="knowledgeQueryResult" class="link-btn" type="button" @click="copyText(knowledgeQueryResult.loadedKnowledgeMarkdown || '')">复制结果</button>
                    </div>
                    <div class="panel-body">
                      <form class="knowledge-query-row" @submit.prevent="runKnowledgeQuery">
                        <input v-model="knowledgeQuery" class="field-input" placeholder="输入问题或标识符，例如 LoadUid" />
                        <button class="btn-primary" type="submit" :disabled="knowledgeQueryBusy || !knowledgeQuery.trim()">
                          <span v-if="knowledgeQueryBusy" class="btn-spinner" aria-hidden="true"></span>
                          {{ knowledgeQueryBusy ? "查询中..." : "试查" }}
                        </button>
                      </form>
                      <div class="knowledge-query-examples">
                        <span class="muted">示例</span>
                        <button
                          v-for="example in knowledgeQueryExamples"
                          :key="example"
                          class="chip chip-gray knowledge-example-chip"
                          type="button"
                          :disabled="knowledgeQueryBusy"
                          @click="useKnowledgeQueryExample(example)"
                        >{{ example }}</button>
                      </div>
                      <p class="muted knowledge-query-hint">中文查询至少 3 个字符才会进入原文索引；更短时只返回诊断，不会命中。</p>
                      <div v-if="knowledgeQueryResult?.diagnostics?.zeroHit" class="knowledge-result-banner warning">
                        <span class="chip chip-orange">零命中</span>
                        <div>
                          <strong>这次没有找到任何内容</strong>
                          <small>换一个更具体的标识符或更长的中文短语再试；也可能是索引尚未刷新。</small>
                        </div>
                      </div>
                      <div v-if="knowledgeQueryError" class="empty-state danger">{{ knowledgeQueryError }}</div>
                      <div v-if="knowledgeQueryResult" class="knowledge-route-result">
                        <div class="knowledge-sync-facts">
                          <div><span>引擎</span><strong>{{ knowledgeQueryResult.engine || "source-index" }}</strong></div>
                          <div><span>范围</span><strong>{{ knowledgeQueryResult.scope || "project" }}</strong></div>
                          <div><span>降级</span><strong>{{ knowledgeQueryResult.degraded ? (knowledgeQueryResult.fallbackReason || "是") : "否" }}</strong></div>
                          <div><span>零命中</span><strong>{{ knowledgeQueryResult.diagnostics?.zeroHit ? "是" : "否" }}</strong></div>
                          <div><span>原文/地图命中</span><strong>{{ knowledgeHitCount(knowledgeQueryResult, "raw") }} / {{ knowledgeHitCount(knowledgeQueryResult, "knowledge") }}</strong></div>
                          <div><span>查过</span><strong>{{ knowledgeSearchedProjectIds(knowledgeQueryResult) }}</strong></div>
                          <div><span>未查</span><strong>{{ knowledgeNotSearchedText(knowledgeQueryResult) }}</strong></div>
                        </div>
                        <details class="knowledge-result-details" open>
                          <summary>命中的内容</summary>
                          <pre class="code-block knowledge-query-output">{{ knowledgeQueryResult.loadedKnowledgeMarkdown || "(无内容)" }}</pre>
                        </details>
                      </div>
                    </div>
                  </section>

                  <section class="panel">
                    <div class="panel-header"><div class="panel-title">最近自动任务</div><span class="muted small">每类最多显示 5 条</span></div>
                    <div class="panel-body knowledge-history-body">
                      <div v-for="kind in knowledgeHistoryKinds" :key="kind" class="knowledge-history-section">
                        <div class="knowledge-history-head">
                          <h3>{{ knowledgeHistoryLabel(kind) }}</h3>
                          <span class="chip chip-gray">{{ (knowledgeStatus.history[kind] || []).length }}</span>
                        </div>
                        <div v-if="!(knowledgeStatus.history[kind] || []).length" class="empty-inline">暂无记录</div>
                        <div v-for="(entry, index) in knowledgeHistoryEntries(kind)" :key="`${kind}-${index}-${entry.at}`" class="knowledge-run-row knowledge-history-row">
                          <time :datetime="entry.at">{{ formatDateTime(entry.at) }}</time>
                          <code>{{ entry.commit ? entry.commit.slice(0, 8) : "-" }}</code>
                          <span class="chip" :class="entry.ok ? 'chip-green' : 'chip-red'">{{ entry.ok ? "成功" : "失败" }}</span>
                          <span class="knowledge-history-text" :title="entry.summary || ''">{{ entry.summary || "-" }}</span>
                          <small v-if="!entry.ok" class="knowledge-history-reason">{{ entry.reason }}</small>
                        </div>
                        <button
                          v-if="(knowledgeStatus.history[kind] || []).length > 5"
                          class="link-btn knowledge-history-toggle"
                          type="button"
                          @click="toggleKnowledgeHistory(kind)"
                        >{{ knowledgeHistoryExpanded[kind] ? "收起" : `显示全部 ${(knowledgeStatus.history[kind] || []).length} 条` }}</button>
                      </div>
                    </div>
                  </section>
                </div>
              </div>
            </div>
          </section>
<section v-else-if="activePage === 'project-agents' || activePage === 'project-rules' || activePage === 'project-skills'" class="page active">
            <div class="workbench-header">
              <div class="page-description">Project Config Set 配置治理工作台：清晰区分 Nexus 模板、项目专属配置与已退役旧模板，支持就地新建、在线编辑、多端对齐与批量清理。</div>
              <div class="page-actions">
                <button class="btn-primary" type="button" @click="openCreateCopyModal">+ 新建项目专属</button>
                <button class="btn-secondary" type="button" @click="openAddFromTemplateModal">+ 从模板库添加</button>
                <button class="btn-secondary" type="button" :disabled="projectTemplateSyncing" @click="openProjectTemplateSyncPreview">同步中心</button>
                <button class="btn-secondary" :class="{ 'is-selected': batchSelectMode }" type="button" @click="toggleBatchSelectMode">{{ batchSelectMode ? "退出批量" : "批量管理" }}</button>
              </div>
            </div>

            <div
              v-if="currentProjectResourceHealth.retiredCount > 0 || currentProjectResourceHealth.updatableCount > 0 || currentProjectResourceHealth.driftedCount > 0 || currentProjectResourceHealth.lintIssueCount > 0"
              class="workbench-health-banner"
            >
              <div class="workbench-health-copy">
                <strong>{{ kindLabel(currentProjectResourceKind) }} 诊断提醒</strong>
                <span>
                  <template v-if="currentProjectResourceHealth.retiredCount > 0"><b>{{ currentProjectResourceHealth.retiredCount }}</b> 项已退役旧模板</template>
                  <template v-if="currentProjectResourceHealth.retiredCount > 0 && currentProjectResourceHealth.updatableCount > 0"> · </template>
                  <template v-if="currentProjectResourceHealth.updatableCount > 0"><b>{{ currentProjectResourceHealth.updatableCount }}</b> 项上游模板可更新</template>
                  <template v-if="(currentProjectResourceHealth.retiredCount > 0 || currentProjectResourceHealth.updatableCount > 0) && currentProjectResourceHealth.driftedCount > 0"> · </template>
                  <template v-if="currentProjectResourceHealth.driftedCount > 0"><b>{{ currentProjectResourceHealth.driftedCount }}</b> 项多端投影漂移</template>
                  <template v-if="(currentProjectResourceHealth.retiredCount > 0 || currentProjectResourceHealth.updatableCount > 0 || currentProjectResourceHealth.driftedCount > 0) && currentProjectResourceHealth.lintIssueCount > 0"> · </template>
                  <template v-if="currentProjectResourceHealth.lintIssueCount > 0"><b>{{ currentProjectResourceHealth.lintIssueCount }}</b> 条静态体检提示</template>
                </span>
              </div>
              <div class="workbench-health-actions">
                <button
                  v-if="currentProjectResourceHealth.retiredCount > 0"
                  class="btn-secondary danger"
                  type="button"
                  @click="openBatchCleanupRetired"
                >一键清理已退役项 ({{ currentProjectResourceHealth.retiredCount }})</button>
                <button
                  v-if="currentProjectResourceHealth.updatableCount > 0"
                  class="btn-secondary"
                  type="button"
                  @click="openProjectTemplateSyncPreview"
                >查看模板更新</button>
              </div>
            </div>

            <div class="workbench-toolbar">
              <div class="workbench-tabs" role="tablist" aria-label="按归属筛选">
                <button class="workbench-tab" :class="{ active: workbenchTab === 'all' }" type="button" @click="workbenchTab = 'all'">
                  全部 <span>{{ currentProjectResourceHealth.total }}</span>
                </button>
                <button class="workbench-tab" :class="{ active: workbenchTab === 'project_owned' }" type="button" @click="workbenchTab = 'project_owned'">
                  项目专属 <span>{{ currentProjectResourceHealth.projectOwnedCount }}</span>
                </button>
                <button class="workbench-tab" :class="{ active: workbenchTab === 'nexus_managed' }" type="button" @click="workbenchTab = 'nexus_managed'">
                  Nexus 模板 <span>{{ currentProjectResourceHealth.nexusManagedCount }}</span>
                </button>
                <button class="workbench-tab" :class="{ active: workbenchTab === 'attention', warn: currentProjectResourceHealth.attentionCount > 0 }" type="button" @click="workbenchTab = 'attention'">
                  待处理 <span>{{ currentProjectResourceHealth.attentionCount }}</span>
                </button>
                <button
                  v-if="currentProjectResourceHealth.untrackedCount > 0"
                  class="workbench-tab"
                  :class="{ active: workbenchTab === 'untracked' }"
                  type="button"
                  @click="workbenchTab = 'untracked'"
                >
                  外部工具 <span>{{ currentProjectResourceHealth.untrackedCount }}</span>
                </button>
              </div>
              <div class="workbench-filters">
                <input v-model="workbenchSearch" class="field-input workbench-search" type="search" placeholder="搜索名称、路径或说明..." />
                <div class="workbench-client-pills">
                  <button class="workbench-pill" :class="{ active: workbenchClientFilter === 'all' }" type="button" @click="workbenchClientFilter = 'all'">全部端</button>
                  <button class="workbench-pill" :class="{ active: workbenchClientFilter === 'claude' }" type="button" @click="workbenchClientFilter = 'claude'">Claude</button>
                  <button class="workbench-pill" :class="{ active: workbenchClientFilter === 'codex' }" type="button" @click="workbenchClientFilter = 'codex'">Codex</button>
                  <button class="workbench-pill" :class="{ active: workbenchClientFilter === 'opencode' }" type="button" @click="workbenchClientFilter = 'opencode'">OpenCode</button>
                </div>
              </div>
            </div>

            <div v-if="batchSelectMode || selectedBatchCopyIds.length > 0" class="workbench-batch-bar">
              <span>已选择 <strong>{{ selectedBatchCopyIds.length }}</strong> 项（共涉及 {{ selectedBatchDeletePaths.length }} 个磁盘文件）</span>
              <div class="workbench-batch-actions">
                <button
                  v-if="currentProjectResourceHealth.retiredCount > 0"
                  class="btn-secondary"
                  type="button"
                  @click="selectAllRetiredInCurrentPage"
                >全选已退役项 ({{ currentProjectResourceHealth.retiredCount }})</button>
                <button class="btn-secondary" type="button" @click="selectedBatchCopyIds = []">清空</button>
                <button
                  class="btn-secondary danger"
                  type="button"
                  :disabled="selectedBatchCopyIds.length === 0"
                  @click="openBatchDeleteSelected"
                >批量删除所选 ({{ selectedBatchCopyIds.length }})</button>
              </div>
            </div>

            <div v-if="filteredProjectResourceCopies.length === 0" class="empty-state">
              <div class="section-title">当前筛选下暂无 {{ kindLabel(currentProjectResourceKind) }} 配置</div>
              <p class="muted">可以点击右上角“+ 新建项目专属”创建该项目独有的配置，或“+ 从模板库添加”按需引入 Nexus 模板。</p>
            </div>
            <div v-else class="asset-grid">
              <article
                v-for="copy in filteredProjectResourceCopies"
                :key="copy.id"
                class="asset-card project-copy" :class="[copy.kind, projectCopyModelClass(copy)]"
                :data-ownership="effectiveOwnership(copy)"
                :data-selected="selectedBatchCopyIds.includes(copy.id) ? 'true' : undefined"
              >
                <div class="asset-card-header">
                  <div class="asset-icon" :class="kindIcon(copy.kind)" aria-hidden="true"></div>
                  <div>
                    <div class="asset-title">{{ copy.name }}</div>
                    <div class="asset-meta">{{ ownershipLabel(effectiveOwnership(copy)) }} · {{ copy.kind }}</div>
                  </div>
                  <div class="card-header-right">
                    <input
                      v-if="batchSelectMode || effectiveOwnership(copy) === 'retired_template'"
                      class="card-batch-checkbox"
                      type="checkbox"
                      :checked="selectedBatchCopyIds.includes(copy.id)"
                      :title="`勾选 ${copy.name} 用于批量清理`"
                      @click.stop
                      @change="toggleBatchCopySelection(copy.id)"
                    />
                    <span class="chip" :class="`chip-${copyBadgeInfo(copy).tone}`">{{ copyBadgeInfo(copy).label }}</span>
                  </div>
                </div>
                <div class="asset-card-body">
                  <div class="asset-desc">{{ projectCopySummary(copy) }}</div>
                  <div class="asset-template-meta"><span v-for="meta in projectCopyMeta(copy)" :key="meta">{{ meta }}</span></div>
                </div>
                <div class="asset-card-footer">
                  <div class="asset-chip-row"><span v-for="chip in projectCopyFooterChips(copy)" :key="chip" class="chip chip-teal">{{ chip }}</span></div>
                  <button class="link-btn" type="button" @click="openProjectCopyDrawer(copy)">查看</button>
                </div>
              </article>
            </div>
          </section>

          <section v-else-if="activePage === 'infrastructure'" class="page active">
            <div class="page-description">Global AI infrastructure used by Nexus Agents to reduce shell-output tokens, improve code-context retrieval, and maintain the local GBrain knowledge graph. These items are host-level services, not project templates.</div>
            <div class="page-actions infrastructure-actions">
              <button class="btn-primary" type="button" @click="openInfrastructureCatalog">新增基建</button>
            </div>
            <div class="asset-grid compact infrastructure-grid">
              <article
                v-for="item in infrastructureItems"
                :key="item.id"
                class="asset-card infrastructure-card"
                :class="item.id"
                @click="openInfrastructureDrawer(item)"
              >
                <div class="asset-card-header">
                  <div class="asset-icon asset-icon-process"></div>
                  <div>
                    <div class="asset-title">{{ item.name }}</div>
                    <div class="asset-meta">{{ item.kind }}</div>
                  </div>
                  <span class="chip" :class="`chip-${statusTone(item.status)}`">{{ item.status }}</span>
                </div>
                <div class="asset-card-body">
                  <div class="asset-desc">{{ item.summary }}</div>
                  <div class="asset-template-meta">
                    <span>{{ item.githubUrl.replace('https://github.com/', 'github.com/') }}</span>
                  </div>
                  <div class="asset-template-meta mono">
                    <span>{{ item.installCommand }}</span>
                  </div>
                </div>
                <div class="asset-card-footer">
                  <div class="asset-chip-row">
                    <span class="chip">{{ item.version ? `v${item.version}` : 'not checked' }}</span>
                  </div>
                  <div class="asset-actions">
                    <button class="link-btn" type="button" @click.stop="openInfrastructureDrawer(item)">查看</button>
                  </div>
                </div>
              </article>
            </div>
          </section>

          <section v-else-if="activePage === 'user-skills'" class="page active">
            <div class="page-description">Global skills are managed from the repository <code>skills/</code> directory. Install copies each skill folder into <code>~/.claude/skills</code> and <code>~/.codex/skills</code>; project templates are not affected.</div>
            <div class="page-actions infrastructure-actions">
              <button class="btn-secondary" type="button" @click="refreshUserSkills">Refresh</button>
            </div>
            <div v-if="userSkills.length === 0" class="empty-inline">No global skills found under skills/.</div>
            <div v-else class="asset-grid compact infrastructure-grid">
              <article v-for="item in userSkills" :key="item.id" class="asset-card infrastructure-card">
                <div class="asset-card-header">
                  <div class="asset-icon asset-icon-manual"></div>
                  <div>
                    <div class="asset-title">{{ item.name }}</div>
                    <div class="asset-meta">global skill / {{ item.fileCount }} files</div>
                  </div>
                  <span class="chip chip-teal">{{ userSkillInstalledCount(item) }}/{{ item.targets.length }}</span>
                </div>
                <div class="asset-card-body">
                  <div class="asset-desc">{{ item.description || "No description." }}</div>
                  <div class="asset-template-meta">
                    <span>{{ item.sourcePath }}</span>
                  </div>
                  <div class="asset-chip-row">
                    <span v-for="target in item.targets" :key="target.id" class="chip" :class="`chip-${statusTone(target.status)}`" :title="target.path">
                      {{ target.label }} · {{ target.status }}
                    </span>
                  </div>
                </div>
                <div class="asset-card-footer">
                  <div class="asset-chip-row">
                    <span class="chip chip-gray mono">{{ item.sourceHash.slice(0, 8) }}</span>
                  </div>
                  <div class="asset-actions">
                    <button class="btn-secondary" type="button" :disabled="userSkillBusyId === item.id" @click="installUserSkillAction(item)">
                      {{ userSkillBusyId === item.id ? "Installing..." : userSkillActionLabel(item) }}
                    </button>
                    <button v-if="userSkillManaged(item)" class="btn-secondary danger" type="button" :disabled="userSkillBusyId === item.id" @click="uninstallUserSkillAction(item)">Uninstall</button>
                  </div>
                </div>
              </article>
            </div>
          </section>

          <section v-else-if="activePage === 'model-routes'" class="page active">
            <div class="page-description">Model Proxy 是全局服务配置。Projects 和模板只引用 provider route，不参与模板同步。</div>
            <div class="grid-3">
              <section class="panel panel-pad">
                <div class="section-title">Codex Router</div>
                <span class="chip chip-green">Embedded</span>
                <div class="form-hint mono">http://127.0.0.1:8766/proxy/codex/v1</div>
              </section>
              <section class="panel panel-pad">
                <div class="section-title">Model Catalog</div>
                <span class="chip chip-green">GPT + DeepSeek + GLM + Claude</span>
                <div class="form-hint mono">http://127.0.0.1:8766/proxy/codex/model-catalog.json</div>
              </section>
              <section class="panel panel-pad">
                <div class="section-title">Auth Policy</div>
                <span class="chip chip-orange">Runtime env</span>
                <div class="form-hint">GPT routes reuse Codex bearer auth. DeepSeek, GLM, and Claude routes share the server-side Winky API key env var.</div>
              </section>
            </div>
            <section class="panel panel-pad">
              <div class="section-title">Codex Config</div>
              <pre class="code-block">model_provider = "nexus-codex"
model = "gpt-6-luna"
model_catalog_json = "C:/Users/YOUR_USER/.codex/nexus-model-catalog.json"

[model_providers.nexus-codex]
name = "Nexus Codex"
base_url = "http://127.0.0.1:8766/proxy/codex/v1"
wire_api = "responses"
requires_openai_auth = true</pre>
            </section>
            <div class="table-wrap">
              <table>
                <thead><tr><th>Client</th><th>Source</th><th>Target</th><th>Provider</th><th>Status</th><th></th></tr></thead>
                <tbody>
                  <tr v-for="route in modelRoutes" :key="route.id">
                    <td>{{ route.client }}</td>
                    <td class="mono">{{ route.source }}</td>
                    <td>{{ route.target }}</td>
                    <td>{{ route.provider }}</td>
                    <td><span class="chip chip-green">{{ route.status }}</span></td>
                    <td class="row-actions">
                      <button class="link-btn" type="button" @click="openRouteDrawer(route)">详情</button>
                      <button class="link-btn" type="button" @click="openProxyTest(route)">测试</button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </template>
      </section>
    </main>

    <div v-if="showTemplateInitializerModal" class="modal-backdrop" @click.self="showTemplateInitializerModal = false">
      <section class="modal">
        <div class="modal-header">
          <div>
            <div class="panel-title">快速配置新项目</div>
            <div class="drawer-subtitle">可先预览；点击应用会自动创建缺失的 AI 配置、导入 Projects，并安装 graphify 官方集成。</div>
          </div>
          <button class="icon-btn" type="button" @click="showTemplateInitializerModal = false">×</button>
        </div>
        <div class="modal-body">
          <label class="field-label">项目目录
            <div class="path-picker-row">
              <input v-model="templateInitializerForm.targetPath" class="field-input mono" />
              <button class="btn-secondary" type="button" @click="chooseProjectDirectory('template-initializer')">选择目录</button>
            </div>
          </label>
          <label class="field-label">项目类型
            <select v-model="templateInitializerForm.projectType" class="field-input">
              <option value="general">通用</option>
              <option value="go">Go</option>
              <option value="unity">Unity</option>
              <option value="dotnet">.NET</option>
            </select>
          </label>
          <div v-if="templateInitializerError" class="notice danger">{{ templateInitializerError }}</div>
          <div v-if="templateInitializerPreview" class="scan-preview">
            <span class="chip chip-green">创建 {{ templateInitializerPreview.summary.create }}</span>
            <span class="chip chip-blue">更新 {{ templateInitializerPreview.summary.update }}</span>
            <span class="chip chip-gray">相同 {{ templateInitializerPreview.summary.unchanged }}</span>
            <span class="chip chip-orange">冲突 {{ templateInitializerPreview.summary.conflict }}</span>
            <span class="chip chip-purple">受保护 {{ templateInitializerPreview.summary.protected }}</span>
          </div>
          <div v-if="templateInitializerPreview" class="template-initializer-list">
            <div v-for="write in templateInitializerPreview.writes" :key="write.relativePath" class="template-initializer-row">
              <span class="chip" :class="write.action === 'create' ? 'chip-green' : write.action === 'update' ? 'chip-blue' : write.action === 'conflict' ? 'chip-orange' : write.action === 'protected' ? 'chip-purple' : 'chip-gray'">{{ write.action }}</span>
              <span class="mono">{{ write.relativePath }}</span>
            </div>
          </div>
          <div v-if="templateInitializerResult" class="notice success">
            已创建 {{ templateInitializerResult.summary.create }} 个文件，并更新 {{ templateInitializerResult.summary.update }} 个忽略规则。
            <span v-if="templateInitializerError">自动导入或 graphify 官方集成安装未完成，请根据上方错误信息处理。</span>
            <span v-else>项目正在导入并安装 graphify 官方集成。</span>
          </div>
        </div>
        <div class="modal-footer">
          <button class="btn-secondary" type="button" @click="showTemplateInitializerModal = false">关闭</button>
          <button class="btn-secondary" type="button" :disabled="templateInitializerBusy" @click="previewTemplateInitializer">{{ templateInitializerBusy ? '处理中...' : '预览' }}</button>
          <button class="btn-primary" type="button" :disabled="templateInitializerBusy || !templateInitializerForm.targetPath.trim()" @click="applyTemplateInitializer">{{ templateInitializerBusy ? '正在创建并导入...' : '应用创建并导入' }}</button>
        </div>
      </section>
    </div>

    <div v-if="showImportModal" class="modal-backdrop" @click.self="showImportModal = false">
      <section class="modal">
        <div class="modal-header"><div><div class="panel-title">导入已有项目</div><div class="drawer-subtitle">导入时会按项目类型补齐缺失的 AI 配置和 graphify MCP 配置，并安装 graphify 官方集成，保持幂等。</div></div><button class="icon-btn" type="button" @click="showImportModal = false">×</button></div>
        <div class="modal-body">
          <label class="field-label">项目名称<input v-model="importForm.name" class="field-input" /></label>
          <label class="field-label">项目路径
            <div class="path-picker-row">
              <input v-model="importForm.path" class="field-input mono" />
              <button class="btn-secondary" type="button" @click="chooseProjectDirectory()">选择目录</button>
            </div>
          </label>
          <label class="field-label">项目类型
            <select v-model="importForm.projectType" class="field-input">
              <option value="general">通用</option>
              <option value="go">Go</option>
              <option value="unity">Unity</option>
              <option value="dotnet">.NET</option>
            </select>
          </label>
          <div class="project-group-picker">
            <div class="field-label">项目组 <span class="muted">可选；只能选择 Nexus 中已经维护的项目组</span></div>
            <label v-for="group in projectGroups" :key="group.id" class="project-group-option">
              <input v-model="importGroupIds" type="checkbox" :value="group.id" />
              <span>{{ group.name }}</span>
              <small>{{ group.projectIds.length }} 个项目</small>
            </label>
            <span v-if="projectGroups.length === 0" class="empty-inline">当前没有可选择的项目组，项目将按独立项目导入。</span>
          </div>
          <div class="scan-preview">
            <span class="chip chip-green">.claude</span>
            <span class="chip chip-green">.codex</span>
            <span class="chip chip-green">.codex/config.toml</span>
            <span class="chip chip-green">.opencode</span>
            <span class="chip chip-orange">.agents</span>
          </div>
          <div v-if="importBusy" class="knowledge-operation-status import-progress-status" role="status" aria-live="polite">
            <span class="chip chip-running">
              <span class="knowledge-running-dot" aria-hidden="true"></span>
              running
            </span>
            <div class="knowledge-operation-copy">
              <strong>{{ importProgress.stage || "正在处理项目" }}</strong>
              <small>导入进度 {{ importProgress.percent }}%</small>
            </div>
            <div
              class="knowledge-progress-track"
              role="progressbar"
              :aria-valuemin="0"
              :aria-valuemax="100"
              :aria-valuenow="importProgress.indeterminate ? undefined : importProgress.percent"
              :aria-label="importProgress.stage || 'Project import progress'"
            >
              <span
                :class="{ 'knowledge-progress-indeterminate': importProgress.indeterminate }"
                :style="importProgress.indeterminate ? undefined : { width: `${importProgress.percent}%` }"
              ></span>
            </div>
          </div>
          <div v-if="importError" class="notice danger">{{ importError }}</div>
        </div>
        <div class="modal-footer"><button class="btn-secondary" type="button" :disabled="importBusy" @click="showImportModal = false">取消</button><button class="btn-primary" type="button" :disabled="importBusy || !importForm.path.trim()" @click="importProjectAction">{{ importBusy ? '正在同步配置...' : '导入并初始化' }}</button></div>
      </section>
    </div>

    <div v-if="showDirectoryBrowser" class="modal-backdrop directory-picker-backdrop" @click.self="closeDirectoryBrowser">
      <section class="modal directory-picker-modal">
        <div class="modal-header">
          <div>
            <div class="panel-title">选择项目目录</div>
            <div class="drawer-subtitle mono">{{ directoryBrowser?.path || '选择一个目录入口' }}</div>
          </div>
          <button class="icon-btn" type="button" @click="closeDirectoryBrowser">×</button>
        </div>
        <div class="modal-body directory-picker-body">
          <div class="directory-browser">
            <form class="explorer-address-bar" @submit.prevent="submitDirectoryAddress">
              <button class="btn-secondary" type="button" @click="browseDirectory(directoryBrowser?.parent)" :disabled="directoryBrowserLoading || !directoryBrowser?.parent">上一级</button>
              <input v-model="directoryAddress" class="field-input mono" placeholder="输入或粘贴目录路径，例如 D:\workspace\src" />
              <button class="btn-secondary" type="submit" :disabled="directoryBrowserLoading">转到</button>
              <button class="btn-secondary" type="button" @click="browseDirectory(directoryBrowser?.path)" :disabled="directoryBrowserLoading">刷新</button>
            </form>

            <div v-if="directoryBrowserError" class="notice danger">{{ directoryBrowserError }}</div>
            <div class="explorer-layout">
              <aside class="explorer-sidebar">
                <div class="explorer-sidebar-title">快速访问</div>
                <button
                  v-for="shortcut in directoryBrowser?.shortcuts || []"
                  :key="`shortcut-${shortcut.path}`"
                  class="explorer-nav-item"
                  type="button"
                  @click="browseDirectoryEntry(shortcut)"
                >
                  <span>★</span><span>{{ shortcut.name }}</span>
                </button>
                <div class="explorer-sidebar-title">此电脑</div>
                <button
                  v-for="root in directoryBrowser?.roots || []"
                  :key="`root-${root.path}`"
                  class="explorer-nav-item"
                  type="button"
                  @click="browseDirectoryEntry(root)"
                >
                  <span>▣</span><span>{{ root.name }}</span>
                </button>
              </aside>

              <section class="explorer-main">
                <div class="explorer-main-head">
                  <div>
                    <div class="section-title">文件夹</div>
                    <div class="form-hint">单击选中，双击进入；选中项目根目录后点击“选择此文件夹”。</div>
                  </div>
                  <span class="chip chip-purple">{{ directoryBrowser?.entries.length || 0 }} folders</span>
                </div>
                <div v-if="directoryBrowserLoading" class="empty-state compact">正在读取目录...</div>
                <div v-else class="directory-list explorer-directory-list">
                  <button
                    v-if="directoryBrowser?.parent"
                    class="directory-row"
                    type="button"
                    @click="selectDirectory(directoryBrowser.parent)"
                    @dblclick="browseDirectory(directoryBrowser.parent)"
                  >
                    <span class="directory-icon">↟</span>
                    <span class="directory-name">上一级</span>
                    <span class="directory-path mono">{{ directoryBrowser.parent }}</span>
                  </button>
                  <button
                    v-for="entry in directoryBrowser?.entries || []"
                    :key="entry.path"
                    class="directory-row"
                    :class="{ selected: selectedDirectoryPath === entry.path }"
                    type="button"
                    @click="selectDirectory(entry.path)"
                    @dblclick="browseDirectory(entry.path)"
                  >
                    <span class="directory-icon">📁</span>
                    <span class="directory-name">{{ entry.name }}</span>
                    <span class="directory-path mono">{{ entry.path }}</span>
                  </button>
                  <div v-if="directoryBrowser && directoryBrowser.entries.length === 0" class="form-hint">当前目录没有可继续进入的子目录。</div>
                </div>
              </section>
            </div>

            <div class="explorer-selected">
              <span>已选文件夹</span>
              <strong class="explorer-selected-path mono">{{ selectedDirectoryPath || directoryBrowser?.path || "尚未选择" }}</strong>
              <button class="btn-secondary" type="button" @click="openSelectedDirectory" :disabled="!selectedDirectoryPath || directoryBrowserLoading">打开</button>
            </div>
          </div>
        </div>
        <div class="modal-footer">
          <button class="btn-secondary" type="button" @click="closeDirectoryBrowser">取消</button>
          <button class="btn-primary" type="button" @click="useBrowsedDirectory" :disabled="!(selectedDirectoryPath || directoryBrowser?.path)">选择此文件夹</button>
        </div>
      </section>
    </div>

    <div v-if="showCreateCopyModal" class="modal-backdrop" @click.self="showCreateCopyModal = false">
      <section class="modal workbench-modal">
        <div class="modal-header">
          <div>
            <div class="panel-title">新建项目专属 {{ kindLabel(createCopyForm.kind) }}</div>
            <div class="drawer-subtitle">直接写入当前项目目录并登记为项目专属配置，后续模板同步不会覆盖。</div>
          </div>
          <button class="icon-btn" type="button" @click="showCreateCopyModal = false">×</button>
        </div>
        <div class="modal-body">
          <div class="workbench-form-grid">
            <label class="field-label">
              名称
              <input v-model="createCopyForm.name" class="field-input" placeholder="例如 rtc-protocol-rules" />
            </label>
            <label class="field-label">
              文件名标识 (slug，可选)
              <input v-model="createCopyForm.slug" class="field-input mono" placeholder="留空则按名称自动生成" />
            </label>
          </div>
          <label class="field-label">
            简要说明
            <input v-model="createCopyForm.summary" class="field-input" placeholder="一句话说明该配置的适用范围和职责" />
          </label>
          <div v-if="createCopyForm.kind !== 'rule'" class="workbench-targets-row">
            <span class="field-label">投影目标客户端</span>
            <div class="project-group-options">
              <label class="project-group-option"><input v-model="createCopyForm.targets" type="checkbox" value="claude" /><span>Claude Code</span></label>
              <label class="project-group-option"><input v-model="createCopyForm.targets" type="checkbox" value="codex" /><span>Codex (.agents / .codex)</span></label>
              <label class="project-group-option"><input v-model="createCopyForm.targets" type="checkbox" value="opencode" /><span>OpenCode</span></label>
            </div>
          </div>
          <div class="workbench-editor-head">
            <span class="field-label">配置正文 (Markdown)</span>
            <button class="link-btn" type="button" @click="refreshCreateCopySkeleton">按名称重置骨架</button>
          </div>
          <textarea v-model="createCopyForm.content" class="field-textarea workbench-code-editor mono" rows="12"></textarea>
          <template v-if="createCopyForm.kind === 'agent' && createCopyForm.targets.includes('codex')">
            <label class="field-label">
              Codex TOML 投影 (.codex/agents/*.toml)
              <textarea v-model="createCopyForm.codexContent" class="field-textarea workbench-code-editor mono" rows="4"></textarea>
            </label>
          </template>
          <div v-if="createCopyError" class="notice danger">{{ createCopyError }}</div>
        </div>
        <div class="modal-footer">
          <button class="btn-secondary" type="button" :disabled="createCopyBusy" @click="showCreateCopyModal = false">取消</button>
          <button class="btn-primary" type="button" :disabled="createCopyBusy || (!createCopyForm.name.trim() && !createCopyForm.slug.trim())" @click="submitCreateProjectCopy">{{ createCopyBusy ? "创建中..." : "创建并写入项目" }}</button>
        </div>
      </section>
    </div>

    <div v-if="showAddFromTemplateModal" class="modal-backdrop" @click.self="showAddFromTemplateModal = false">
      <section class="modal workbench-modal">
        <div class="modal-header">
          <div>
            <div class="panel-title">从模板库添加 {{ kindLabel(currentProjectResourceKind) }}</div>
            <div class="drawer-subtitle">按需为 {{ currentProject?.name }} 挂载单个 Nexus 模板，无需全量覆盖其他配置。</div>
          </div>
          <button class="icon-btn" type="button" @click="showAddFromTemplateModal = false">×</button>
        </div>
        <div class="modal-body">
          <input v-model="addTemplateSearch" class="field-input" type="search" placeholder="搜索模板名称或描述..." />
          <div v-if="addTemplateError" class="notice danger">{{ addTemplateError }}</div>
          <div v-if="availableTemplatesForCurrentKind.length === 0" class="empty-inline">当前模板库中没有可添加的 {{ kindLabel(currentProjectResourceKind) }} 模板。</div>
          <div v-else class="workbench-template-picker">
            <article v-for="entry in availableTemplatesForCurrentKind" :key="entry.item.id" class="workbench-template-row">
              <div class="workbench-template-info">
                <div class="workbench-template-title">
                  <strong>{{ entry.item.name }}</strong>
                  <span class="chip chip-gray mono">{{ entry.item.id }}</span>
                  <span v-if="entry.installed" class="chip chip-green">已在项目中</span>
                </div>
                <p class="muted">{{ entry.item.summary }}</p>
              </div>
              <button
                class="btn-secondary"
                type="button"
                :disabled="entry.installed || addTemplateBusyId === entry.item.id"
                @click="addTemplateToCurrentProject(entry.item)"
              >{{ entry.installed ? "已添加" : (addTemplateBusyId === entry.item.id ? "添加中..." : "添加到项目") }}</button>
            </article>
          </div>
        </div>
        <div class="modal-footer">
          <button class="btn-secondary" type="button" @click="showAddFromTemplateModal = false">关闭</button>
        </div>
      </section>
    </div>

    <div v-if="showBatchDeleteModal" class="modal-backdrop" @click.self="showBatchDeleteModal = false">
      <section class="modal workbench-modal">
        <div class="modal-header">
          <div>
            <div class="panel-title">确认批量清理配置</div>
            <div class="drawer-subtitle">将删除以下 {{ selectedBatchCopies.length }} 项配置在全部客户端目录下的对应文件（共 {{ selectedBatchDeletePaths.length }} 个文件）。</div>
          </div>
          <button class="icon-btn" type="button" @click="showBatchDeleteModal = false">×</button>
        </div>
        <div class="modal-body">
          <div v-if="batchDeleteError" class="notice danger">{{ batchDeleteError }}</div>
          <div class="workbench-batch-preview-section">
            <div class="section-title">待清理配置项 ({{ selectedBatchCopies.length }})</div>
            <div class="workbench-chip-wrap">
              <span v-for="copy in selectedBatchCopies" :key="copy.id" class="chip" :class="`chip-${copyBadgeInfo(copy).tone}`">
                {{ copy.name }} · {{ ownershipLabel(effectiveOwnership(copy)) }}
              </span>
            </div>
          </div>
          <div class="workbench-batch-preview-section">
            <div class="section-title">受影响的磁盘文件路径 ({{ selectedBatchDeletePaths.length }})</div>
            <pre class="code-block workbench-paths-preview">{{ selectedBatchDeletePaths.join("\n") }}</pre>
          </div>
        </div>
        <div class="modal-footer">
          <button class="btn-secondary" type="button" :disabled="batchDeleteBusy" @click="showBatchDeleteModal = false">取消</button>
          <button class="btn-secondary danger" type="button" :disabled="batchDeleteBusy || selectedBatchCopies.length === 0" @click="confirmBatchDelete">{{ batchDeleteBusy ? "正在清理..." : `确认删除 ${selectedBatchCopies.length} 项` }}</button>
        </div>
      </section>
    </div>

    <div v-if="drawerMode" class="drawer-backdrop" @click.self="closeDrawer">
      <aside class="drawer">
        <template v-if="drawerMode === 'template' && selectedTemplate">
          <div class="drawer-header">
            <div><div class="drawer-title">{{ selectedTemplate.name }}</div><div class="drawer-subtitle">{{ kindLabel(selectedTemplate.kind) }} Template / {{ selectedTemplate.id }}</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="template-sync-direction-switch" role="tablist" aria-label="模板详情标签">
            <button class="btn-secondary" :class="{ 'is-selected': templateDrawerTab === 'editor' }" type="button" @click="templateDrawerTab = 'editor'">模板编辑</button>
            <button class="btn-secondary" :class="{ 'is-selected': templateDrawerTab === 'fleet' }" type="button" @click="templateDrawerTab = 'fleet'">跨项目应用 ({{ selectedTemplateFleet.filter((f) => f.status !== 'not_installed').length }}/{{ selectedTemplateFleet.length }})</button>
          </div>
          <div v-if="templateDrawerTab === 'editor'" class="drawer-body template-drawer-body">
            <label class="field-label">Name<input v-model="templateForm.name" class="field-input" :readonly="templateDrawerReadOnly" /></label>
            <label class="field-label">Summary<textarea v-model="templateForm.summary" class="field-textarea template-summary-textarea" :readonly="templateDrawerReadOnly"></textarea></label>
            <div class="detail-list template-detail-list">
              <div><span>slug</span><strong>{{ selectedTemplate.slug }}</strong></div>
              <div><span>version</span><strong>v{{ selectedTemplate.version }}</strong></div>
              <div><span>entry</span><strong>{{ selectedTemplate.entry || '-' }}</strong></div>
              <div><span>used by</span><strong>{{ templateUsageCount(selectedTemplate.id) }} projects</strong></div>
              <div v-if="selectedTemplate.modelTier"><span>model tier</span><strong>{{ selectedTemplate.modelTier }}</strong></div>
              <div v-if="selectedTemplate.relatedRules?.length"><span>related rules</span><strong>{{ selectedTemplate.relatedRules.join(', ') }}</strong></div>
              <div v-if="selectedTemplate.relatedSkills?.length"><span>related skills</span><strong>{{ selectedTemplate.relatedSkills.join(', ') }}</strong></div>
              <div v-if="selectedTemplate.applicableAgents?.length"><span>applicable agents</span><strong>{{ selectedTemplate.applicableAgents.join(', ') }}</strong></div>
              <div v-if="selectedTemplate.tools?.length"><span>tools</span><strong>{{ selectedTemplate.tools.join(', ') }}</strong></div>
              <div v-if="selectedTemplate.mcp?.length"><span>MCP</span><strong>{{ selectedTemplate.mcp.join(', ') }}</strong></div>
              <div v-if="selectedTemplate.claudeSource"><span>Claude source</span><strong>{{ selectedTemplate.claudeSource }}</strong></div>
            </div>
            <label class="field-label">
              模板正文（保存后直接写回 templates/ 磁盘文件）
              <textarea v-model="templateForm.content" class="field-textarea workbench-code-editor mono" rows="14"></textarea>
            </label>
            <label v-if="selectedTemplate.kind === 'agent' || selectedTemplate.codexProjection" class="field-label">
              Codex TOML 投影
              <textarea v-model="templateForm.codexProjection" class="field-textarea workbench-code-editor mono" rows="6"></textarea>
            </label>
            <pre v-if="selectedTemplate.sourcePaths?.length" class="code-block drawer-preview-block compact">{{ selectedTemplate.sourcePaths.join('\n') }}</pre>
          </div>
          <div v-else class="drawer-body template-sync-preview-body">
            <div class="notice">
              查看所有已导入项目对模板 <strong>{{ selectedTemplate.name }}</strong> 的应用状态，勾选需要更新或安装的项目后即可批量推送。
            </div>
            <div class="workbench-preset-bar">
              <button class="btn-secondary" type="button" @click="selectFleetPreset('updatable')">全选可更新</button>
              <button class="btn-secondary" type="button" @click="selectFleetPreset('missing')">全选未安装</button>
              <button class="btn-secondary" type="button" @click="selectFleetPreset('all')">全选未同步</button>
              <button class="btn-secondary" type="button" @click="selectFleetPreset('clear')">清空</button>
            </div>
            <div v-if="fleetPushResults.length > 0" class="notice success">
              最近推送：成功 {{ fleetPushResults.filter((r) => !r.error).length }} 项，失败 {{ fleetPushResults.filter((r) => Boolean(r.error)).length }} 项。
            </div>
            <div v-if="selectedTemplateFleet.length === 0" class="empty-inline">当前没有已导入项目。</div>
            <div v-else class="template-sync-file-list">
              <label v-for="entry in selectedTemplateFleet" :key="entry.projectId" class="template-sync-file workbench-check-row">
                <input
                  type="checkbox"
                  :checked="selectedFleetProjectIds.includes(entry.projectId)"
                  @change="toggleFleetProjectSelection(entry.projectId)"
                />
                <div class="workbench-check-body">
                  <div class="template-sync-file-head">
                    <strong>{{ entry.projectName }}</strong>
                    <span class="chip" :class="`chip-${statusTone(entry.status)}`">{{ entry.status === 'not_installed' ? '未安装' : entry.status }}</span>
                  </div>
                  <small class="dim mono">{{ entry.projectType }}{{ entry.copyPath ? ` · ${entry.copyPath}` : '' }}</small>
                </div>
              </label>
            </div>
          </div>
          <div class="drawer-footer">
            <template v-if="templateDrawerTab === 'editor'">
              <button class="btn-secondary danger" type="button" @click="deleteSelectedTemplate">删除模板</button>
              <button class="btn-primary" type="button" @click="saveTemplateDrawer">保存并落盘</button>
            </template>
            <template v-else>
              <button class="btn-secondary" type="button" @click="closeDrawer">关闭</button>
              <button class="btn-primary" type="button" :disabled="fleetPushBusy || selectedFleetProjectIds.length === 0" @click="pushSelectedTemplateToFleet">{{ fleetPushBusy ? "推送中..." : `推送到所选项目 (${selectedFleetProjectIds.length})` }}</button>
            </template>
          </div>
        </template>

        <template v-else-if="drawerMode === 'project-copy' && selectedProjectCopy">
          <div class="drawer-header">
            <div>
              <div class="drawer-title">{{ selectedProjectCopy.name }}</div>
              <div class="drawer-subtitle">{{ selectedProjectCopy.kind }} · {{ currentProject?.name }} · {{ ownershipLabel(selectedCopyOwnership) }}</div>
            </div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="template-sync-direction-switch" role="tablist" aria-label="配置详情视图">
            <button class="btn-secondary" :class="{ 'is-selected': copyDrawerTab === 'content' }" type="button" @click="copyDrawerTab = 'content'">内容 / 编辑</button>
            <button
              v-if="selectedProjectCopy.unifiedDiff"
              class="btn-secondary"
              :class="{ 'is-selected': copyDrawerTab === 'diff' }"
              type="button"
              @click="copyDrawerTab = 'diff'"
            >差异对比 (Diff)</button>
            <button class="btn-secondary" :class="{ 'is-selected': copyDrawerTab === 'files' }" type="button" @click="copyDrawerTab = 'files'">文件与元数据 ({{ selectedProjectCopy.projections?.length || 1 }})</button>
          </div>
          <div class="drawer-body project-copy-drawer-body">
            <div v-if="copyActionError" class="notice danger">{{ copyActionError }}</div>

            <div v-if="selectedCopyOwnership === 'retired_template'" class="notice danger">
              <strong>已退役旧模板：</strong>{{ selectedProjectCopy.retiredReason || "当前 Nexus 模板库已移除该条目。可以直接彻底清理，或收编为项目专属配置以保留。" }}
            </div>

            <div v-if="selectedProjectCopy.projections?.length" class="workbench-projections-bar">
              <span class="muted">客户端投影</span>
              <div class="workbench-chip-wrap">
                <span
                  v-for="proj in selectedProjectCopy.projections"
                  :key="proj.path"
                  class="chip"
                  :class="proj.status === 'drifted' ? 'chip-orange' : 'chip-teal'"
                  :title="proj.path"
                >{{ clientDisplayLabel(proj.client) }} · {{ proj.status === 'drifted' ? '漂移' : '一致' }}</span>
              </div>
              <button
                v-if="copyHasDriftedProjection(selectedProjectCopy)"
                class="btn-secondary"
                type="button"
                :disabled="copyActionBusy"
                @click="alignSelectedProjectCopyProjections"
              >对齐多端投影</button>
            </div>

            <div v-if="selectedProjectCopy.issues?.length" class="workbench-linter-box">
              <div class="workbench-linter-head">Harness 静态体检 ({{ selectedProjectCopy.issues.length }})</div>
              <ul class="workbench-linter-list">
                <li v-for="(issue, idx) in selectedProjectCopy.issues" :key="`${issue.code}-${idx}`" :class="issue.severity">
                  <span class="chip" :class="issue.severity === 'error' ? 'chip-red' : 'chip-orange'">{{ issue.code }}</span>
                  <span>{{ issue.message }}</span>
                </li>
              </ul>
            </div>

            <div v-if="showPromotePanel" class="workbench-promote-card">
              <div class="section-title">升格发布为 Nexus 公共模板</div>
              <p class="muted">将当前项目配置写入 Nexus 的 <code>templates/</code> 目录，并加入模板库供其他项目复用。</p>
              <div class="workbench-form-grid">
                <label class="field-label">模板名称<input v-model="promoteForm.name" class="field-input" /></label>
                <label class="field-label">模板标识 (slug)<input v-model="promoteForm.slug" class="field-input mono" /></label>
              </div>
              <label class="field-label">模板摘要<input v-model="promoteForm.summary" class="field-input" /></label>
              <label class="project-group-option"><input v-model="promoteForm.overwrite" type="checkbox" /><span>若 templates/ 下已存在同名模板文件则允许覆盖</span></label>
              <div class="workbench-health-actions">
                <button class="btn-secondary" type="button" :disabled="copyActionBusy" @click="showPromotePanel = false">取消</button>
                <button class="btn-primary" type="button" :disabled="copyActionBusy" @click="promoteSelectedProjectCopy">{{ copyActionBusy ? "发布中..." : "确认发布到模板库" }}</button>
              </div>
            </div>

            <template v-if="copyDrawerTab === 'content'">
              <div class="workbench-editor-head">
                <span class="mono dim">{{ selectedProjectCopy.path }}</span>
                <button v-if="!copyEditing" class="btn-secondary" type="button" @click="copyEditing = true">在线编辑</button>
                <button v-else class="btn-secondary" type="button" @click="copyEditing = false; copyEditorContent = selectedProjectCopy.content || ''">取消编辑</button>
              </div>
              <template v-if="copyEditing">
                <textarea v-model="copyEditorContent" class="field-textarea workbench-code-editor mono" rows="16"></textarea>
                <label v-if="selectedProjectCopy.kind === 'skill' && (selectedProjectCopy.projections?.length ?? 0) > 1" class="project-group-option">
                  <input v-model="copyEditorSyncProjections" type="checkbox" />
                  <span>保存时同步更新该 Skill 的全部客户端投影文件</span>
                </label>
                <label
                  v-if="selectedProjectCopy.kind === 'agent' && (selectedProjectCopy.projections ?? []).some((p) => p.client === 'codex' && p.path.toLowerCase().endsWith('.toml'))"
                  class="field-label"
                >
                  Codex TOML 投影
                  <textarea v-model="copyEditorCodexContent" class="field-textarea workbench-code-editor mono" rows="6"></textarea>
                </label>
              </template>
              <pre v-else class="code-block drawer-preview-block">{{ selectedProjectCopy.content || selectedProjectCopy.diff || 'No project content loaded.' }}</pre>
            </template>

            <template v-else-if="copyDrawerTab === 'diff'">
              <div class="workbench-diff-viewer" role="region" aria-label="Unified Diff">
                <div
                  v-for="(line, idx) in selectedCopyDiffLines"
                  :key="idx"
                  class="diff-line"
                  :class="`diff-${line.kind}`"
                >{{ line.text || " " }}</div>
                <div v-if="selectedCopyDiffLines.length === 0" class="empty-inline">与模板内容一致，无差异。</div>
              </div>
            </template>

            <template v-else>
              <div class="detail-list compact-detail-list">
                <div><span>ownership</span><strong>{{ ownershipLabel(selectedCopyOwnership) }}</strong></div>
                <div><span>status</span><strong>{{ copyBadgeInfo(selectedProjectCopy).label }} ({{ selectedProjectCopy.status }})</strong></div>
                <div><span>path</span><strong class="mono">{{ selectedProjectCopy.path }}</strong></div>
                <div><span>origin.templateId</span><strong>{{ selectedProjectCopy.origin?.templateId || 'project-only' }}</strong></div>
                <div><span>origin.baseVersion</span><strong>{{ selectedProjectCopy.origin?.baseVersion || '-' }}</strong></div>
                <div><span>origin.baseHash</span><strong class="mono">{{ selectedProjectCopy.origin?.baseHash || '-' }}</strong></div>
                <div><span>localVersion</span><strong>{{ selectedProjectCopy.localVersion }}</strong></div>
                <div><span>syncMode</span><strong>{{ selectedProjectCopy.syncMode }}</strong></div>
              </div>
              <pre v-if="selectedProjectCopy.sourcePaths?.length" class="code-block drawer-preview-block compact">{{ selectedProjectCopy.sourcePaths.join('\n') }}</pre>
            </template>
          </div>
          <div class="drawer-footer workbench-drawer-footer">
            <template v-if="copyEditing">
              <button class="btn-secondary" type="button" :disabled="copyActionBusy" @click="copyEditing = false">取消</button>
              <button class="btn-primary" type="button" :disabled="copyActionBusy" @click="saveProjectCopyEdits">{{ copyActionBusy ? "保存中..." : "保存修改到磁盘" }}</button>
            </template>
            <template v-else-if="selectedCopyOwnership === 'retired_template'">
              <button class="btn-secondary" type="button" :disabled="copyActionBusy" @click="adoptSelectedProjectCopy">收编为项目专属</button>
              <button class="btn-secondary danger" type="button" :disabled="copyActionBusy" @click="deleteSelectedProjectCopy">彻底清理文件</button>
            </template>
            <template v-else-if="selectedCopyOwnership === 'untracked'">
              <button class="btn-secondary danger" type="button" :disabled="copyActionBusy" @click="deleteSelectedProjectCopy">删除文件</button>
              <button class="btn-primary" type="button" :disabled="copyActionBusy" @click="adoptSelectedProjectCopy">收编为项目专属</button>
            </template>
            <template v-else-if="selectedCopyOwnership === 'project_owned'">
              <button class="btn-secondary danger" type="button" :disabled="copyActionBusy" @click="deleteSelectedProjectCopy">删除</button>
              <button class="btn-secondary" type="button" :disabled="copyActionBusy" @click="showPromotePanel = !showPromotePanel">升格为 Nexus 模板</button>
              <button class="btn-primary" type="button" :disabled="copyActionBusy" @click="copyDrawerTab = 'content'; copyEditing = true">编辑配置</button>
            </template>
            <template v-else>
              <button class="btn-secondary danger" type="button" :disabled="copyActionBusy" @click="deleteSelectedProjectCopy">移除</button>
              <button class="btn-secondary" type="button" :disabled="copyActionBusy" @click="detachSelectedProjectCopy">解除关联</button>
              <button v-if="selectedProjectCopy.status !== 'synced'" class="btn-primary" type="button" :disabled="copyActionBusy" @click="syncSelectedProjectCopy">同步模板</button>
              <button v-else class="btn-secondary" type="button" :disabled="copyActionBusy" @click="copyDrawerTab = 'content'; copyEditing = true">编辑副本</button>
            </template>
          </div>
        </template>

        <template v-else-if="drawerMode === 'sync-preview'">
          <div class="drawer-header">
            <div><div class="drawer-title">同步预览</div><div class="drawer-subtitle">{{ currentProject?.name }} / Template Library -> Project Config Set</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="drawer-body">
            <div v-for="copy in syncPreview" :key="copy.id" class="sync-preview-item">
              <div class="sync-preview-head">
                <strong>{{ copy.kind }} / {{ copy.name }}</strong>
                <span class="chip" :class="`chip-${statusTone(copy.status)}`">{{ copy.status }}</span>
              </div>
              <div class="detail-list">
                <div><span>origin.templateId</span><strong>{{ copy.origin?.templateId || 'project-only' }}</strong></div>
                <div><span>baseVersion</span><strong>{{ copy.origin?.baseVersion || '-' }}</strong></div>
                <div><span>baseHash</span><strong>{{ copy.origin?.baseHash || '-' }}</strong></div>
                <div><span>localVersion</span><strong>{{ copy.localVersion }}</strong></div>
                <div><span>syncMode</span><strong>{{ copy.syncMode }}</strong></div>
              </div>
              <pre class="code-block">{{ copy.diff }}</pre>
            </div>
          </div>
          <div class="drawer-footer"><button class="btn-primary" type="button" @click="showToast('同步预览不会自动覆盖项目副本。')">确认预览</button></div>
        </template>

        <template v-else-if="drawerMode === 'template-sync-preview' && projectTemplateSyncPreview">
          <div class="drawer-header">
            <div><div class="drawer-title">全量模板同步预览</div><div class="drawer-subtitle">{{ projectTemplateSyncPreview.projectName }} / Nexus Template Library → Project</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="template-sync-direction-switch" role="tablist" aria-label="模板同步方向">
            <button class="btn-secondary is-selected" type="button" role="tab" aria-selected="true">Nexus → 项目</button>
            <button class="btn-secondary" type="button" role="tab" aria-selected="false" :disabled="projectTemplateSyncing" @click="openProjectTemplateReverseSyncPreview">项目 → Nexus</button>
          </div>
          <div class="drawer-body template-sync-preview-body">
            <div class="notice">
              只删除与旧版 Nexus 模板内容完全一致的文件。项目自有文件和已修改的旧模板会保留；应用前会再次核对预览期间的文件变化。
              <div class="template-sync-version">清单格式 v{{ projectTemplateSyncPreview.manifestSchemaVersion }} · Nexus 修订 {{ projectTemplateSyncPreview.templateRevision.slice(7, 19) }}</div>
              <div class="template-sync-version">上次同步：{{ projectTemplateSyncPreview.lastSyncedAt || '尚未同步' }}</div>
            </div>
            <div v-if="projectTemplateSyncError" class="error-text" role="alert">{{ projectTemplateSyncError }}</div>
            <div class="template-sync-summary">
              <div class="sync-summary-card"><div class="sync-summary-head">新增</div><div class="sync-summary-count">{{ projectTemplateSyncPreview.created }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">更新</div><div class="sync-summary-count">{{ projectTemplateSyncPreview.updated }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">删除旧模板</div><div class="sync-summary-count">{{ projectTemplateSyncPreview.deleted }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">一致</div><div class="sync-summary-count">{{ projectTemplateSyncPreview.unchanged }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">保留</div><div class="sync-summary-count">{{ projectTemplateSyncPreview.preserved }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">跳过</div><div class="sync-summary-count">{{ projectTemplateSyncPreview.skipped }}</div></div>
            </div>
            <div class="workbench-preset-bar">
              <button class="btn-secondary" type="button" @click="selectSyncPreset('safe')">全选安全变更</button>
              <button class="btn-secondary" type="button" @click="selectSyncPreset('delete_only')">仅选删除旧模板</button>
              <button class="btn-secondary" type="button" @click="selectSyncPreset('updates_only')">仅选新增/更新</button>
              <button class="btn-secondary" type="button" @click="selectSyncPreset('clear')">清空勾选</button>
              <span class="muted">已勾选 {{ selectedSyncPaths.length }} 项</span>
            </div>
            <div v-if="projectTemplateSyncPreview.files.length === 0" class="empty-inline">当前没有模板文件需要处理。</div>
            <div v-else class="template-sync-file-list">
              <article v-for="file in projectTemplateSyncPreview.files" :key="`${file.action}:${file.path}`" class="template-sync-file">
                <div class="template-sync-file-head">
                  <label class="workbench-sync-check">
                    <input
                      v-if="isSyncFileSelectable(file)"
                      type="checkbox"
                      :checked="selectedSyncPaths.includes(file.path)"
                      @change="toggleSyncPathSelection(file.path)"
                    />
                    <strong class="mono template-sync-file-path">{{ file.path }}</strong>
                  </label>
                  <div class="workbench-sync-row-badges">
                    <button
                      v-if="file.unifiedDiff"
                      class="link-btn"
                      type="button"
                      @click="toggleSyncDiffExpand(file.path)"
                    >{{ expandedSyncDiffPaths.includes(file.path) ? "收起 Diff" : "展开 Diff" }}</button>
                    <span class="chip" :class="`chip-${templateSyncActionTone(file.action)}`">{{ templateSyncActionLabel(file.action) }}</span>
                  </div>
                </div>
                <p>{{ file.reason }}</p>
                <div v-if="file.unifiedDiff && expandedSyncDiffPaths.includes(file.path)" class="workbench-diff-viewer compact">
                  <div
                    v-for="(line, idx) in parseUnifiedDiffLines(file.unifiedDiff)"
                    :key="idx"
                    class="diff-line"
                    :class="`diff-${line.kind}`"
                  >{{ line.text || " " }}</div>
                </div>
                <small v-if="file.targetHash || file.templateHash" class="dim mono">
                  <span v-if="file.targetHash">project {{ file.targetHash.slice(0, 12) }}</span>
                  <span v-if="file.targetHash && file.templateHash"> · </span>
                  <span v-if="file.templateHash">Nexus {{ file.templateHash.slice(0, 12) }}</span>
                </small>
              </article>
            </div>
          </div>
          <div class="drawer-footer">
            <button class="btn-secondary" type="button" :disabled="projectTemplateSyncing" @click="closeDrawer">取消</button>
            <button class="btn-secondary" type="button" :disabled="projectTemplateSyncing" @click="openProjectTemplateSyncPreview">刷新预览</button>
            <button class="btn-primary" type="button" :disabled="projectTemplateSyncing" @click="applyCurrentProjectTemplateSync">{{ projectTemplateSyncing ? "正在应用..." : (selectedSyncPaths.length > 0 ? `应用所选 ${selectedSyncPaths.length} 项` : "确认应用预览") }}</button>
          </div>
        </template>

        <template v-else-if="drawerMode === 'template-reverse-preview' && projectTemplateReverseSyncPreview">
          <div class="drawer-header">
            <div><div class="drawer-title">提交项目改进到 Nexus</div><div class="drawer-subtitle">{{ projectTemplateReverseSyncPreview.projectName }} / Project → Nexus Template Library</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="template-sync-direction-switch" role="tablist" aria-label="模板同步方向">
            <button class="btn-secondary" type="button" role="tab" aria-selected="false" :disabled="projectTemplateSyncing" @click="openProjectTemplateSyncPreview">Nexus → 项目</button>
            <button class="btn-secondary is-selected" type="button" role="tab" aria-selected="true">项目 → Nexus</button>
          </div>
          <div class="drawer-body template-sync-preview-body">
            <div class="notice">
              只检查已纳入 Nexus 管理清单的文件。项目新增配置不会提交；如果项目与 Nexus 都改过同一文件，会标记冲突并跳过，不会互相覆盖。
              <div class="template-sync-version">清单格式 v{{ projectTemplateReverseSyncPreview.manifestSchemaVersion }} · Nexus 修订 {{ projectTemplateReverseSyncPreview.templateRevision.slice(7, 19) }}</div>
              <div class="template-sync-version">上次同步：{{ projectTemplateReverseSyncPreview.lastSyncedAt || '尚未同步' }}</div>
            </div>
            <div v-if="projectTemplateReverseSyncError" class="error-text" role="alert">{{ projectTemplateReverseSyncError }}</div>
            <div class="template-sync-summary">
              <div class="sync-summary-card"><div class="sync-summary-head">可提交</div><div class="sync-summary-count">{{ projectTemplateReverseSyncPreview.promoted }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">冲突</div><div class="sync-summary-count">{{ projectTemplateReverseSyncPreview.conflicts }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">无需提交</div><div class="sync-summary-count">{{ projectTemplateReverseSyncPreview.unchanged }}</div></div>
              <div class="sync-summary-card"><div class="sync-summary-head">跳过</div><div class="sync-summary-count">{{ projectTemplateReverseSyncPreview.skipped }}</div></div>
            </div>
            <div v-if="projectTemplateReverseSyncPreview.files.length === 0" class="empty-inline">尚无已同步的 Nexus 模板文件可反向提交。先执行一次“同步 Nexus 模板”建立管理清单。</div>
            <div v-else class="template-sync-file-list">
              <article v-for="file in projectTemplateReverseSyncPreview.files" :key="`${file.action}:${file.path}`" class="template-sync-file">
                <div class="template-sync-file-head">
                  <strong class="mono template-sync-file-path">{{ file.path }}</strong>
                  <span class="chip" :class="`chip-${templateReverseSyncActionTone(file.action)}`">{{ templateReverseSyncActionLabel(file.action) }}</span>
                </div>
                <p>{{ file.reason }}</p>
                <small v-if="file.baseHash || file.projectHash || file.nexusHash" class="dim mono">
                  <span v-if="file.baseHash">基线 {{ file.baseHash.slice(0, 12) }}</span>
                  <span v-if="file.projectHash"> · 项目 {{ file.projectHash.slice(0, 12) }}</span>
                  <span v-if="file.nexusHash"> · Nexus {{ file.nexusHash.slice(0, 12) }}</span>
                </small>
              </article>
            </div>
          </div>
          <div class="drawer-footer">
            <button class="btn-secondary" type="button" :disabled="projectTemplateSyncing" @click="closeDrawer">取消</button>
            <button class="btn-secondary" type="button" :disabled="projectTemplateSyncing" @click="openProjectTemplateReverseSyncPreview">刷新预览</button>
            <button class="btn-primary" type="button" :disabled="projectTemplateSyncing || projectTemplateReverseSyncPreview.promoted === 0" @click="applyCurrentProjectTemplateReverseSync">{{ projectTemplateSyncing ? "正在提交..." : `提交 ${projectTemplateReverseSyncPreview.promoted} 项到 Nexus` }}</button>
          </div>
        </template>

        <template v-else-if="drawerMode === 'infrastructure' && selectedInfrastructure">
          <div class="drawer-header">
            <div><div class="drawer-title">{{ selectedInfrastructure.name }}</div><div class="drawer-subtitle">System Infrastructure / {{ selectedInfrastructure.kind }}</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">x</button>
          </div>
          <div class="drawer-body">
            <div class="detail-list">
              <div><span>status</span><strong>{{ selectedInfrastructure.status }}</strong></div>
              <div><span>version</span><strong>{{ selectedInfrastructure.version || '-' }}</strong></div>
              <div><span>executable</span><strong>{{ selectedInfrastructure.executablePath || '-' }}</strong></div>
            </div>
            <div class="notice">{{ selectedInfrastructure.description }}</div>
            <div class="detail-list">
              <div><span>GitHub</span><strong>{{ selectedInfrastructure.githubUrl }}</strong></div>
              <div><span>Install</span><strong>{{ selectedInfrastructure.installCommand }}</strong></div>
            </div>
            <div class="panel panel-pad">
              <div class="section-title">Common Commands</div>
              <div class="infra-command-list">
                <code v-for="command in selectedInfrastructure.commonCommands" :key="command">{{ command }}</code>
              </div>
            </div>
            <pre class="code-block">{{ infrastructureFeedback || selectedInfrastructure.output || 'No check output yet.' }}</pre>
          </div>
          <div class="drawer-footer">
            <button class="btn-secondary" type="button" @click="openInfrastructureGitHub">Open GitHub</button>
            <button class="btn-primary" type="button" :disabled="infrastructureBusy" @click="updateSelectedInfrastructure">Update Version</button>
          </div>
        </template>

        <template v-else-if="drawerMode === 'infrastructure-catalog'">
          <div class="drawer-header">
            <div><div class="drawer-title">新增 AI 基建</div><div class="drawer-subtitle">Curated third-party infrastructure</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">x</button>
          </div>
          <div class="drawer-body">
            <div class="panel panel-pad infra-add-panel">
              <div class="section-title">从 GitHub 地址新增</div>
              <label class="field-label" for="infra-github-url">GitHub 地址</label>
              <div class="infra-add-row">
                <input
                  id="infra-github-url"
                  v-model="infraGitHubUrl"
                  class="field-input"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  placeholder="https://github.com/owner/repo"
                  :disabled="infraResolving || infraJobRunning"
                  @keydown.enter.prevent="resolveInfrastructureAddress"
                />
                <button class="btn-secondary" type="button" :disabled="!infraGitHubUrl.trim() || infraResolving || infraJobRunning" @click="resolveInfrastructureAddress">{{ infraResolving ? "解析中..." : "解析" }}</button>
              </div>
              <div v-if="infraResolveError" class="notice danger">{{ infraResolveError }}</div>
              <template v-if="infraResolution">
                <div class="detail-list">
                  <div><span>仓库</span><strong>{{ infraResolution.fullName }}（默认分支 {{ infraResolution.defaultBranch }}）</strong></div>
                  <div v-if="infraResolution.package"><span>包</span><strong>{{ infraResolution.package }}（{{ infraResolution.ecosystem === "pypi" ? "PyPI" : "npm" }}{{ infraResolution.version ? " " + infraResolution.version : "" }}）</strong></div>
                  <div v-if="infraResolution.executable"><span>命令</span><strong>{{ infraResolution.executable }}</strong></div>
                  <div v-if="infraResolution.requires"><span>运行要求</span><strong>{{ infraResolution.requires }}</strong></div>
                  <div v-if="infraResolution.existingId"><span>状态</span><strong>已添加（{{ infraResolution.existingId }}）</strong></div>
                </div>
                <ul class="infra-check-list">
                  <li v-for="check in infraResolution.checks" :key="check.name" :class="check.ok ? 'ok' : 'bad'">
                    <span>{{ check.ok ? "✔" : "✖" }}</span> {{ check.name }}<template v-if="check.detail">：{{ check.detail }}</template>
                  </li>
                </ul>
                <div v-if="infraResolution.installable" class="detail-list">
                  <div><span>固定模板将执行</span><strong class="mono">{{ (infraResolution.installCommand ?? []).join(" ") }}</strong></div>
                </div>
                <div v-else class="notice">{{ infraResolution.reason || "无法用固定模板安装这个仓库。" }}</div>
                <div v-if="infraActionError" class="notice danger">{{ infraActionError }}</div>
                <div v-if="infraLLM && !infraLLM.configured" class="notice">LLM 自主安装不可用：{{ infraLLM.reason || "未配置" }}</div>
                <template v-if="infraInstallResult">
                  <div class="notice" :class="{ danger: infraInstallResult.status !== 'ready' }">
                    {{ infraInstallResult.status === "ready" ? `已添加 ${infraInstallResult.name}，版本 ${infraInstallResult.version || "-"}` : `${infraInstallResult.name} 安装未成功，状态：${infraInstallResult.status}` }}
                  </div>
                  <pre v-if="infraInstallResult.output" class="code-block infra-job-log">{{ infraInstallResult.output }}</pre>
                </template>
              </template>
              <template v-if="infraJob">
                <div class="infra-job-header">
                  <span>LLM 安装 · {{ infraJob.fullName }} · {{ infraJob.model }}</span>
                  <span class="chip" :class="`chip-${infraJob.status === 'succeeded' ? 'green' : infraJob.status === 'running' ? 'purple' : infraJob.status === 'cancelled' ? 'gray' : 'red'}`">{{ infraJob.status }}</span>
                  <button v-if="infraJob.status === 'running'" class="btn-secondary" type="button" @click="cancelAgentInstall">取消</button>
                </div>
                <div v-if="infraJob.error" class="notice danger">{{ infraJob.error }}</div>
                <div v-else-if="infraJob.status === 'succeeded'" class="notice">已验证并登记：{{ infraJob.executable }}。{{ infraJob.summary }}</div>
                <pre class="code-block infra-job-log">{{ infraJob.lines.join("\n") || "等待 LLM 响应..." }}</pre>
                <div v-if="infraJob.logPath" class="asset-template-meta"><span>日志：{{ infraJob.logPath }}</span></div>
              </template>
            </div>
            <details class="infra-candidates">
            <summary>Nexus Agents 维护的候选基建（{{ availableInfrastructureItems.length }}）</summary>
            <div class="notice">这些候选只执行固定命令。要添加其他项目，请使用上方的 GitHub 地址。</div>
            <div class="infra-candidate-list">
              <article
                v-for="candidate in availableInfrastructureItems"
                :key="candidate.id"
                class="asset-card infrastructure-card"
                :class="{ selected: selectedInfrastructure?.id === candidate.id }"
                @click="selectInfrastructureCandidate(candidate)"
              >
                <div class="asset-card-header">
                  <div class="asset-icon asset-icon-process"></div>
                  <div>
                    <div class="asset-title">{{ candidate.name }}</div>
                    <div class="asset-meta">{{ candidate.kind }}</div>
                  </div>
                  <span class="chip" :class="`chip-${statusTone(candidate.status)}`">{{ candidate.status }}</span>
                </div>
                <div class="asset-card-body">
                  <div class="asset-desc">{{ candidate.summary }}</div>
                  <div class="asset-template-meta">
                    <span>{{ candidate.githubUrl.replace('https://github.com/', 'github.com/') }}</span>
                  </div>
                  <div class="asset-template-meta mono">
                    <span>{{ candidate.installCommand }}</span>
                  </div>
                </div>
                <div class="asset-card-footer">
                  <div class="asset-chip-row">
                    <span class="chip">{{ candidate.source }}</span>
                  </div>
                  <div class="asset-actions">
                    <button class="link-btn" type="button" @click.stop="selectInfrastructureCandidate(candidate)">查看</button>
                  </div>
                </div>
              </article>
            </div>
            <template v-if="infraCandidatePicked && selectedInfrastructure">
              <div class="detail-list">
                <div><span>GitHub</span><strong>{{ selectedInfrastructure.githubUrl }}</strong></div>
                <div><span>Install</span><strong>{{ selectedInfrastructure.installCommand }}</strong></div>
                <div><span>source</span><strong>{{ selectedInfrastructure.source }}</strong></div>
                <div><span>status</span><strong>{{ selectedInfrastructure.status }}</strong></div>
              </div>
              <div class="notice">{{ selectedInfrastructure.description }}</div>
              <pre class="code-block">{{ infrastructureFeedback || selectedInfrastructure.output || 'No install output yet.' }}</pre>
            </template>
            </details>
          </div>
          <div class="drawer-footer">
            <button class="btn-secondary" type="button" @click="closeDrawer">取消</button>
            <template v-if="infraResolution && !infraCandidatePicked">
              <button class="btn-secondary" type="button" :disabled="!infraResolution.installable || infrastructureBusy || infraJobRunning" @click="installResolvedInfrastructure">{{ infrastructureBusy ? "安装中..." : "固定模板安装" }}</button>
              <button class="btn-primary" type="button" :disabled="!infraLLM?.configured || infrastructureBusy || infraJobRunning" @click="startAgentInstall">用 LLM 自主安装{{ infraLLM?.model ? `（${infraLLM.model}）` : "" }}</button>
            </template>
            <button v-else-if="infraCandidatePicked" class="btn-primary" type="button" :disabled="infrastructureBusy || !selectedInfrastructure?.installable" @click="installSelectedInfrastructure">安装所选候选（{{ selectedInfrastructure?.name }}）</button>
          </div>
        </template>

        <template v-else-if="drawerMode === 'route' && selectedRoute">
          <div class="drawer-header">
            <div><div class="drawer-title">{{ selectedRoute.source }}</div><div class="drawer-subtitle">{{ selectedRoute.client }} / {{ selectedRoute.provider }}</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="drawer-body">
            <div class="detail-list">
              <div><span>target</span><strong>{{ selectedRoute.target }}</strong></div>
              <div><span>endpoint</span><strong>{{ selectedRoute.endpoint }}</strong></div>
              <div><span>auth</span><strong>{{ selectedRoute.auth }}</strong></div>
              <div><span>status</span><strong>{{ selectedRoute.status }}</strong></div>
            </div>
            <div v-if="routeSaveFeedback" class="notice">{{ routeSaveFeedback }}</div>
            <div class="notice">模型代理是全局服务配置，不会被复制到项目配置副本中。</div>
          </div>
          <div class="drawer-footer">
            <button class="btn-secondary" type="button" @click="saveRouteMock">保存配置</button>
            <button class="btn-primary" type="button" @click="openProxyTest(selectedRoute)">测试路由</button>
          </div>
        </template>

        <template v-else-if="drawerMode === 'proxy-test' && selectedRoute">
          <div class="drawer-header">
            <div><div class="drawer-title">代理测试</div><div class="drawer-subtitle">{{ selectedRoute.client }} / {{ modelForRoute(selectedRoute) }}</div></div>
            <button class="icon-btn" type="button" @click="closeDrawer">×</button>
          </div>
          <div class="drawer-body">
            <div class="page-actions">
              <button class="btn-secondary" type="button" @click="runProxyTest">重新测试</button>
              <button class="btn-secondary danger" type="button" @click="runProxyFailureTest">失败样例</button>
            </div>
            <pre v-if="proxyResult" class="code-block">{{ JSON.stringify(proxyResult, null, 2) }}</pre>
            <div v-else-if="proxyError" class="notice danger">{{ proxyError }}</div>
            <div v-else class="notice">正在解析路由...</div>
          </div>
        </template>

      </aside>
    </div>

    <div v-if="toast" class="toast open">{{ toast }}</div>
  </div>
</template>
