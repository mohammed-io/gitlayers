import type { Feedback } from "../types";

// Pure model helpers + wire calls for the review canvas contract
// (REVIEW-API.md): hunk questions/answers and feedback verification evidence.
// Kept free of React/Query so Node's test runner can exercise it directly.

export type VerificationStatus = "pending" | "verified" | "reopened";

/** Optional evidence fields the review server adds to feedback comments. */
export interface FeedbackEvidenceFields {
  appliedAt?: string;
  appliedNote?: string;
  testEvidence?: string;
  verification?: string;
  verificationNote?: string;
  verifiedAt?: string;
}

export interface FeedbackEvidence {
  appliedAt?: string;
  appliedNote?: string;
  testEvidence?: string;
  verification?: VerificationStatus;
  verificationNote?: string;
  verifiedAt?: string;
}

export interface QuestionAnswer {
  explanationId: string;
  body: string;
  answeredAt?: string;
}

export interface HunkQuestion {
  id: string;
  body: string;
  status: "open" | "answered" | string;
  askedAt?: string;
  answer?: QuestionAnswer | null;
  /** Set while a fork of the review run is writing the answer. */
  answering?: boolean;
  forked?: boolean;
  error?: string;
}

export interface HunkRisk {
  kind: string;
  severity: string;
  title: string;
  detail?: string;
  evidence?: string[];
  refId?: string;
  question?: string; // set only when a person has to decide
}

export interface HunkDecision {
  hunkId: string;
  decision: "approve" | "reject";
  commentId?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface ReviewProgress {
  sessionId: string;
  totalFiles: number;
  totalHunks: number;
  decided: number;
  approved: number;
  rejected: number;
  undecided: number;
  percent: number;
  attentionTotal: number;
  attentionDecided: number;
  questionsTotal: number;
  openQuestions: number;
  commentsTotal: number;
  unresolvedComments: number;
  sentComments: number;
  appliedFeedback: number;
  pendingVerification: number;
  verifiedFeedback: number;
  reopenedFeedback: number;
  perFile?: Array<{
    filePath: string;
    totalHunks: number;
    decided: number;
    approved: number;
    rejected: number;
  }>;
}

export interface HunkItem {
  id: string;
  filePath: string;
  header: string;
  oldStart: number;
  oldLines: number;
  newStart: number;
  newLines: number;
  startLine: number;
  endLine: number;
  added: number;
  deleted: number;
  layerId?: number;
  layerTitle?: string;
  layerDescription?: string;
  fileSummary?: string;
  explanation?: string;
  explanationSource?: string;
  risk?: string;
  requiresAttention?: boolean;
  risks?: HunkRisk[];
  decision?: HunkDecision | null;
  questions?: HunkQuestion[];
  feedback?: Array<Feedback & FeedbackEvidenceFields>;
}

export interface HunksResponse {
  sessionId: string;
  diffHash?: string;
  progress?: ReviewProgress;
  hunks: HunkItem[];
}

export interface AskQuestionResponse {
  question: HunkQuestion;
  progress?: ReviewProgress;
}

export interface VerifyFeedbackResponse {
  status: "verified" | "reopened";
  commentId: string;
  resolved: boolean;
  verification: VerificationStatus;
  verificationNote?: string;
  verifiedAt?: string;
  progress?: ReviewProgress;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

const VERIFICATION_STATES: readonly VerificationStatus[] = [
  "pending",
  "verified",
  "reopened",
];

function nonEmpty(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return trimmed ? trimmed : undefined;
}

/** Normalize the wire evidence fields without inventing missing values. */
export function evidenceOf(
  source: Partial<FeedbackEvidenceFields> | null | undefined,
): FeedbackEvidence {
  const rawVerification = nonEmpty(source?.verification);
  const verification = VERIFICATION_STATES.includes(
    rawVerification as VerificationStatus,
  )
    ? (rawVerification as VerificationStatus)
    : undefined;
  return {
    appliedAt: nonEmpty(source?.appliedAt),
    appliedNote: nonEmpty(source?.appliedNote),
    testEvidence: nonEmpty(source?.testEvidence),
    verification,
    verificationNote: nonEmpty(source?.verificationNote),
    verifiedAt: nonEmpty(source?.verifiedAt),
  };
}

/** Prefer fresh live session fields, falling back to whatever the block got. */
export function mergeEvidence(
  fallback: Partial<FeedbackEvidenceFields> | null | undefined,
  live: Partial<FeedbackEvidenceFields> | null | undefined,
): FeedbackEvidence {
  const a = evidenceOf(fallback);
  const b = evidenceOf(live);
  return {
    appliedAt: b.appliedAt ?? a.appliedAt,
    appliedNote: b.appliedNote ?? a.appliedNote,
    testEvidence: b.testEvidence ?? a.testEvidence,
    verification: b.verification ?? a.verification,
    verificationNote: b.verificationNote ?? a.verificationNote,
    verifiedAt: b.verifiedAt ?? a.verifiedAt,
  };
}

/**
 * Effective verification verdict. Older applied records without a verdict
 * are treated as pending because the agent applied them and is waiting for
 * the reviewer's check. Non-applied feedback has no verdict at all.
 */
export function effectiveVerification(
  evidence: FeedbackEvidence | Partial<FeedbackEvidenceFields> | null | undefined,
): VerificationStatus | null {
  const normalized = evidenceOf(evidence);
  if (normalized.verification) return normalized.verification;
  if (normalized.appliedAt || normalized.appliedNote || normalized.testEvidence) {
    return "pending";
  }
  return null;
}

export function verificationLabel(status: VerificationStatus | null): string {
  switch (status) {
    case "pending":
      return "Verification pending";
    case "verified":
      return "Verified ✓";
    case "reopened":
      return "Reopened";
    default:
      return "";
  }
}

export function questionState(
  question: Pick<HunkQuestion, "status" | "answer">,
): "open" | "answered" {
  return question.status === "answered" || !!question.answer ? "answered" : "open";
}

/** Human-readable anchor range shared by saved comments and question cards. */
export function rangeLabel(startLine: number, endLine: number): string {
  if (startLine === 0) return "This file";
  return endLine > startLine ? `Lines ${startLine}–${endLine}` : `Line ${startLine}`;
}

/** Short human timestamp for evidence/answers; raw string when unparseable. */
export function formatWhen(iso?: string): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function errorMessage(status: number, body: unknown): string {
  if (body && typeof body === "object") {
    const record = body as Record<string, unknown>;
    for (const key of ["error", "message"]) {
      if (typeof record[key] === "string" && record[key]) return record[key] as string;
    }
  }
  return `Request failed (${status})`;
}

async function throwForResponse(res: Response): Promise<never> {
  let body: unknown = null;
  try {
    const text = await res.text();
    if (text) {
      try {
        body = JSON.parse(text);
      } catch {
        body = { error: text };
      }
    }
  } catch {
    // keep the generic message
  }
  throw new ApiError(res.status, errorMessage(res.status, body));
}

type FetchLike = typeof fetch;

async function requestJSON<T>(
  url: string,
  init: RequestInit,
  fetchImpl: FetchLike,
): Promise<T> {
  const res = await fetchImpl(url, init);
  if (!res.ok) await throwForResponse(res);
  return (await res.json()) as T;
}

function sessionBase(projectID: string, sessionID: string): string {
  return `/api/projects/${encodeURIComponent(projectID)}/sessions/${encodeURIComponent(sessionID)}`;
}

/** GET the session's hunks, questions, feedback and progress. */
export function requestHunks(
  projectID: string,
  sessionID: string,
  fetchImpl: FetchLike = fetch,
): Promise<HunksResponse> {
  return requestJSON<HunksResponse>(
    `${sessionBase(projectID, sessionID)}/hunks`,
    { method: "GET" },
    fetchImpl,
  );
}

/** POST a reviewer's question on a hunk; the agent answers through MCP. */
export function requestAskQuestion(
  projectID: string,
  sessionID: string,
  hunkID: string,
  question: string,
  fetchImpl: FetchLike = fetch,
): Promise<AskQuestionResponse> {
  return requestJSON<AskQuestionResponse>(
    `${sessionBase(projectID, sessionID)}/hunks/${encodeURIComponent(hunkID)}/questions`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question: question.trim() }),
    },
    fetchImpl,
  );
}

/** Human-only verification verdict for feedback the agent applied. */
export function requestVerifyFeedback(
  projectID: string,
  sessionID: string,
  feedbackID: string,
  status: "verified" | "reopened",
  note?: string,
  fetchImpl: FetchLike = fetch,
): Promise<VerifyFeedbackResponse> {
  const trimmed = note?.trim();
  return requestJSON<VerifyFeedbackResponse>(
    `${sessionBase(projectID, sessionID)}/feedback/${encodeURIComponent(feedbackID)}/verify`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(trimmed ? { status, note: trimmed } : { status }),
    },
    fetchImpl,
  );
}
