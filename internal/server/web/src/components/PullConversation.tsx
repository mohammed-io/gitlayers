import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { safeMarkdownHref } from "../lib/pull-description";
import {
  conversationQueryKey,
  fetchPullConversation,
  type ConversationSource,
} from "../lib/pull-conversation-api";
import {
  authorLabel,
  conversationCounts,
  conversationTimeline,
  lineRangeLabel,
  reviewStateLabel,
  threadsByFile,
  type ConversationComment,
  type ConversationReview,
  type ConversationReviewComment,
  type PullConversation,
  type ReviewThread,
} from "../lib/pull-conversation";
import { pullErrorMessage } from "../pages/projects/github-browser-api";
import { Avatar } from "../pages/projects/PullControls";
import { formatDateTime, relativeTime } from "../pages/projects/github-browser-model";
import { IconArrowUpRight, IconSpinner } from "../ui/icons";

// Markdown renders through the shared lazy chunk, so the conversation adds no
// weight to pages until a reader opens it. Until then the raw text shows.
const GithubMarkdown = lazy(() => import("./GithubMarkdown"));

export type ConversationFilter = "all" | "unresolved" | "mine";

/** "Unresolved" is about open review threads, so plain comments drop out. */
function filtered(c: PullConversation, filter: ConversationFilter, viewer: string): PullConversation {
  if (filter === "all") return c;
  if (filter === "mine") {
    const mine = <T extends { author: { login: string } }>(list: T[]) => list.filter((x) => x.author.login === viewer);
    return { ...c, comments: mine(c.comments), reviews: mine(c.reviews), reviewComments: mine(c.reviewComments) };
  }
  return { ...c, comments: [], reviews: [], reviewComments: c.reviewComments.filter((x) => !x.resolved) };
}

function ConversationBody({
  source,
  filter = "all",
  viewer = "",
}: {
  source: ConversationSource;
  filter?: ConversationFilter;
  viewer?: string;
}) {
  const query = useQuery({
    queryKey: conversationQueryKey(source),
    queryFn: ({ signal }) => fetchPullConversation(source, signal),
    staleTime: 30_000,
  });

  if (query.isPending) {
    return (
      <p className="mt-3 inline-flex items-center gap-2 text-xs text-txt-lo" role="status">
        <IconSpinner size={12} /> Loading conversation…
      </p>
    );
  }
  if (query.isError) {
    return (
      <div
        role="alert"
        className="mt-3 rounded-lg border border-crit/40 bg-crit/10 px-3 py-2 text-xs leading-5 text-txt-hi"
      >
        {pullErrorMessage(query.error)}
      </div>
    );
  }
  return <ConversationView conversation={filtered(query.data, filter, viewer)} />;
}

function ConversationView({ conversation }: { conversation: PullConversation }) {
  const counts = conversationCounts(conversation);
  const timeline = conversationTimeline(conversation);
  const files = threadsByFile(conversation.reviewComments);

  return (
    <div className="mt-3 flex flex-col gap-5">
      <p className="text-2xs text-txt-faint">
        {counts.comments} comments · {counts.reviews} reviews · {counts.inline} inline comments
      </p>

      {conversation.notices && conversation.notices.length > 0 ? (
        <ul className="flex flex-col gap-1 rounded-lg border border-ink-700 bg-ink-900/60 px-3 py-2 text-2xs leading-5 text-txt-lo">
          {conversation.notices.map((notice) => (
            <li key={notice}>{notice}</li>
          ))}
        </ul>
      ) : null}

      <section aria-label="Comments and reviews" className="flex flex-col gap-3">
        <h4 className="text-2xs font-semibold uppercase tracking-wide text-txt-faint">
          Conversation
        </h4>
        {timeline.length === 0 ? (
          <p className="text-sm text-txt-lo">No comments or reviews yet.</p>
        ) : (
          timeline.map((item) =>
            item.kind === "comment" ? (
              <CommentItem key={`c-${item.comment.id}`} comment={item.comment} />
            ) : (
              <ReviewItem key={`r-${item.review.id}`} review={item.review} />
            ),
          )
        )}
      </section>

      <section aria-label="Inline review comments" className="flex flex-col gap-4">
        <h4 className="text-2xs font-semibold uppercase tracking-wide text-txt-faint">
          Inline comments
        </h4>
        {files.length === 0 ? (
          <p className="text-sm text-txt-lo">No inline review comments.</p>
        ) : (
          files.map((file) => (
            <div key={file.path} className="flex flex-col gap-2">
              <p className="break-all font-mono text-2xs text-txt-mid">{file.path}</p>
              {file.threads.map((thread) => (
                <ThreadItem key={thread.root.id} thread={thread} />
              ))}
            </div>
          ))
        )}
      </section>
    </div>
  );
}

function Byline({
  user,
  at,
  url,
  children,
}: {
  user: ConversationComment["author"];
  at?: string;
  url?: string;
  children?: ReactNode;
}) {
  const href = safeMarkdownHref(url);
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-2xs text-txt-lo">
      <span className="inline-flex items-center gap-1.5">
        <Avatar user={{ login: authorLabel(user), avatarUrl: "" }} size={16} />
        <span className="font-medium text-txt-mid">{authorLabel(user)}</span>
      </span>
      {children}
      {at ? (
        <span title={formatDateTime(at)}>{relativeTime(at)}</span>
      ) : null}
      {href ? (
        <a
          href={href}
          target="_blank"
          rel="noreferrer noopener"
          className="focus-ring inline-flex items-center gap-0.5 rounded text-txt-mid hover:text-txt-hi"
        >
          View on GitHub <IconArrowUpRight size={10} />
        </a>
      ) : null}
    </div>
  );
}

function Body({ text, path }: { text: string; path?: string }) {
  if (!text.trim()) return null;
  return (
    <div className="mt-2">
      <Suspense
        fallback={<p className="whitespace-pre-wrap break-words text-sm leading-6 text-txt-mid">{text}</p>}
      >
        <GithubMarkdown text={text} suggestionPath={path} />
      </Suspense>
    </div>
  );
}

function CommentItem({ comment }: { comment: ConversationComment }) {
  return (
    <article className="rounded-lg border border-ink-700 bg-ink-900/40 px-3 py-2.5">
      <Byline user={comment.author} at={comment.createdAt} url={comment.url} />
      <Body text={comment.body} />
    </article>
  );
}

function ReviewItem({ review }: { review: ConversationReview }) {
  return (
    <article className="rounded-lg border border-ink-700 bg-ink-900/40 px-3 py-2.5">
      <Byline user={review.author} at={review.submittedAt} url={review.url}>
        <span className="font-medium text-txt-mid">{reviewStateLabel(review.state)}</span>
      </Byline>
      <Body text={review.body} />
    </article>
  );
}

function ThreadItem({ thread }: { thread: ReviewThread }) {
  return (
    <article className="rounded-lg border border-ink-700 bg-ink-900/40 px-3 py-2.5">
      <CommentHeader comment={thread.root} />
      <Body text={thread.root.body} path={thread.root.path} />
      {thread.replies.length > 0 ? (
        <div className="mt-3 flex flex-col gap-3 border-l-2 border-ink-600 pl-3">
          {thread.replies.map((reply) => (
            <div key={reply.id}>
              <CommentHeader comment={reply} />
              <Body text={reply.body} path={reply.path || thread.root.path} />
            </div>
          ))}
        </div>
      ) : null}
    </article>
  );
}

function CommentHeader({ comment }: { comment: ConversationReviewComment }) {
  const range = lineRangeLabel(comment);
  return (
    <Byline user={comment.author} at={comment.createdAt} url={comment.url}>
      {range ? <span className="font-mono text-txt-mid">{range}</span> : null}
    </Byline>
  );
}

/** Asks GitHub for the conversation only once the reader scrolls near it. */
export default function LazyConversation(props: Parameters<typeof ConversationBody>[0]) {
  const anchor = useRef<HTMLDivElement>(null);
  const [seen, setSeen] = useState(false);
  useEffect(() => {
    const node = anchor.current;
    if (!node || seen) return;
    const observer = new IntersectionObserver(
      (entries) => entries.some((e) => e.isIntersecting) && setSeen(true),
      { rootMargin: "200px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [seen]);
  return (
    <div ref={anchor} className="min-h-10">
      {seen ? <ConversationBody {...props} /> : null}
    </div>
  );
}
