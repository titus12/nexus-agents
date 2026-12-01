export interface KnowledgeJobProgressInput {
  state?: string;
  phase?: string;
  done?: number;
  total?: number;
}

// knowledgeJobPercent turns a phase plus its own done/total into a single 0-100
// number. Each phase owns a slice of the bar so the value keeps moving forward
// instead of restarting when OpenWiki hands over to the next phase.
export function knowledgeJobPercent(job: KnowledgeJobProgressInput | null): number | null {
  if (!job) return null;
  if (job.state === "done") return 100;
  const done = Math.max(0, job.done ?? 0);
  const total = Math.max(0, job.total ?? 0);
  const ratio = total > 0 ? Math.min(1, done / total) : 0;
  switch (job.phase) {
    case "scan":
      return 2;
    case "plan":
      return 5;
    case "generate":
      return total > 0 ? 5 + 65 * ratio : 8;
    case "convert":
      return total > 0 ? 70 + 20 * ratio : 72;
    case "write":
      return total > 0 ? 90 + 9 * ratio : 92;
    default:
      return total > 0 ? 5 + 65 * ratio : null;
  }
}