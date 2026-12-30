package store

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// epochDefault is SQLite's Unix-seconds default shared by every created_at /
// updated_at column in the schema. SQLite requires expression defaults in
// parentheses; the schema builder's Raw passes it through verbatim.
var (
	epochDefault = db.Raw("(unixepoch())")
	zeroDefault  = db.Raw("0")
)

// migrations is the ordered list Laravel's migrator applies. The schema is
// declared with Laravel's schema builder in one fresh-database migration.
var migrations = []db.Migration{
	{Name: "0001_init", Run: createSchema},
}

// createSchema creates every table and index of the letsreview database with
// Laravel's schema builder. Four indexes (two DESC orderings and two partial
// indexes) are not expressible with the builder and are created with raw SQL
// after the tables exist.
func createSchema(ctx context.Context) error {
	creators := []func(context.Context) error{
		createProjectsTable,
		createBranchesTable,
		createPipelineRunsTable,
		createSessionsTable,
		createSummariesTable,
		createCommentsTable,
		createExplanationsTable,
		createExplanationRequestsTable,
		createEventsTable,
		createDiagramsTable,
		createDiagramParticipantsTable,
		createDiagramMessagesTable,
		createMetaTable,
		createPipelinePassLogsTable,
		createPipelineArtifactsTable,
		createPipelinePassInputsTable,
		createPipelinePassInputFilesTable,
		createPipelineInputBlobsTable,
		createHunkDecisionsTable,
		createPipelinePassStatesTable,
		createPassACPSessionsTable,
		createHunkQuestionAnswersTable,
		createPipelineBatchesTable,
		createGitHubCommentDeliveriesTable,
	}
	for _, create := range creators {
		if err := create(ctx); err != nil {
			return err
		}
	}
	for _, statement := range []string{
		// Descending composite indexes: the schema builder indexes columns in
		// ascending order only.
		`CREATE INDEX idx_pipeline_runs_project ON pipeline_runs(project_id, created_at DESC)`,
		`CREATE INDEX idx_pipeline_runs_branch ON pipeline_runs(branch_id, created_at DESC)`,
		// Partial indexes: the schema builder has no WHERE clause on indexes.
		`CREATE INDEX idx_comments_unresolved ON comments(project_id, resolved) WHERE resolved = 0`,
		`CREATE INDEX idx_comments_sent ON comments(session_id, sent_at) WHERE sent_at IS NOT NULL`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func createProjectsTable(ctx context.Context) error {
	return schema.Create(ctx, "projects", func(table *schema.Blueprint) {
		table.Text("id").Nullable().Primary()
		table.Text("path")
		table.Text("branch").Default("")
		table.Text("state").Default("active")
		table.Integer("created_at").Default(epochDefault)
		table.Integer("last_ping").Default(epochDefault)
		table.Check("projects_state_check", "state IN ('active','stale','pinned')")
		table.Index("path").Name("idx_projects_path")
		table.Unique("path", "branch").Name("idx_projects_path_branch")
	})
}

func createBranchesTable(ctx context.Context) error {
	return schema.Create(ctx, "branches", func(table *schema.Blueprint) {
		table.Increments("id").Nullable()
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Text("name")
		table.Integer("created_at").Default(epochDefault)
		table.Integer("last_seen_at").Default(epochDefault)
		table.Unique("project_id", "name")
	})
}

func createPipelineRunsTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_runs", func(table *schema.Blueprint) {
		table.Increments("id").Nullable()
		table.Text("run_id").Unique()
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Integer("branch_id").References("branches").CascadeOnDelete()
		table.Text("state").Default("running")
		table.Text("error_message").Default("")
		table.Text("raw_output").Default("")
		table.Integer("pid").Default(zeroDefault)
		table.Text("diff_hash").Default("")
		table.Text("base_ref").Default("")
		table.Text("passes").Default("[]")
		table.Integer("created_at").Default(epochDefault)
		table.Integer("started_at").Nullable()
		table.Integer("errored_at").Nullable()
		table.Integer("success_at").Nullable()
		table.Text("head_commit").Default("")
		table.Check("pipeline_runs_state_check", "state IN ('running','ready','errored','successful')")
	})
}

func createSessionsTable(ctx context.Context) error {
	return schema.Create(ctx, "sessions", func(table *schema.Blueprint) {
		table.Text("id").Nullable().Primary()
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Integer("branch_id").References("branches").CascadeOnDelete()
		table.Text("title").Default("")
		table.Text("mode").Default("working")
		table.Text("base_ref").Default("")
		table.Text("head_ref").Default("")
		table.Text("diff").Default("")
		table.Text("summary").Default("")
		table.Text("stats").Default("{}")
		table.Text("meta").Default("{}")
		table.Integer("created_at").Default(epochDefault)
	})
}

func createSummariesTable(ctx context.Context) error {
	return schema.Create(ctx, "summaries", func(table *schema.Blueprint) {
		table.Increments("id").Nullable()
		table.Integer("pipeline_run_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Text("file_name")
		table.Integer("from_line")
		table.Integer("to_line")
		table.Text("severity").Default("info")
		table.Text("text")
		table.Text("kind").Default("hunk")
		table.Integer("created_at").Default(epochDefault)
		table.Check("summaries_severity_check", "severity IN ('info','trivial','minor','major','critical')")
		table.Check("summaries_kind_check", "kind IN ('file','hunk','overview')")
		table.Index("pipeline_run_id").Name("idx_summaries_run")
		table.Index("project_id", "file_name", "from_line").Name("idx_summaries_anchor")
	})
}

func createCommentsTable(ctx context.Context) error {
	return schema.Create(ctx, "comments", func(table *schema.Blueprint) {
		table.Text("id").Nullable().Primary()
		table.Text("session_id").Nullable().References("sessions").NullOnDelete()
		table.Integer("branch_id").Nullable().References("branches").NullOnDelete()
		table.Text("branch_name").Default("")
		table.Integer("pipeline_run_id").Nullable().References("pipeline_runs").NullOnDelete()
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Text("file_name")
		table.Integer("from_line")
		table.Integer("to_line")
		table.Text("body")
		table.Text("source").Default("human")
		table.Integer("created_at").Default(epochDefault)
		table.Integer("resolved").Default(zeroDefault)
		table.Integer("resolved_at").Nullable()
		table.Integer("sent_at").Nullable()
		table.Integer("applied_at").Nullable()
		table.Text("applied_note").Default("")
		table.Text("test_evidence").Default("")
		table.Text("verification").Default("")
		table.Text("verification_note").Default("")
		table.Integer("verified_at").Nullable()
		table.Check("comments_source_check", "source IN ('human','agent')")
		table.Index("session_id", "created_at").Name("idx_comments_session")
	})
}

func createExplanationsTable(ctx context.Context) error {
	return schema.Create(ctx, "explanations", func(table *schema.Blueprint) {
		table.Text("id").Nullable().Primary()
		table.Text("session_id").References("sessions").CascadeOnDelete()
		table.Text("file_name")
		table.Integer("from_line")
		table.Integer("to_line")
		table.Text("body")
		table.Integer("created_at").Default(epochDefault)
		table.Text("hunk_id").Default("")
		table.Text("request_id").Default("")
	})
}

func createExplanationRequestsTable(ctx context.Context) error {
	return schema.Create(ctx, "explanation_requests", func(table *schema.Blueprint) {
		table.Text("id").Nullable().Primary()
		table.Text("session_id").References("sessions").CascadeOnDelete()
		table.Text("file_name")
		table.Integer("from_line")
		table.Integer("to_line")
		table.Integer("resolved").Default(zeroDefault)
		table.Integer("created_at").Default(epochDefault)
		table.Text("hunk_id").Default("")
		table.Text("question").Default("")
		table.Index("session_id", "hunk_id").Name("idx_explanation_requests_hunk")
	})
}

func createEventsTable(ctx context.Context) error {
	return schema.Create(ctx, "events", func(table *schema.Blueprint) {
		table.Increments("seq").Nullable()
		table.Text("type")
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Text("session_id").References("sessions").CascadeOnDelete()
		table.Text("payload")
		table.Integer("created_at").Default(epochDefault)
		table.Index("project_id", "seq").Name("idx_events_project")
	})
}

func createDiagramsTable(ctx context.Context) error {
	return schema.Create(ctx, "diagrams", func(table *schema.Blueprint) {
		table.Increments("id").Nullable()
		table.Integer("pipeline_run_id").References("pipeline_runs").CascadeOnDelete()
		table.Integer("layer_id")
		table.Text("title")
		table.Integer("sort_order").Default(zeroDefault)
		table.Integer("created_at").Default(epochDefault)
		table.Unique("pipeline_run_id", "layer_id", "sort_order")
	})
}

func createDiagramParticipantsTable(ctx context.Context) error {
	return schema.Create(ctx, "diagram_participants", func(table *schema.Blueprint) {
		table.Increments("id").Nullable()
		table.Integer("diagram_id").References("diagrams").CascadeOnDelete()
		table.Text("name")
		table.Integer("sort_order").Default(zeroDefault)
		table.Unique("diagram_id", "sort_order")
	})
}

func createDiagramMessagesTable(ctx context.Context) error {
	return schema.Create(ctx, "diagram_messages", func(table *schema.Blueprint) {
		table.Increments("id").Nullable()
		table.Integer("diagram_id").References("diagrams").CascadeOnDelete()
		table.Integer("from_idx")
		table.Integer("to_idx")
		table.Text("label")
		table.Integer("self").Default(zeroDefault)
		table.Integer("sort_order").Default(zeroDefault)
		table.Check("diagram_messages_indices_check", "from_idx >= 0 AND to_idx >= 0")
		table.Unique("diagram_id", "sort_order")
	})
}

func createMetaTable(ctx context.Context) error {
	return schema.Create(ctx, "meta", func(table *schema.Blueprint) {
		table.Text("key").Nullable().Primary()
		table.Text("value")
	})
}

func createPipelinePassLogsTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_pass_logs", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("pass")
		table.Text("log")
		table.Integer("truncated").Default(zeroDefault)
		table.Integer("updated_at").Default(epochDefault)
		table.Primary("run_row_id", "pass")
	})
}

func createPipelineArtifactsTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_artifacts", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("kind")
		table.Text("json")
		table.Integer("updated_at").Default(epochDefault)
		table.Check("pipeline_artifacts_kind_check", "kind IN ('layers','findings')")
		table.Primary("run_row_id", "kind")
		table.Index("run_row_id").Name("idx_pipeline_artifacts_project")
	})
}

func createPipelinePassInputsTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_pass_inputs", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("pass")
		table.Integer("invocation")
		table.Text("prompt")
		table.Text("bin").Default("")
		table.Text("args").Default("[]")
		table.Text("dir").Default("")
		table.Integer("created_at").Default(epochDefault)
		table.Primary("run_row_id", "pass", "invocation")
	})
}

func createPipelinePassInputFilesTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_pass_input_files", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("pass")
		table.Integer("invocation")
		table.Text("name")
		table.Integer("size")
		table.Integer("truncated").Default(zeroDefault)
		table.Text("sha256")
		table.Primary("run_row_id", "pass", "invocation", "name")
	})
}

func createPipelineInputBlobsTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_input_blobs", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("sha256")
		table.Text("content")
		table.Primary("run_row_id", "sha256")
	})
}

func createHunkDecisionsTable(ctx context.Context) error {
	return schema.Create(ctx, "hunk_decisions", func(table *schema.Blueprint) {
		table.Text("session_id").References("sessions").CascadeOnDelete()
		table.Text("hunk_id")
		table.Text("decision")
		table.Text("comment_id").Nullable().References("comments").NullOnDelete()
		table.Integer("created_at").Default(epochDefault)
		table.Integer("updated_at").Default(epochDefault)
		table.Check("hunk_decisions_decision_check", "decision IN ('approve','reject')")
		table.Primary("session_id", "hunk_id")
		table.Index("session_id").Name("idx_hunk_decisions_session")
	})
}

func createPipelinePassStatesTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_pass_states", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("pass")
		table.Text("state")
		table.Text("failure_reason").Default("")
		table.Text("error_message").Default("")
		table.Integer("auto_retried").Default(zeroDefault)
		table.Integer("not_started_at").Nullable()
		table.Integer("starting_at").Nullable()
		table.Integer("completed_at").Nullable()
		table.Integer("failed_at").Nullable()
		table.Integer("last_progress_heartbeat_at").Nullable()
		table.Check("pipeline_pass_states_state_check", "state IN ('not_started','starting','completed','failed')")
		table.Check("pipeline_pass_states_failure_reason_check", "failure_reason IN ('','error','cancelled','stalled')")
		table.Check("pipeline_pass_states_auto_retried_check", "auto_retried IN (0,1)")
		table.Primary("run_row_id", "pass")
	})
}

func createPassACPSessionsTable(ctx context.Context) error {
	return schema.Create(ctx, "pass_acp_sessions", func(table *schema.Blueprint) {
		table.Text("project_id").References("projects").CascadeOnDelete()
		table.Text("diff_hash")
		table.Text("pass")
		table.Text("bin")
		table.Text("model").Default("")
		table.Text("reasoning").Default("")
		table.Text("cwd")
		table.Text("acp_session_id")
		table.Integer("created_at").Default(epochDefault)
		table.Primary("project_id", "diff_hash", "pass")
	})
}

func createHunkQuestionAnswersTable(ctx context.Context) error {
	return schema.Create(ctx, "hunk_question_answers", func(table *schema.Blueprint) {
		table.Text("request_id").Nullable().Primary()
		table.Integer("forked").Default(zeroDefault)
		table.Text("error").Default("")
		table.Integer("updated_at").Default(epochDefault)
		table.Check("hunk_question_answers_forked_check", "forked IN (0,1)")
	})
}

func createPipelineBatchesTable(ctx context.Context) error {
	return schema.Create(ctx, "pipeline_batches", func(table *schema.Blueprint) {
		table.Integer("run_row_id").References("pipeline_runs").CascadeOnDelete()
		table.Text("pass")
		table.Text("batch_key")
		table.Text("label").Default("")
		table.Text("status")
		table.Text("result").Default("")
		table.Text("error").Default("")
		table.Integer("updated_at").Default(epochDefault)
		table.Check("pipeline_batches_status_check", "status IN ('done','failed')")
		table.Primary("run_row_id", "pass", "batch_key")
	})
}

func createGitHubCommentDeliveriesTable(ctx context.Context) error {
	return schema.Create(ctx, "github_comment_deliveries", func(table *schema.Blueprint) {
		table.Text("dedup_key").Nullable().Primary()
		table.Text("project_id")
		table.Text("session_id")
		table.Text("comment_id")
		table.Text("repo_full_name")
		table.Integer("pr_number")
		table.Text("commit_id")
		table.Text("path")
		table.Text("side")
		table.Integer("start_line").Default(zeroDefault)
		table.Integer("line")
		table.Text("body")
		table.Text("status")
		table.Text("github_comment_id").Default("")
		table.Text("html_url").Default("")
		table.Text("error").Default("")
		table.Integer("attempts").Default(zeroDefault)
		table.Integer("created_at")
		table.Integer("updated_at")
		table.Index("session_id", "comment_id").Name("idx_github_deliveries_session")
	})
}
