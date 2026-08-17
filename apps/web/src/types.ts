export type Stage =
  | "draft"
  | "prd_generating"
  | "prd_review"
  | "tech_generating"
  | "tech_review"
  | "coding"
  | "code_review"
  | "deploying_test"
  | "verifying"
  | "bugfixing"
  | "deploying_prod"
  | "done";

export type StageMeta = {
  id: Stage;
  label: string;
  kind: "human" | "ai" | "done";
};

export type Project = {
  id: string;
  title: string;
  requirement: string;
  repoPath: string;
  repoUrl: string;
  startingRef: string;
  deployScript: string;
  prodDeployScript: string;
  stage: Stage;
  prdMarkdown: string;
  techMarkdown: string;
  codeSummary: string;
  deployLog: string;
  verifyNotes: string;
  agentId: string;
  agentUrl: string;
  runId: string;
  runStatus: string;
  gitBranch: string;
  prUrl: string;
  branchUrl: string;
  jobRunning: boolean;
  lastError: string;
  createdAt: string;
  updatedAt: string;
};

export type EventLog = {
  id: string;
  projectId: string;
  type: string;
  message: string;
  createdAt: string;
};

export const AI_STAGES: Stage[] = [
  "draft",
  "prd_generating",
  "tech_generating",
  "coding",
  "deploying_test",
  "bugfixing",
  "deploying_prod",
];

export const REVIEW_STAGES: Stage[] = ["prd_review", "tech_review", "code_review"];

export function isBusyAI(p: Project) {
  if (p.jobRunning) return true;
  const st = (p.runStatus || "").toUpperCase();
  if (["CREATING", "RUNNING", "STARTING"].includes(st) && AI_STAGES.includes(p.stage)) {
    return true;
  }
  return false;
}
