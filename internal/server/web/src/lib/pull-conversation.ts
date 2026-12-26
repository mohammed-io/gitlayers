// Read-only PR conversation model: wire types from pulls_conversation.go and
// pure helpers for ordering, threading and labels. No React and no network here.

export interface ConversationUser {
  login: string;
  avatarUrl?: string;
  url?: string;
}

export interface ConversationComment {
  id: number;
  author: ConversationUser;
  body: string;
  url?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface ConversationReview {
  id: number;
  author: ConversationUser;
  state: string;
  body: string;
  url?: string;
  submittedAt?: string;
  commitSha?: string;
}

export interface ConversationReviewComment {
  id: number;
  reviewId?: number;
  author: ConversationUser;
  body: string;
  path: string;
  /** Absent when GitHub no longer maps the comment onto the current diff. */
  line?: number;
  startLine?: number;
  originalLine?: number;
  side?: string;
  startSide?: string;
  commitSha?: string;
  inReplyToId?: number;
  resolved?: boolean;
  url?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface PullConversation {
  number: number;
  url: string;
  comments: ConversationComment[];
  reviews: ConversationReview[];
  reviewComments: ConversationReviewComment[];
  notices?: string[];
}

export interface ReviewThread {
  root: ConversationReviewComment;
  replies: ConversationReviewComment[];
}

export interface ThreadsForFile {
  path: string;
  threads: ReviewThread[];
}

export type TimelineItem =
  | { kind: "comment"; at: string; comment: ConversationComment }
  | { kind: "review"; at: string; review: ConversationReview };

const EPOCH = 0;

function timeValue(iso?: string): number {
  if (!iso) return EPOCH;
  const value = Date.parse(iso);
  return Number.isNaN(value) ? EPOCH : value;
}

function byTime<T>(key: (item: T) => string | undefined) {
  return (a: T, b: T) => timeValue(key(a)) - timeValue(key(b));
}

/**
 * Issue comments and review summaries interleaved oldest first. Reviews with
 * no body are kept: the state ("approved", "requested changes") is the event.
 */
export function conversationTimeline(conversation: PullConversation): TimelineItem[] {
  const comments: TimelineItem[] = conversation.comments.map((comment) => ({
    kind: "comment",
    at: comment.createdAt ?? "",
    comment,
  }));
  const reviews: TimelineItem[] = conversation.reviews.map((review) => ({
    kind: "review",
    at: review.submittedAt ?? "",
    review,
  }));
  return [...comments, ...reviews].sort(byTime<TimelineItem>((item) => item.at));
}

/**
 * Groups inline comments into threads. A reply joins the thread of its root,
 * following reply chains; a reply whose parent is missing (for example, on a
 * page cut short) becomes its own thread so nothing is dropped.
 */
export function reviewThreads(comments: ConversationReviewComment[]): ReviewThread[] {
  const byId = new Map(comments.map((comment) => [comment.id, comment]));
  const rootOf = (comment: ConversationReviewComment): ConversationReviewComment => {
    let current = comment;
    const seen = new Set<number>();
    while (current.inReplyToId !== undefined && byId.has(current.inReplyToId) && !seen.has(current.id)) {
      seen.add(current.id);
      current = byId.get(current.inReplyToId) as ConversationReviewComment;
    }
    return current;
  };

  const threads = new Map<number, ReviewThread>();
  [...comments].sort(byTime<ConversationReviewComment>((c) => c.createdAt)).forEach((comment) => {
    const root = rootOf(comment);
    const thread = threads.get(root.id) ?? { root, replies: [] };
    if (comment.id !== root.id) thread.replies.push(comment);
    threads.set(root.id, thread);
  });
  return [...threads.values()].sort(byTime<ReviewThread>((thread) => thread.root.createdAt));
}

/** Threads grouped by file path, files sorted by path, threads by first line. */
export function threadsByFile(comments: ConversationReviewComment[]): ThreadsForFile[] {
  const byPath = new Map<string, ReviewThread[]>();
  reviewThreads(comments).forEach((thread) => {
    const list = byPath.get(thread.root.path) ?? [];
    list.push(thread);
    byPath.set(thread.root.path, list);
  });
  return [...byPath.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([path, threads]) => ({ path, threads }));
}

/**
 * "L3", "L2–L3" for a multi-line range, or "L3 (outdated)" when only the
 * original anchor survives. Returns "" when there is no line at all.
 */
export function lineRangeLabel(comment: ConversationReviewComment): string {
  if (comment.line === undefined) {
    return comment.originalLine !== undefined ? `L${comment.originalLine} (outdated)` : "";
  }
  if (comment.startLine !== undefined && comment.startLine !== comment.line) {
    return `L${Math.min(comment.startLine, comment.line)}–${Math.max(comment.startLine, comment.line)}`;
  }
  return `L${comment.line}`;
}

const REVIEW_STATE_LABELS: Record<string, string> = {
  APPROVED: "approved",
  CHANGES_REQUESTED: "requested changes",
  COMMENTED: "commented",
  DISMISSED: "dismissed",
  PENDING: "pending",
};

export function reviewStateLabel(state: string): string {
  return REVIEW_STATE_LABELS[state] ?? state.toLowerCase().replace(/_/g, " ");
}

export function authorLabel(user: ConversationUser | undefined): string {
  return user?.login ? user.login : "unknown";
}

export function conversationCounts(conversation: PullConversation): {
  comments: number;
  reviews: number;
  inline: number;
} {
  return {
    comments: conversation.comments.length,
    reviews: conversation.reviews.length,
    inline: conversation.reviewComments.length,
  };
}
