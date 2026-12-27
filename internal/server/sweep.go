package server

import (
	"context"
	"fmt"
	"github.com/mohammed-io/letsreview/internal/proc"
	"os"
	"strings"
	"time"

	"github.com/mohammed-io/letsreview/internal/store"
)

// SweepResult reports one swept branch: the run and session rows the
// branch delete cascaded away, and the comment rows that survived it
// (comments detach — session_id/branch_id go NULL — instead of being
// deleted, so history is only ever kept, never dropped).
type SweepResult struct {
	ProjectPath  string
	Branch       string
	Runs         int64
	Sessions     int64
	CommentsKept int64
}

// String renders the sweep log line: "swept <project path> <branch>:
// N runs, M sessions, K comments kept". The CLI's dry run reuses the
// counts with a "would sweep" verb instead.
func (r SweepResult) String() string {
	return fmt.Sprintf("swept %s %s: %d runs, %d sessions, %d comments kept",
		r.ProjectPath, r.Branch, r.Runs, r.Sessions, r.CommentsKept)
}

// SweepOptions tunes one sweep pass.
//
//   - Live performs the deletes. Without it (the CLI's default) the sweep
//     is a dry run: candidates are reported with their counts, nothing is
//     written.
//   - IncludeMerged also sweeps branches that still exist in their repo
//     but are fully merged into their base (main or master). The boot
//     sweep never sets it — merged-but-present branches keep their data
//     until the operator asks for --merged explicitly.
type SweepOptions struct {
	Live          bool
	IncludeMerged bool
}

// gitProbeTimeout bounds every per-branch git invocation. rev-parse and
// branch --merged are instant on healthy repos; the timeout only stops a
// wedged git (network filesystems, broken hooks) from hanging the boot.
const gitProbeTimeout = 10 * time.Second

// SweepBranches scans every branches row and deletes the rows whose branch
// ref no longer exists in the project's repo — the normal state after a
// merge plus branch delete — cascading that branch's pipeline runs (and
// their summaries/diagrams) and sessions (and their explanations/events)
// with them. The project row always stays; comment history always
// survives via the schema's ON DELETE SET NULL plus the branch_name
// snapshot.
//
// The reads and the delete go through the store's typed methods (see
// store.BranchRefs, CountBranchDependents and DeleteBranch), for operations
// the store's state machines don't own. Each swept branch is deleted in its own transaction
// after its counts are captured for the log line. A failed branch is
// logged and skipped so one bad row cannot block the rest; the first
// failure is returned.
func SweepBranches(db *store.DB, opts SweepOptions) ([]SweepResult, error) {
	candidates, err := db.BranchRefs()
	if err != nil {
		return nil, fmt.Errorf("sweep: list branches: %w", err)
	}

	var swept []SweepResult
	var firstErr error
	for _, row := range candidates {
		if row.Name == "" {
			continue // defensive: empty names are never swept
		}
		if !shouldSweep(context.Background(), row.Path, row.Name, opts.IncludeMerged) {
			continue
		}
		result, err := sweepBranchRow(db, row.ID, row.Path, row.Name, opts.Live)
		if err != nil {
			Log.Error("sweep branch", "project", row.Path, "branch", row.Name, "err", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("sweep branch %q of %s: %w", row.Name, row.Path, err)
			}
			continue
		}
		swept = append(swept, result)
	}
	return swept, firstErr
}

// shouldSweep decides one row: gone when the branch ref no longer
// resolves (including a missing repo directory — unverifiable means
// finished), merged when --merged is on and the branch is fully contained
// in its base, kept otherwise.
func shouldSweep(ctx context.Context, repoPath, name string, includeMerged bool) bool {
	if _, err := os.Stat(repoPath); err != nil {
		return true // repo directory missing: nothing is verifiable
	}
	// A pull request snapshot is a stored diff, not a repository: it has no
	// refs to lose, so a failed branch lookup says nothing about it.
	if _, err := os.Stat(pullManifestPath(repoPath)); err == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, gitProbeTimeout)
	defer cancel()
	if branchRefExists(ctx, repoPath, name) {
		return includeMerged && branchMerged(ctx, repoPath, name)
	}
	return true
}

// sweepBranchRow captures the branch's counts (before the delete — the
// cascades empty the child tables) and, in live mode, deletes the row in
// its own transaction. CommentsKept counts every comment the cascade will
// detach: anchored to the branch, to one of its sessions, or to one of
// its runs. Dry runs return the counts untouched.
func sweepBranchRow(db *store.DB, branchID int64, path, name string, live bool) (SweepResult, error) {
	result := SweepResult{ProjectPath: path, Branch: name}
	dependents, err := db.CountBranchDependents(branchID)
	if err != nil {
		return SweepResult{}, err
	}
	result.Runs = dependents.Runs
	result.Sessions = dependents.Sessions
	result.CommentsKept = dependents.CommentsKept
	if !live {
		return result, nil
	}
	if err := db.DeleteBranch(branchID); err != nil {
		return SweepResult{}, err
	}
	return result, nil
}

// branchRefExists reports whether refs/heads/<name> resolves in the repo
// (`git rev-parse --verify --quiet`; exit 1 = no such branch). Any other
// failure also reports false — the sweep's contract is "unverifiable
// means finished".
func branchRefExists(ctx context.Context, repoPath, name string) bool {
	_, err := proc.Run(ctx, "git", []string{"-C", repoPath,
		"rev-parse", "--verify", "--quiet", "refs/heads/" + name}, proc.Options{})
	return err == nil
}

// branchMerged reports whether name appears in `git branch --merged <base>`
// (fully contained in the base branch's history). Output lines carry
// worktree marks (`* ` current, `+ ` checked out elsewhere) that are
// stripped before the name comparison. A failed probe (neither main nor
// master exists, broken repo) is never merged.
func branchMerged(ctx context.Context, repoPath, name string) bool {
	base := ""
	for _, candidate := range []string{"main", "master"} {
		if branchRefExists(ctx, repoPath, candidate) {
			base = candidate
			break
		}
	}
	if base == "" {
		return false
	}
	res, err := proc.Run(ctx, "git", []string{"-C", repoPath, "branch", "--merged", base}, proc.Options{})
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "*+ ")
		if line == name {
			return true
		}
	}
	return false
}

// sweepGoneBranchesAtBoot is the boot hook next to recoverOrphanRuns: on
// every server open, branches whose ref is gone from their repo (merged
// and deleted upstream, or the whole repo directory removed) lose their
// rows and cascaded run/session data. Never fatal — failures are logged
// and the server still boots, like the orphan repair.
func sweepGoneBranchesAtBoot(db *store.DB) {
	swept, err := SweepBranches(db, SweepOptions{Live: true})
	if err != nil {
		Log.Error("branch sweep", "err", err)
	}
	for _, result := range swept {
		Log.Info(result.String())
	}
}
