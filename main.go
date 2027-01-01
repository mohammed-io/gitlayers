package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mohammed-io/gitlayers/internal/legacy"
	"github.com/mohammed-io/gitlayers/internal/proc"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohammed-io/gitlayers/internal/browser"
	"github.com/mohammed-io/gitlayers/internal/config"
	"github.com/mohammed-io/gitlayers/internal/gitdiff"
	"github.com/mohammed-io/gitlayers/internal/layergen"
	"github.com/mohammed-io/gitlayers/internal/mcp"
	"github.com/mohammed-io/gitlayers/internal/server"
	"github.com/mohammed-io/gitlayers/internal/store"
	"github.com/mohammed-io/gitlayers/internal/version"
)

const defaultAddr = "127.0.0.1:55492"

// errSilent ends a command with exit code 1 after the message was already
// printed.
var errSilent = errors.New("")

// isLoopbackBind reports whether addr binds loopback interfaces only. A
// wildcard host ("", e.g. ":55492" or "0.0.0.0:55492") reaches every
// interface and is never loopback; a hostname counts as loopback only when
// every address it resolves to is loopback.
func isLoopbackBind(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, fmt.Errorf("parse -a %q: want host:port (e.g. %s)", addr, defaultAddr)
	}
	return isLoopbackHost(host), nil
}

// isLoopbackHost reports whether host is a loopback endpoint: the literal
// "localhost", anything in 127.0.0.0/8, ::1, or the v4-mapped ::ffff:127.x
// forms (net.IP.IsLoopback covers all three).
func isLoopbackHost(host string) bool {
	if host == "" {
		return false // wildcard bind
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip != nil {
		return ip.IsLoopback()
	}
	addrs, err := net.LookupHost(host)
	if err != nil || len(addrs) == 0 {
		return false // unresolvable host: fail closed
	}
	for _, a := range addrs {
		if candidate := net.ParseIP(a); candidate == nil || !candidate.IsLoopback() {
			return false
		}
	}
	return true
}

type projectResponse struct {
	ID       string `json:"id"`
	RepoPath string `json:"repoPath"`
	Repo     string `json:"repo"`
}

func main() {
	legacy.Env()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rootCmd := newRootCmd(ctx)
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// addSecondOpinionFlags registers the corroborating-model flags shared by
// every command that runs the pipeline. CLI flags override the config
// files, which override the per-pass environment variables, which override
// the documented defaults.
func addSecondOpinionFlags(cmd *cobra.Command) {
	cmd.Flags().String("second-opinion", "", "when corroborating second-opinion models run: off|auto|always (default SECOND_OPINION, config [second_opinion] mode, or off)")
	cmd.Flags().String("security-second-bin", "", "second-opinion harness for the security pass (default SECURITY_SECOND_BIN, config, or agy)")
	cmd.Flags().String("security-second-model", "", "second-opinion model for the security pass (default SECURITY_SECOND_MODEL, config, or gpt-5.6-terra)")
	cmd.Flags().String("security-second-reasoning", "", "security second-opinion reasoning: low|medium|high (default SECURITY_SECOND_REASONING or medium)")
	cmd.Flags().String("review-second-bin", "", "second-opinion harness for the review pass (default REVIEW_SECOND_BIN, config, or agy)")
	cmd.Flags().String("review-second-model", "", "second-opinion model for the review pass (default REVIEW_SECOND_MODEL, config, or gpt-5.6-terra)")
	cmd.Flags().String("review-second-reasoning", "", "review second-opinion reasoning: low|medium|high (default REVIEW_SECOND_REASONING or medium)")
}

// resolveSecondOpinions applies the documented precedence for the
// second-opinion configuration: flag, then config file, then env, then
// default. Bin/model pairs arrive complete or not at all; anything else is
// an error.
func resolveSecondOpinions(cmd *cobra.Command, cfg *config.Config) (layergen.SecondOpinionMode, layergen.SecondOpinionConfig, layergen.SecondOpinionConfig, error) {
	modeRaw := flagString(cmd, "second-opinion")
	if modeRaw == "" {
		modeRaw = cfg.SecondOpinion.Mode
	}
	if modeRaw == "" {
		modeRaw = os.Getenv("SECOND_OPINION")
	}
	mode, err := layergen.ParseSecondOpinionMode(modeRaw)
	if err != nil {
		return "", layergen.SecondOpinionConfig{}, layergen.SecondOpinionConfig{}, err
	}
	sec, err := layergen.ResolveSecondOpinion(
		flagString(cmd, "security-second-bin"), flagString(cmd, "security-second-model"), flagString(cmd, "security-second-reasoning"),
		configOrEnv(cfg.SecondOpinion.Security.Name, "SECURITY_SECOND_BIN"),
		configOrEnv(cfg.SecondOpinion.Security.Model, "SECURITY_SECOND_MODEL"),
		os.Getenv("SECURITY_SECOND_REASONING"),
		layergen.DefaultSecuritySecond.Bin, layergen.DefaultSecuritySecond.Model, layergen.DefaultSecuritySecond.Reasoning)
	if err != nil {
		return "", layergen.SecondOpinionConfig{}, layergen.SecondOpinionConfig{}, err
	}
	rev, err := layergen.ResolveSecondOpinion(
		flagString(cmd, "review-second-bin"), flagString(cmd, "review-second-model"), flagString(cmd, "review-second-reasoning"),
		configOrEnv(cfg.SecondOpinion.Review.Name, "REVIEW_SECOND_BIN"),
		configOrEnv(cfg.SecondOpinion.Review.Model, "REVIEW_SECOND_MODEL"),
		os.Getenv("REVIEW_SECOND_REASONING"),
		layergen.DefaultReviewSecond.Bin, layergen.DefaultReviewSecond.Model, layergen.DefaultReviewSecond.Reasoning)
	if err != nil {
		return "", layergen.SecondOpinionConfig{}, layergen.SecondOpinionConfig{}, err
	}
	return mode, sec, rev, nil
}

// configOrEnv prefers a configured value over the named environment
// variable — config outranks env in the precedence chain.
func configOrEnv(cfgVal, envKey string) string {
	if cfgVal != "" {
		return cfgVal
	}
	return os.Getenv(envKey)
}

// flagString returns a string flag's value only when the user explicitly
// set it; otherwise "" so the config/env/default tiers apply.
func flagString(cmd *cobra.Command, name string) string {
	if !cmd.Flags().Changed(name) {
		return ""
	}
	v, _ := cmd.Flags().GetString(name)
	return v
}

// pickTier resolves one pipeline setting across the flag and config tiers:
// per-pass flag, then shared flag, then per-pass config, then shared
// config. An empty result defers to the env/default tiers inside layergen
// (PickBin/PickModel read the pass env, shared env, then compiled default),
// which is what keeps flag > config > env > default intact without
// layergen knowing about config files.
func pickTier(cmd *cobra.Command, passFlag, sharedFlag, cfgPass, cfgShared string) string {
	if v := flagString(cmd, passFlag); v != "" {
		return v
	}
	if sharedFlag != "" {
		if v := flagString(cmd, sharedFlag); v != "" {
			return v
		}
	}
	if cfgPass != "" {
		return cfgPass
	}
	return cfgShared
}

// passTier resolves one pass's bin, model and effort. Flags beat config
// (per-pass flag, then shared flag, then config). Config model and effort
// belong to the config's provider only, so when a flag picks a different
// bin they are dropped instead of leaking across providers.
func passTier(cmd *cobra.Command, settings config.ModelSettings, step string) (bin, model, effort string) {
	provider, cfgModel, cfgEffort := settings.Resolve(step)
	bin = pickTier(cmd, step+"-bin", "bin", provider, "")
	if bin != provider {
		cfgModel, cfgEffort = "", ""
	}
	model = pickTier(cmd, step+"-model", "model", cfgModel, "")
	effort = pickTier(cmd, "reasoning", "", cfgEffort, "")
	return bin, model, effort
}

// pipelineOptions resolves the layergen options for a pipeline command with
// the config file tier slotted underneath explicitly-set flags. Shared
// flag values are collapsed into the per-pass fields so a per-pass config
// value can never overtake a shared --bin/--model flag.
func pipelineOptions(cmd *cobra.Command, cfg *config.Config) (layergen.Options, error) {
	settings := config.ModelsFor(cfg.Harness)
	gen := layergen.Options{
		Bin:   flagString(cmd, "bin"),
		Model: flagString(cmd, "model"),
		// Shared effort: flag > global default effort; per-pass efforts
		// below carry the provider-aware resolution.
		Reasoning: pickTier(cmd, "reasoning", "", cfg.Harness.Reasoning, ""),
	}
	gen.LayersBin, gen.LayersModel, gen.LayersReasoning = passTier(cmd, settings, "layers")
	gen.DescribeBin, gen.DescribeModel, gen.DescribeReasoning = passTier(cmd, settings, "describe")
	gen.SecurityBin, gen.SecurityModel, gen.SecurityReasoning = passTier(cmd, settings, "security")
	gen.ReviewBin, gen.ReviewModel, gen.ReviewReasoning = passTier(cmd, settings, "review")
	gen.DiagramsBin, gen.DiagramsModel, gen.DiagramsReasoning = passTier(cmd, settings, "diagrams")
	if t := cfg.Harness.Timeout; t != "" {
		d, err := time.ParseDuration(t)
		if err != nil {
			return layergen.Options{}, fmt.Errorf("invalid [harness] timeout %q (want a duration like 30m): %w", t, err)
		}
		gen.Timeout = d
	}
	mode, secSecond, revSecond, err := resolveSecondOpinions(cmd, cfg)
	if err != nil {
		return layergen.Options{}, err
	}
	gen.SecondOpinion, gen.SecuritySecond, gen.ReviewSecond = mode, secSecond, revSecond
	gen.DisabledPasses = disabledPasses(cfg.Harness)
	gen.Engineer = engineerPasses(cfg.Harness)
	return gen, nil
}

// engineerPasses lists the passes whose for_engineer the config sets.
func engineerPasses(h config.Harness) map[layergen.PassName]bool {
	out := map[layergen.PassName]bool{}
	for pass, step := range map[layergen.PassName]config.Pass{
		layergen.PassLayers: h.Layers, layergen.PassDescribe: h.Describe, layergen.PassSecurity: h.Security,
		layergen.PassReview: h.Review, layergen.PassDiagrams: h.Diagrams,
	} {
		if step.ForEngineer != nil {
			out[pass] = *step.ForEngineer
		}
	}
	return out
}

// disabledPasses lists the passes [harness.<step>] enabled = false switches
// off. Layers is never listed, and the --<pass>-bin flags never re-enable a
// pass the config disabled.
func disabledPasses(h config.Harness) map[layergen.PassName]bool {
	out := map[layergen.PassName]bool{}
	for _, pass := range []layergen.PassName{layergen.PassDescribe, layergen.PassSecurity, layergen.PassReview, layergen.PassDiagrams, layergen.PassDeps} {
		if !h.StepEnabled(string(pass)) {
			out[pass] = true
		}
	}
	// The dependency check is part of the security review.
	if out[layergen.PassSecurity] {
		out[layergen.PassDeps] = true
	}
	return out
}

// resolveAddr applies the config file tier under an explicitly-set --addr
// flag: flag > config [server] addr > default.
func resolveAddr(cmd *cobra.Command, cfg *config.Config) string {
	if v := flagString(cmd, "addr"); v != "" {
		return v
	}
	if cfg.Server.Addr != "" {
		return cfg.Server.Addr
	}
	return defaultAddr
}

// versionString renders the root --version output: the release version plus
// the commit and Go toolchain baked into the binary. Release builds stamp
// Commit via -ldflags; a plain source build shows just version and Go version.
func versionString() string {
	if version.Commit != "" {
		return fmt.Sprintf("%s (commit %s, go %s)", version.Version, version.Commit, runtime.Version())
	}
	return fmt.Sprintf("%s (go %s)", version.Version, runtime.Version())
}

func newRootCmd(ctx context.Context) *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "gitlayers <repo>",
		Short: "Local web UI for reviewing AI-generated code changes",
		Long: "gitlayers opens a browser UI for reviewing Git diffs, collecting line feedback,\n" +
			"and handing that feedback back to an AI agent through MCP.\n\n" +
			"Use `gitlayers layers <repo>` to generate capability layers with the AI pipeline.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			open, _ := cmd.Flags().GetBool("open")
			return serveRepo(ctx, cmd, args[0], serveHooks{open: open})
		},
	}
	rootCmd.Version = versionString()

	// Structured logging: one slog JSON handler for the whole process,
	// initialized before any command runs (GITLAYERS_LOG env, then this
	// flag — an explicit flag wins).
	rootCmd.PersistentFlags().String("log-level", "", "log verbosity: debug|info|warn|error (default GITLAYERS_LOG or info)")
	rootCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		initLogging(cmd)
	}

	addServeFlags(rootCmd)

	desktopCmd := newDesktopCmd(ctx)
	rootCmd.AddCommand(desktopCmd)

	layersCmd := &cobra.Command{
		Use:   "layers <repo>",
		Short: "Generate capability layers + security + review findings for a repo",
		Long: "Renders the repo's review diff (working tree, or --base range) and runs\n" +
			"the four review passes through the configured agent harnesses:\n\n" +
			"  1. layering  (fast model) — capability grouping only\n" +
			"  2. describe  — per-hunk summaries, file one-liners, overview summary, diagrams\n" +
			"  3. security  — whole-diff security analysis (High/Critical concerns)\n" +
			"  4. review    — correctness defects + up to three optional simplifications\n\n" +
			"Layering runs first; describe, security and review run concurrently\n" +
			"once grouping lands.\n\n" +
			"Each pass takes a prompt and exports its object shape (layers-output.json,\n" +
			"security-output.json, review-output.json); the passes merge into\n" +
			"findings-output.json for `gitlayers <repo> --findings-json ...`.\n\n" +
			"Harness and model switch per pass: --bin/--model are the shared\n" +
			"defaults (LAYER_BIN/LAYER_MODEL env, default agy/gemini-3.8-flash-low),\n" +
			"with per-pass --layers-bin/--describe-bin/--security-bin/--review-bin and\n" +
			"--layers-model/--describe-model/--security-model/--review-model overrides\n" +
			"(LAYERS_BIN/DESCRIBE_BIN/SECURITY_BIN/REVIEW_BIN, LAYERS_MODEL/DESCRIBE_MODEL/\n" +
			"SECURITY_MODEL/REVIEW_MODEL env). Configuration files\n" +
			"(~/.gitlayers/config.toml, <repo>/.gitlayers/config.toml) sit underneath\n" +
			"these flags and above the environment. Supported harnesses: agy (--sandbox),\n" +
			"codex (exec -s read-only), and opencode (run --format json, no sandbox\n" +
			"facility); others fail closed. Agents run read-only against staged inputs —\n" +
			"they execute only the gitlayers-append MCP server's add/del tools (rows\n" +
			"to the run's output/result.jsonl), never other tools, tests, or builds.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absRepo, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("resolve repo path: %w", err)
			}
			baseRef, _ := cmd.Flags().GetString("base")
			outDir, _ := cmd.Flags().GetString("out")
			if outDir == "" {
				outDir = defaultLayersDir(absRepo)
			}
			clearCache, _ := cmd.Flags().GetBool("clear-cache")
			if clearCache {
				if err := clearReviewCache(outDir, layergen.DefaultStatePath(absRepo)); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "cleared cached review artifacts for %s\n", absRepo)
			}
			diffFile, _ := cmd.Flags().GetString("diff-file")
			cfg, err := config.Load(absRepo)
			if err != nil {
				return err
			}
			gen, err := pipelineOptions(cmd, &cfg)
			if err != nil {
				return err
			}
			gen.DiffFile = diffFile
			return runLayers(ctx, cmd.OutOrStdout(), absRepo, baseRef, outDir, gen)
		},
	}
	layersCmd.Flags().String("base", "", "base ref or range to review (e.g. main...HEAD) instead of the working tree")
	layersCmd.Flags().StringP("out", "o", "", "output directory (default: ~/.local/share/gitlayers/layers/<projectID>)")
	layersCmd.Flags().String("bin", "", "shared agent harness CLI (default: LAYER_BIN or agy)")
	layersCmd.Flags().String("model", "", "shared model id (default: LAYER_MODEL or gemini-3.8-flash-low)")
	layersCmd.Flags().String("reasoning", "", "reasoning effort for all passes (default: REASONING or harness default)")
	layersCmd.Flags().String("layers-bin", "", "harness CLI for the fast layering pass (default: LAYERS_BIN or --bin)")
	layersCmd.Flags().String("layers-model", "", "model id for the fast layering pass (default: LAYERS_MODEL or --model)")
	layersCmd.Flags().String("describe-bin", "", "harness CLI for the summaries & diagrams pass (default: DESCRIBE_BIN or --bin)")
	layersCmd.Flags().String("describe-model", "", "model id for the summaries & diagrams pass (default: DESCRIBE_MODEL or --model)")
	layersCmd.Flags().String("security-bin", "", "harness CLI for the security pass (default: SECURITY_BIN or --bin)")
	layersCmd.Flags().String("security-model", "", "model id for the security pass (default: SECURITY_MODEL or --model)")
	layersCmd.Flags().String("review-bin", "", "harness CLI for the strict review pass (default: REVIEW_BIN or --bin)")
	layersCmd.Flags().String("review-model", "", "model id for the strict review pass (default: REVIEW_MODEL or --model)")
	layersCmd.Flags().String("diagrams-bin", "", "harness CLI for the diagrams pass (default: DIAGRAMS_BIN or --bin)")
	layersCmd.Flags().String("diagrams-model", "", "model id for the diagrams pass (default: DIAGRAMS_MODEL or --model)")
	layersCmd.Flags().String("diff-file", "", "read the review diff from a file (e.g. diff-example2) instead of git")
	layersCmd.Flags().Bool("clear-cache", false, "delete cached review artifacts (generated JSONs, run snapshots, pipeline state) before generating")
	addSecondOpinionFlags(layersCmd)

	findingsCmd := &cobra.Command{
		Use:   "findings <repo>",
		Short: "Read AI review findings for a repo from the running server",
		Long: "Prints the pipeline findings (id, severity, file:line, title, detail) for the\n" +
			"project backed by <repo>. Reads from the running gitlayers server.\n" +
			"Use --json for machine-readable output, --severity to filter\n" +
			"(comma-separated: critical,major,minor,trivial).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absRepo, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("resolve repo path: %w", err)
			}
			cfg, err := config.Load(absRepo)
			if err != nil {
				return err
			}
			addr := resolveAddr(cmd, &cfg)
			asJSON, _ := cmd.Flags().GetBool("json")
			severity, _ := cmd.Flags().GetString("severity")
			return runFindings(cmd.Context(), cmd.OutOrStdout(), addr, absRepo, severity, asJSON)
		},
	}
	findingsCmd.Flags().StringP("addr", "a", defaultAddr, "address of the running gitlayers server")
	findingsCmd.Flags().Bool("json", false, "output raw JSON")
	findingsCmd.Flags().String("severity", "", "filter by severity: comma-separated critical,major,minor,trivial")

	commentsCmd := &cobra.Command{
		Use:   "comments <repo>",
		Short: "Read reviewer comments for a repo from the running server",
		Long: "Prints the human reviewer's comments (with resolved status) from the\n" +
			"project's latest review session. This is what the AI agent acts on after a\n" +
			"submit review. Use --json for machine-readable output.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absRepo, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("resolve repo path: %w", err)
			}
			cfg, err := config.Load(absRepo)
			if err != nil {
				return err
			}
			addr := resolveAddr(cmd, &cfg)
			asJSON, _ := cmd.Flags().GetBool("json")
			return runComments(cmd.Context(), cmd.OutOrStdout(), addr, absRepo, asJSON)
		},
	}
	commentsCmd.Flags().StringP("addr", "a", defaultAddr, "address of the running gitlayers server")
	commentsCmd.Flags().Bool("json", false, "output raw JSON")

	mcpCmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run as MCP server over stdio",
		RunE: func(cmd *cobra.Command, args []string) error {
			// MCP mode has no repo, so only the global config file applies.
			cfg, err := config.Load("")
			if err != nil {
				return err
			}
			addr := resolveAddr(cmd, &cfg)
			// The embedded server's database: --db flag > config [db].path >
			// GITLAYERS_DB > the store default (~/.gitlayers/gitlayers-v2.db).
			dbPath := flagString(cmd, "db")
			if dbPath == "" {
				dbPath = cfg.DB.Path
			}
			if dbPath == "" {
				dbPath, err = server.DefaultStorePath()
				if err != nil {
					return err
				}
			}
			srv := mcp.NewMCPServerWithDB(addr, dbPath)
			srv.Run(ctx, os.Stdin, cmd.OutOrStdout())
			return nil
		},
	}
	mcpCmd.Flags().StringP("addr", "a", defaultAddr, "address to listen on")
	mcpCmd.Flags().String("db", "", "SQLite database for the embedded server (default: config [db].path, then GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db)")

	stopCmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the running gitlayers server",
		RunE: func(cmd *cobra.Command, args []string) error {
			return stopServer(cmd.OutOrStdout())
		},
	}

	initCmd := &cobra.Command{
		Use:   "init [-g|--global] [--force] [<repo>]",
		Short: "Write the default gitlayers config.toml",
		Long: "Write the default gitlayers config file so you can edit it in place.\n\n" +
			"Without -g, writes <repo>/.gitlayers/config.toml (repo defaults to the\n" +
			"current directory and must be a git repository — the project config lives\n" +
			"inside the repo). With -g/--global, writes the global\n" +
			"~/.gitlayers/config.toml instead and ignores any repo argument.\n\n" +
			"An existing config file is never overwritten; pass --force to replace it.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			global, _ := cmd.Flags().GetBool("global")
			force, _ := cmd.Flags().GetBool("force")
			return runInit(cmd.OutOrStdout(), global, force, args)
		},
	}
	initCmd.Flags().BoolP("global", "g", false, "write the global ~/.gitlayers/config.toml instead of the project one")
	initCmd.Flags().Bool("force", false, "overwrite an existing config file")

	sweepCmd := &cobra.Command{
		Use:   "sweep",
		Short: "Delete review data for branches that no longer exist in their repos",
		Long: "Delete branch rows (with their cascaded pipeline runs and sessions) " +
			"for branches whose ref is gone from the project's repo — the normal " +
			"state after a merge plus branch delete. The project row always stays " +
			"and comment history always survives: comments detach (session/branch " +
			"reference goes NULL) keeping their branch_name snapshot.\n\n" +
			"The default is a dry run: candidates are printed with the rows that " +
			"would go, nothing is deleted. Pass --live to perform the sweep. " +
			"--merged also sweeps branches that still exist but are fully merged " +
			"into main (or master). The server runs the gone-branch part of this " +
			"sweep on every boot.\n\n" +
			"The review database is single-owner: while a gitlayers server is " +
			"running, this command refuses to open the database (\"database in " +
			"use\"). Stop the server first, or use it while it runs by joining " +
			"it with `gitlayers -a <addr>`.",
		RunE: func(cmd *cobra.Command, args []string) error {
			// No repo argument, so only the global config file applies (the
			// same rule the mcp command follows).
			cfg, err := config.Load("")
			if err != nil {
				return err
			}
			// Same database tiers as the mcp command: --db > config [db].path >
			// GITLAYERS_DB > the store default (~/.gitlayers/gitlayers-v2.db).
			dbPath := flagString(cmd, "db")
			if dbPath == "" {
				dbPath = cfg.DB.Path
			}
			if dbPath == "" {
				dbPath, err = server.DefaultStorePath()
				if err != nil {
					return err
				}
			}
			live, _ := cmd.Flags().GetBool("live")
			merged, _ := cmd.Flags().GetBool("merged")
			return runSweep(cmd.OutOrStdout(), dbPath, live, merged)
		},
	}
	sweepCmd.Flags().String("db", "", "SQLite database file (default: config [db].path, then GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db)")
	sweepCmd.Flags().Bool("live", false, "perform the sweep (the default is a dry run that only reports)")
	sweepCmd.Flags().Bool("merged", false, "also sweep branches that exist but are fully merged into main/master")

	pruneCmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete old pipeline runs under the retention policy",
		Long: "Apply the pipeline-run retention policy: keep the newest --keep runs " +
			"per project and every run created within the last --days days, delete " +
			"the rest. Summaries and diagrams of deleted runs cascade away with " +
			"them; comment history always survives (comments detach from the run, " +
			"keeping their text). Review events are session-scoped and are never " +
			"pruned.\n\n" +
			"The default is a dry run: per-project candidate counts are printed, " +
			"nothing is deleted. Pass --live to perform the prune. --vacuum runs " +
			"VACUUM after a live prune to reclaim disk space and reports the " +
			"database size before and after. The server applies the same policy " +
			"(20 runs / 30 days) on every boot and after every run finishes.\n\n" +
			"The review database is single-owner: while a gitlayers server is " +
			"running, this command refuses to open the database (\"database in " +
			"use\"). Stop the server first, or use it while it runs by joining " +
			"it with `gitlayers -a <addr>`.",
		RunE: func(cmd *cobra.Command, args []string) error {
			// No repo argument, so only the global config file applies (the
			// same rule the sweep command follows).
			cfg, err := config.Load("")
			if err != nil {
				return err
			}
			// Same database tiers as the sweep command: --db > config
			// [db].path > GITLAYERS_DB > the store default.
			dbPath := flagString(cmd, "db")
			if dbPath == "" {
				dbPath = cfg.DB.Path
			}
			if dbPath == "" {
				dbPath, err = server.DefaultStorePath()
				if err != nil {
					return err
				}
			}
			live, _ := cmd.Flags().GetBool("live")
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			keep, _ := cmd.Flags().GetInt("keep")
			days, _ := cmd.Flags().GetInt("days")
			vacuum, _ := cmd.Flags().GetBool("vacuum")
			if !dryRun {
				live = true
			}
			if keep <= 0 && days <= 0 {
				return errors.New("--keep and --days are both non-positive: that would delete every pipeline run; refusing")
			}
			return runPrune(cmd.OutOrStdout(), dbPath, live, keep, days, vacuum)
		},
	}
	pruneCmd.Flags().String("db", "", "SQLite database file (default: config [db].path, then GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db)")
	pruneCmd.Flags().Bool("dry-run", true, "report what would be deleted without touching the database (the default)")
	pruneCmd.Flags().Bool("live", false, "perform the prune (overrides --dry-run)")
	pruneCmd.Flags().Int("keep", server.DefaultRunKeep, "always keep the newest N runs per project")
	pruneCmd.Flags().Int("days", server.DefaultRunDays, "additionally keep runs created within the last D days")
	pruneCmd.Flags().Bool("vacuum", false, "after a live prune, VACUUM the database and report its size before/after")

	doctorCmd := &cobra.Command{
		Use:   "doctor [<repo>]",
		Short: "One-shot health report: config, database, harnesses, server, environment",
		Long: "Check the local gitlayers setup and print one PASS/FAIL line per check\n" +
			"with a fix hint for every failure. Checks: config files (global + project\n" +
			"when <repo> is given, with the effective harness/model per pass), the\n" +
			"review database (migration state, single-owner lock, size), the\n" +
			"pass harnesses on PATH, the running server (/api/health), and the\n" +
			"environment (git, ~/.gitlayers permissions). Exits 0 only when every\n" +
			"check passes.\n\n" +
			"The database check opens the resolved store (--db > config [db].path >\n" +
			"GITLAYERS_DB > ~/.gitlayers/gitlayers-v2.db) and closes it again; while\n" +
			"a gitlayers server owns the database the check reports the holder's\n" +
			"pid and the join hint instead.",
		Args: cobra.MaximumNArgs(1),
		// The report itself is the error output; a failed doctor exits 1
		// through errSilent without cobra's usage dump after it.
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var repo string
			if len(args) == 1 {
				abs, err := filepath.Abs(args[0])
				if err != nil {
					return fmt.Errorf("resolve repo path: %w", err)
				}
				repo = abs
			}
			return runDoctor(cmd, cmd.OutOrStdout(), repo)
		},
	}
	doctorCmd.Flags().String("db", "", "SQLite database file (default: config [db].path, then GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db)")
	doctorCmd.Flags().StringP("addr", "a", defaultAddr, "address of the running gitlayers server")

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Summarize the running server: projects, branches, latest runs, unresolved comments",
		Long: "Read-only overview of the running gitlayers server: its version plus,\n" +
			"per project, the registered path, branch(es) with their last-seen times,\n" +
			"the latest pipeline run (state, created/finished times) and the\n" +
			"unresolved comment count — the same state the web UI shows. Use --json\n" +
			"for machine-readable output. With no server running it fails with the\n" +
			"start hint instead.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// No repo argument, so only the global config file applies (the
			// same rule the sweep/prune/mcp commands follow).
			cfg, err := config.Load("")
			if err != nil {
				return err
			}
			addr := resolveAddr(cmd, &cfg)
			asJSON, _ := cmd.Flags().GetBool("json")
			return runStatus(cmd.Context(), cmd.OutOrStdout(), addr, asJSON)
		},
	}
	statusCmd.Flags().StringP("addr", "a", defaultAddr, "address of the running gitlayers server")
	statusCmd.Flags().Bool("json", false, "output raw JSON")

	rootCmd.AddCommand(mcpCmd, stopCmd, initCmd, layersCmd, findingsCmd, commentsCmd, sweepCmd, pruneCmd, doctorCmd, statusCmd)
	return rootCmd
}

// runSweep opens the review database and runs one branch sweep pass. The
// server's gone-branch rules apply (ref missing or repo directory gone);
// with merged the merged-but-present branches join the candidates. Without
// live the sweep is a dry run: candidates are reported, nothing deleted.
// addServeFlags registers the flags that control serving a repo. The root
// browser command and `gitlayers app` share them.
func addServeFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("addr", "a", defaultAddr, "address to listen on")
	cmd.Flags().Bool("allow-remote", false, "allow binding a non-loopback address (the local server has no authentication)")
	cmd.Flags().String("db", "", "SQLite database file (default: config [db].path, then GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db)")
	cmd.Flags().Bool("open", false, "open browser automatically (opt-in; default is silent)")
	cmd.Flags().String("layers-json", "", "layer grouping JSON (layers-output.json) — groups the diff into capability layers")
	cmd.Flags().String("findings-json", "", "findings JSON (findings-output.json) — findings, diagrams and blast radius")
	cmd.Flags().String("base", "", "base ref or range to review (e.g. main...HEAD) instead of the working tree")
	cmd.Flags().Bool("generate-layers", true, "generate layers and findings with the AI pipeline in the background when a review is opened or joined; skipped when a run for the current diff already exists (--generate-layers=false disables)")
	cmd.Flags().Bool("clear-cache", false, "delete cached review artifacts (generated JSONs, run snapshots, pipeline state) before serving")
	cmd.Flags().String("layers-bin", "", "harness CLI for the fast layering pass (default: LAYERS_BIN or --bin)")
	cmd.Flags().String("layers-model", "", "model id for the fast layering pass (default: LAYERS_MODEL or --model)")
	cmd.Flags().String("describe-bin", "", "harness CLI for the summaries & diagrams pass (default: DESCRIBE_BIN or --bin)")
	cmd.Flags().String("describe-model", "", "model id for the summaries & diagrams pass (default: DESCRIBE_MODEL or --model)")
	cmd.Flags().String("security-bin", "", "harness CLI for the security pass (default: SECURITY_BIN or --bin)")
	cmd.Flags().String("security-model", "", "model id for the security pass (default: SECURITY_MODEL or --model)")
	cmd.Flags().String("review-bin", "", "harness CLI for the strict review pass (default: REVIEW_BIN or --bin)")
	cmd.Flags().String("review-model", "", "model id for the strict review pass (default: REVIEW_MODEL or --model)")
	cmd.Flags().String("diagrams-bin", "", "harness CLI for the diagrams pass (default: DIAGRAMS_BIN or --bin)")
	cmd.Flags().String("diagrams-model", "", "model id for the diagrams pass (default: DIAGRAMS_MODEL or --model)")
	cmd.Flags().String("reasoning", "", "reasoning effort for all passes (default: REASONING or harness default; agy --effort, codex -c model_reasoning_effort)")
	addSecondOpinionFlags(cmd)
}

// serveHooks changes what serving a repo does around the running server:
// the browser command opens a browser, the app command hands the ready
// URL to its window.
type serveHooks struct {
	open    bool
	onReady func(url string)
	// onShutdownStep reports what a graceful shutdown is doing.
	onShutdownStep func(step string)
}

// serveRepo loads the repo's config and flags, then serves it until ctx ends.
func serveRepo(ctx context.Context, cmd *cobra.Command, repo string, hooks serveHooks) error {
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return fmt.Errorf("resolve repo path: %w", err)
	}
	cfg, err := config.Load(absRepo)
	if err != nil {
		return err
	}
	addr := resolveAddr(cmd, &cfg)
	layersJSON, _ := cmd.Flags().GetString("layers-json")
	findingsJSON, _ := cmd.Flags().GetString("findings-json")
	baseRef, _ := cmd.Flags().GetString("base")
	generate, _ := cmd.Flags().GetBool("generate-layers")
	clearCache, _ := cmd.Flags().GetBool("clear-cache")
	dbPath := flagString(cmd, "db")
	if dbPath == "" {
		dbPath = cfg.DB.Path
	}
	// Validate the options once at startup; every later pipeline run
	// re-reads config so saved settings apply without a restart.
	if _, err := pipelineOptions(cmd, &cfg); err != nil {
		return err
	}
	resolveOptions := func() (layergen.Options, error) {
		fresh, err := config.Load(absRepo)
		if err != nil {
			return layergen.Options{}, err
		}
		return pipelineOptions(cmd, &fresh)
	}
	allowRemote, _ := cmd.Flags().GetBool("allow-remote")
	return runServer(ctx, cmd.OutOrStdout(), addr, repo, hooks.open, layersJSON, findingsJSON, baseRef, generate, clearCache, dbPath, allowRemote, resolveOptions, hooks.onReady, hooks.onShutdownStep)
}

func runSweep(stdout io.Writer, dbPath string, live, merged bool) error {
	db, err := store.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open review store: %w", err)
	}
	defer db.Close()

	swept, err := server.SweepBranches(db, server.SweepOptions{Live: live, IncludeMerged: merged})
	if err != nil {
		return err
	}
	for _, result := range swept {
		if live {
			fmt.Fprintf(stdout, "%s\n", result)
			continue
		}
		fmt.Fprintf(stdout, "would sweep %s %s: %d runs, %d sessions, %d comments kept\n",
			result.ProjectPath, result.Branch, result.Runs, result.Sessions, result.CommentsKept)
	}
	switch {
	case len(swept) == 0:
		fmt.Fprintln(stdout, "nothing to sweep")
	case !live:
		fmt.Fprintf(stdout, "%d branch(es) would be swept; rerun with --live to delete\n", len(swept))
	}
	return nil
}

// runPrune opens the review database and applies the run retention policy
// (keep --keep newest per project, plus anything newer than --days days).
// Without live it is a dry run: per-project candidate counts print, nothing
// is written. With --vacuum after a live prune, the database is VACUUMed to
// reclaim the space the deleted rows freed; the write-ahead log is
// checkpointed before each size measurement so the reported bytes describe
// the file on disk, not pending WAL pages.
func runPrune(stdout io.Writer, dbPath string, live bool, keep, days int, vacuum bool) error {
	db, err := store.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open review store: %w", err)
	}
	defer db.Close()

	var sizeBefore int64 = -1
	if live && vacuum {
		checkpointWAL(db)
		sizeBefore = dbFileSize(dbPath)
	}

	results, err := server.PrunePipelineRuns(db, server.PruneOptions{
		Live:   live,
		Policy: server.RetentionPolicy{Keep: keep, Days: days},
		Now:    time.Now(),
	})
	if err != nil {
		return err
	}
	var total int64
	for _, result := range results {
		total += result.Pruned
		if result.Pruned == 0 {
			continue
		}
		if live {
			fmt.Fprintf(stdout, "%s\n", result)
			continue
		}
		fmt.Fprintf(stdout, "would prune %s: %d of %d run(s) deleted, %d kept\n",
			result.ProjectPath, result.Pruned, result.Runs, result.Kept)
	}
	switch {
	case len(results) == 0:
		fmt.Fprintln(stdout, "no projects with pipeline runs")
	case total == 0:
		fmt.Fprintln(stdout, "nothing to prune")
	case !live:
		fmt.Fprintf(stdout, "%d run(s) would be pruned; rerun with --live to delete\n", total)
	case vacuum:
		checkpointWAL(db)
		if err := db.Vacuum(); err != nil {
			return fmt.Errorf("vacuum review store: %w", err)
		}
		checkpointWAL(db)
		sizeAfter := dbFileSize(dbPath)
		fmt.Fprintf(stdout, "vacuumed %s: %s -> %s\n", dbPath, formatBytes(sizeBefore), formatBytes(sizeAfter))
	}
	return nil
}

// checkpointWAL folds the write-ahead log back into the database file so a
// size measurement reflects real content instead of pending WAL pages.
func checkpointWAL(db *store.DB) {
	_ = db.Checkpoint()
}

// dbFileSize reports the database file's size in bytes, or -1 when it
// cannot be stated (the caller prints "unknown").
func dbFileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return st.Size()
}

// formatBytes renders a byte count for the prune/vacuum report.
func formatBytes(n int64) string {
	if n < 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d bytes", n)
}

// runInit writes the default config file: the global one under $HOME with
// -g (repo argument ignored), otherwise the project one inside a git
// repository. The write itself is config.WriteDefault's "never overwrite
// user changes" contract; a successful write prints the path.
func runInit(stdout io.Writer, global bool, force bool, args []string) error {
	var target string
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolve home directory: %w", err)
		}
		target = filepath.Join(legacy.DotDir(home), "config.toml")
	} else {
		repo := "."
		if len(args) == 1 {
			repo = args[0]
		}
		absRepo, err := filepath.Abs(repo)
		if err != nil {
			return fmt.Errorf("resolve repo path: %w", err)
		}
		if err := checkGitRepo(absRepo); err != nil {
			return err
		}
		target = filepath.Join(legacy.DotDir(absRepo), "config.toml")
	}
	written, err := config.WriteDefault(target, force)
	if err != nil {
		return err
	}
	if written {
		fmt.Fprintf(stdout, "wrote %s\n", target)
	}
	return nil
}

// checkGitRepo refuses to init a project config outside a git repository,
// letting git itself decide via `git rev-parse --git-dir` (the same way the
// rest of the CLI relies on existing repos).
func checkGitRepo(dir string) error {
	if _, err := proc.Run(context.Background(), "git", []string{"-C", dir, "rev-parse", "--git-dir"}, proc.Options{}); err != nil {
		return fmt.Errorf("%s is not a git repository; a project config belongs inside one — run `git init` first, or use -g to write the global config", dir)
	}
	return nil
}

// runServer serves repoPath, or joins the server already listening on addr.
// onReady (optional) receives the project URL once it is printed and the
// server accepts connections.
func runServer(ctx context.Context, stdout io.Writer, addr string, repoPath string, open bool, layersJSON string, findingsJSON string, baseRef string, generate bool, clearCache bool, dbPath string, allowRemote bool, genOpts func() (layergen.Options, error), onReady func(url string), onShutdownStep func(step string)) error {
	// Bind enforcement: the local server has no authentication — it reads
	// repo diffs and applies review fixes — so a non-loopback bind is only
	// allowed when explicitly requested with --allow-remote.
	loopback, err := isLoopbackBind(addr)
	if err != nil {
		return err
	}
	if !loopback {
		if !allowRemote {
			return fmt.Errorf("refusing to bind %s: not a loopback address. The local server has no authentication; serve on a loopback address (default %s) or pass --allow-remote to accept the risk", addr, defaultAddr)
		}
		fmt.Fprintf(stdout, "WARNING: serving on %s — non-loopback bind with no authentication: anyone who can reach this address can read your repos and apply review fixes\n", addr)
	}

	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return fmt.Errorf("resolve repo path: %w", err)
	}

	// --clear-cache wipes the generated JSONs, per-run snapshots, and the
	// persisted pipeline state before anything reads them, so this process
	// serves (and regenerates) from scratch. Explicit --layers-json /
	// --findings-json files are the user's own and are never touched.
	if clearCache {
		if err := clearReviewCache(defaultLayersDir(absRepo), layergen.DefaultStatePath(absRepo)); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "cleared cached review artifacts for %s\n", absRepo)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		project, joinErr := registerProject(ctx, addr, absRepo, generate)
		if joinErr != nil {
			return fmt.Errorf("listen on %s: %w; join existing server: %v", addr, err, joinErr)
		}
		printProject(stdout, addr, project, open)
		notifyReady(onReady, addr, project.ID)
		defer startReport(ctx, stdout, addr, project.ID)()
		return heartbeatLoop(ctx, addr, project.ID)
	}

	opts := []server.Option{}
	// Previous artifacts in the default dir are served until fresh ones
	// land (plain `gitlayers <repo>` regenerates in the background).
	// Explicit flags always win.
	explicitFlags := layersJSON != "" || findingsJSON != ""
	if !explicitFlags {
		outDir := defaultLayersDir(absRepo)
		if p := filepath.Join(outDir, "layers-output.json"); fileExists(p) {
			layersJSON = p
		}
		if p := filepath.Join(outDir, "findings-output.json"); fileExists(p) {
			findingsJSON = p
		}
	}
	if layersJSON != "" {
		opts = append(opts, server.WithLayersJSON(layersJSON))
	}
	if findingsJSON != "" {
		opts = append(opts, server.WithFindingsJSON(findingsJSON))
	}
	if baseRef != "" {
		opts = append(opts, server.WithBaseRef(baseRef))
	}
	opts = append(opts, server.WithPipelineOptionsFunc(genOpts))
	// Automatic generation on open/join follows --generate-layers.
	opts = append(opts, server.WithAutoGenerate(generate))
	// The server owns the SQLite database: flag > config [db].path, else the
	// store's own tiers (GITLAYERS_DB, then ~/.gitlayers/gitlayers-v2.db).
	opts = append(opts, server.WithDBPath(dbPath))
	opts = append(opts, server.WithShutdownProgress(onShutdownStep))
	app, err := server.New(absRepo, opts...)
	if err != nil {
		listener.Close()
		return fmt.Errorf("start gitlayers: %w", err)
	}

	// Graceful shutdown: the first SIGINT/SIGTERM cancels the serve context
	// — pipelines stop (layergen kills each harness process group), in-flight
	// HTTP drains, the store closes with a WAL checkpoint, and the pid entry
	// is removed. A second signal exits immediately.
	serveCtx, cancelServe := context.WithCancel(ctx)
	defer cancelServe()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		sig := <-signals
		fmt.Fprintf(stdout, "shutting down (%v)…\n", sig)
		cancelServe()
		second := <-signals
		fmt.Fprintf(os.Stderr, "gitlayers: second signal (%v) — exiting immediately\n", second)
		os.Exit(128 + int(second.(syscall.Signal)))
	}()

	// Plain `gitlayers <repo>` (no JSON flags) triggers background
	// generation of all four passes; the UI shows per-pass generating
	// states meanwhile. Explicit flags skip the auto-run; joining processes
	// never trigger the pipeline (only the owning process).
	project := projectResponse{ID: projectID(absRepo), RepoPath: absRepo, Repo: filepath.Base(absRepo)}
	// startPipeline launches the background AI run, printing what happened.
	// An empty review scope starts nothing: the UI simply shows the diff
	// with no generation states.
	// The same automatic entry point the UI's open and join paths use: it
	// skips empty diffs and any diff that already has a run.
	// The note prints under the header; progress and results follow from
	// startReport.
	var pipelineNote string
	// The server names the project; the hash above only stands in if the
	// lookup finds nothing.
	if id := app.ProjectIDFor(absRepo); id != "" {
		project.ID = id
	}
	startPipeline := func() {
		_, err := app.AutoGenerate(serveCtx, project.ID)
		switch {
		case errors.Is(err, layergen.ErrEmptyDiff):
			pipelineNote = "No differences to review — skipping the AI pipeline."
		case err != nil:
			pipelineNote = fmt.Sprintf("Could not start the AI pipeline: %v", err)
		}
	}
	if generate && (!explicitFlags || layersJSON == "") {
		startPipeline()
	}

	pidPath := pidFilePath()
	if err := appendPIDFile(pidPath, os.Getpid(), addr); err != nil {
		listener.Close()
		app.Close()
		return fmt.Errorf("write pid file: %w", err)
	}

	printProject(stdout, listener.Addr().String(), project, open)
	notifyReady(onReady, listener.Addr().String(), project.ID)
	if pipelineNote != "" {
		fmt.Fprintf(stdout, "  %s\n", pipelineNote)
	}
	// Stops and waits on return, so nothing writes to stdout afterwards.
	defer startReport(serveCtx, stdout, listener.Addr().String(), project.ID)()

	// Keep this project alive: the server expires projects whose CLI
	// process stopped heartbeating, so the owner heartbeats like joiners.
	// When the project is closed from the UI this stops and the process
	// keeps hosting the server for any remaining projects.
	go func() {
		if err := heartbeatLoop(serveCtx, listener.Addr().String(), project.ID); err != nil {
			fmt.Fprintf(stdout, "owner heartbeat stopped (%v) — hosting server for remaining projects\n", err)
		}
	}()

	// Shutdown order matters: drain (ServeWithShutdown also cancels the
	// pipelines and waits for their terminal run-row writes), then close
	// the store — the WAL checkpoint happens on close — and only then drop
	// the pid entry, so the next start never races the checkpoint.
	serveErr := app.ServeWithShutdown(serveCtx, listener)
	if onShutdownStep != nil {
		onShutdownStep("Saving review data")
	}
	if err := app.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "gitlayers: close review store: %v\n", err)
	}
	removePIDEntry(pidPath, os.Getpid())
	return serveErr
}

func runLayers(ctx context.Context, stdout io.Writer, absRepo string, baseRef string, outDir string, passOpts layergen.Options) error {
	passOpts.RepoPath = absRepo
	passOpts.BaseRef = baseRef
	passOpts.OutDir = outDir
	passOpts.Progress = func(msg string) { fmt.Fprintln(stdout, msg) }
	// Temporary QALAMIO-80 debug aid: GITLAYERS_PASS_LOGS=1 streams the
	// raw harness stdout of every pass (the CI-style pass logs) to stderr.
	if os.Getenv("GITLAYERS_PASS_LOGS") != "" {
		passOpts.OnPassLog = func(pass layergen.PassName, chunk string) {
			fmt.Fprintf(os.Stderr, "===== pass log: %s =====\n%s", pass, chunk)
		}
	}
	outcome, err := layergen.Generate(ctx, passOpts)
	if errors.Is(err, layergen.ErrEmptyDiff) {
		fmt.Fprintln(stdout, "no differences to review — nothing to generate")
		return nil
	}
	res := outcome.Result
	if err != nil {
		printPassTimings(stdout, outcome.Passes)
		if res.LayersPath != "" {
			fmt.Fprintf(stdout, "layers ready, but a later pass failed: %v\n", err)
			fmt.Fprintf(stdout, "serve with:\n  gitlayers %s --layers-json %s\n", absRepo, res.LayersPath)
			return errSilent
		}
		return err
	}
	fmt.Fprintf(stdout, "generated:\n  %s\n  %s\n  %s\n  %s\n", res.LayersPath, res.SecurityPath, res.ReviewPath, res.FindingsPath)
	printPassTimings(stdout, outcome.Passes)
	fmt.Fprintf(stdout, "serve with:\n  gitlayers %s --layers-json %s --findings-json %s\n", absRepo, res.LayersPath, res.FindingsPath)
	return nil
}

// printPassTimings reports how fast each pipeline step generated.
func printPassTimings(stdout io.Writer, passes []layergen.PassState) {
	fmt.Fprintln(stdout, "pass timings:")
	for _, ps := range passes {
		fmt.Fprintf(stdout, "  %-8s %-7s %s (%s · %s)\n",
			ps.Name, ps.Status, layergen.FormatDuration(time.Duration(ps.DurationMs)*time.Millisecond), ps.Harness, ps.Model)
	}
}

// defaultLayersDir keeps generated review artifacts out of the repo they
// describe (a layers-output.json inside the repo would join its own diff).
func defaultLayersDir(absRepo string) string {
	return filepath.Join(legacy.Dir(homeDataDir()), "layers", legacyProjectID(absRepo))
}

// clearReviewCache deletes the cached review artifacts for a repo: the
// generated JSONs and per-run snapshots under the artifact directory, plus
// the persisted pipeline state in the repo's git storage. Missing paths
// are fine (a fresh repo has no cache); explicit --layers-json /
// --findings-json / --out files are the user's own and are never touched.
func clearReviewCache(paths ...string) error {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return fmt.Errorf("clear cache %s: %w", p, err)
		}
	}
	return nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// ---- reading review data back (findings + comments) ----

type apiFinding struct {
	ID       string   `json:"id"`
	Severity string   `json:"severity"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Status   string   `json:"status"`
	Labels   []string `json:"labels"`
	LayerID  int      `json:"layerId"`
}

type apiComment struct {
	ID        string `json:"id"`
	FilePath  string `json:"filePath"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Body      string `json:"body"`
	Resolved  bool   `json:"resolved"`
}

func fetchJSON(ctx context.Context, addr string, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s%s", addr, path), nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach gitlayers at %s (start one with: gitlayers <repo>): %w", addr, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("GET %s returned %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

var severityRank = map[string]int{"critical": 0, "major": 1, "minor": 2, "trivial": 3}

func runFindings(ctx context.Context, stdout io.Writer, addr string, absRepo string, severity string, asJSON bool) error {
	var payload struct {
		Findings []apiFinding `json:"findings"`
	}
	path := "/api/projects/" + projectID(absRepo) + "/change-stack/overview"
	if err := fetchJSON(ctx, addr, path, &payload); err != nil {
		return err
	}

	want := map[string]bool{}
	for _, s := range strings.Split(severity, ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			if _, ok := severityRank[s]; !ok {
				return fmt.Errorf("unknown severity %q (use critical, major, minor, trivial)", s)
			}
			want[s] = true
		}
	}
	findings := payload.Findings
	if len(want) > 0 {
		findings = nil
		for _, f := range payload.Findings {
			if want[f.Severity] {
				findings = append(findings, f)
			}
		}
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(findings)
	}

	if len(findings) == 0 {
		fmt.Fprintln(stdout, "no findings match (is the server running with --findings-json?)")
		return nil
	}
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.Severity]++
	}
	fmt.Fprintf(stdout, "%d findings", len(findings))
	for _, sev := range []string{"critical", "major", "minor", "trivial"} {
		if counts[sev] > 0 {
			fmt.Fprintf(stdout, ", %d %s", counts[sev], sev)
		}
	}
	fmt.Fprintln(stdout)
	for rank := 0; rank < 4; rank++ {
		for _, f := range findings {
			if severityRank[f.Severity] != rank {
				continue
			}
			fmt.Fprintf(stdout, "\n[%s] %s:%d  %s — %s\n", strings.ToUpper(f.Severity), f.File, f.Line, f.ID, f.Title)
			if f.Detail != "" {
				fmt.Fprintf(stdout, "    %s\n", f.Detail)
			}
			meta := []string{}
			if f.Status != "" {
				meta = append(meta, "status: "+f.Status)
			}
			if len(f.Labels) > 0 {
				meta = append(meta, "labels: "+strings.Join(f.Labels, ", "))
			}
			if f.LayerID != 0 {
				meta = append(meta, fmt.Sprintf("layer %d", f.LayerID))
			}
			if len(meta) > 0 {
				fmt.Fprintf(stdout, "    (%s)\n", strings.Join(meta, "; "))
			}
		}
	}
	return nil
}

func runComments(ctx context.Context, stdout io.Writer, addr string, absRepo string, asJSON bool) error {
	base := "/api/projects/" + projectID(absRepo)
	var sessions []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		CreatedAt string `json:"createdAt"`
	}
	if err := fetchJSON(ctx, addr, base+"/sessions", &sessions); err != nil {
		return err
	}
	if len(sessions) == 0 {
		return fmt.Errorf("no review sessions for this repo yet — comment in the UI first")
	}
	latest := sessions[0]
	for _, s := range sessions[1:] {
		if s.CreatedAt > latest.CreatedAt {
			latest = s
		}
	}

	var payload struct {
		SessionID string       `json:"sessionId"`
		Comments  []apiComment `json:"comments"`
	}
	if err := fetchJSON(ctx, addr, base+"/sessions/"+latest.ID+"/agent-payload", &payload); err != nil {
		return err
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	unresolved := 0
	for _, c := range payload.Comments {
		if !c.Resolved {
			unresolved++
		}
	}
	fmt.Fprintf(stdout, "session %s: %d comments, %d unresolved\n", payload.SessionID, len(payload.Comments), unresolved)
	for _, c := range payload.Comments {
		state := "open"
		if c.Resolved {
			state = "resolved"
		}
		loc := fmt.Sprintf("%s:%d", c.FilePath, c.StartLine)
		if c.EndLine > c.StartLine {
			loc = fmt.Sprintf("%s:%d-%d", c.FilePath, c.StartLine, c.EndLine)
		}
		fmt.Fprintf(stdout, "\n#%s [%s] %s\n  %s\n", c.ID, state, loc, c.Body)
	}
	return nil
}

func homeDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	return filepath.Join(home, ".local", "share")
}

func registerProject(ctx context.Context, addr string, repoPath string, generateLayers bool) (projectResponse, error) {
	payload, err := json.Marshal(map[string]any{"repoPath": repoPath, "generateLayers": generateLayers})
	if err != nil {
		return projectResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://%s/api/projects", addr), bytes.NewReader(payload))
	if err != nil {
		return projectResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return projectResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(resp.Body)
		return projectResponse{}, fmt.Errorf("POST /api/projects returned %d: %s", resp.StatusCode, body)
	}
	var project projectResponse
	if err := json.NewDecoder(resp.Body).Decode(&project); err != nil {
		return projectResponse{}, err
	}
	return project, nil
}

func heartbeatLoop(ctx context.Context, addr string, projectID string) error {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := heartbeat(ctx, addr, projectID); err != nil {
				return err
			}
		}
	}
}

func heartbeat(ctx context.Context, addr string, projectID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://%s/api/projects/%s/heartbeat", addr, projectID), nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("POST heartbeat returned %d: %s", resp.StatusCode, body)
	}
	return nil
}

func printProject(stdout io.Writer, addr string, project projectResponse, open bool) {
	url := projectURL(addr, project.ID)
	printHeader(stdout, termStyle{doctorColorEnabled(stdout)}, project.RepoPath, gitdiff.Branch(context.Background(), project.RepoPath), url)
	if open {
		openBrowser(url)
	}
}

// projectURL is the review UI entry for one project on the server at addr.
func projectURL(addr string, projectID string) string {
	return fmt.Sprintf("http://%s%s/overview", addr, server.ProjectPath(projectID))
}

func notifyReady(onReady func(url string), addr string, projectID string) {
	if onReady != nil {
		onReady(projectURL(addr, projectID))
	}
}

var openBrowser = browser.Open

// projectID mirrors the server's identity derivation (QALAMIO-50): a
// project is a repo path plus its current git branch, md5(path + NUL +
// branch).
func projectID(absRepo string) string {
	branch := gitdiff.Branch(context.Background(), absRepo)
	sum := md5.Sum([]byte(absRepo + "\x00" + branch))
	return hex.EncodeToString(sum[:])
}

// legacyProjectID is the pre-QALAMIO-50 md5(path) identity — the legacy
// shared artifact directory key only.
func legacyProjectID(absRepo string) string {
	sum := md5.Sum([]byte(absRepo))
	return hex.EncodeToString(sum[:])
}

var pidFilePath = defaultPIDFilePath

func defaultPIDFilePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(legacy.Dir(filepath.Join(home, ".local", "share")), "server.pid")
}

func appendPIDFile(path string, pid int, addr string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	entry := fmt.Sprintf("%d %s\n", pid, addr)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(entry)
	return err
}

type pidEntry struct {
	PID  int
	Addr string
}

func readAllPIDEntries(path string) ([]pidEntry, error) {
	if path == "" {
		return nil, errors.New("no pid file path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []pidEntry
	for _, line := range splitLines(string(data)) {
		parts := splitBy(line, ' ')
		if len(parts) < 1 {
			continue
		}
		pid, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		addr := defaultAddr
		if len(parts) >= 2 && parts[1] != "" {
			addr = parts[1]
		}
		entries = append(entries, pidEntry{PID: pid, Addr: addr})
	}
	if len(entries) == 0 {
		return nil, errors.New("empty pid file")
	}
	return entries, nil
}

func removePIDEntry(path string, pid int) {
	if path == "" {
		return
	}
	entries, err := readAllPIDEntries(path)
	if err != nil {
		return
	}
	var remaining []string
	for _, e := range entries {
		if e.PID != pid {
			remaining = append(remaining, fmt.Sprintf("%d %s", e.PID, e.Addr))
		}
	}
	if len(remaining) == 0 {
		os.Remove(path)
		return
	}
	os.WriteFile(path, []byte(strings.Join(remaining, "\n")+"\n"), 0644)
}

func readPIDFile(path string) (pidEntry, error) {
	entries, err := readAllPIDEntries(path)
	if err != nil {
		return pidEntry{}, err
	}
	return entries[0], nil
}

func isProcessAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	return err == nil
}

func stopServer(stdout io.Writer) error {
	path := pidFilePath()
	if path == "" {
		return errors.New("cannot determine pid file path")
	}
	entries, err := readAllPIDEntries(path)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(stdout, "no gitlayers server is running")
			return nil
		}
		return fmt.Errorf("read pid file: %w", err)
	}

	var alive []pidEntry
	for _, entry := range entries {
		if !isProcessAlive(entry.PID) {
			fmt.Fprintf(stdout, "stale pid %d skipped (not running)\n", entry.PID)
			continue
		}
		alive = append(alive, entry)
	}

	if len(alive) == 0 {
		os.Remove(path)
		fmt.Fprintln(stdout, "stale pid file removed (no live servers)")
		return nil
	}

	for _, entry := range alive {
		proc, err := os.FindProcess(entry.PID)
		if err != nil {
			fmt.Fprintf(stdout, "find process %d: %v\n", entry.PID, err)
			continue
		}
		if err := proc.Signal(syscall.SIGTERM); err != nil {
			fmt.Fprintf(stdout, "SIGTERM to %d: %v\n", entry.PID, err)
			continue
		}
		// Graceful shutdown (pipeline kill + HTTP drain + store checkpoint)
		// is bounded server-side at ~10s; 15s here keeps SIGKILL a true
		// last resort.
		if err := waitExit(proc, 15*time.Second); err != nil {
			fmt.Fprintf(stdout, "server (pid %d) did not exit cleanly, killing\n", entry.PID)
			proc.Signal(syscall.SIGKILL)
		}
		fmt.Fprintf(stdout, "server (pid %d) stopped\n", entry.PID)
	}

	// Each signaled server removes its own entry on graceful exit. Clear
	// the file only when nothing live is left in it — an entry that could
	// not be signaled (or belongs to another live server) must survive.
	remaining, err := readAllPIDEntries(path)
	if err != nil || !anyAlive(remaining) {
		os.Remove(path)
	}
	return nil
}

// anyAlive reports whether any entry's process is still running.
func anyAlive(entries []pidEntry) bool {
	for _, e := range entries {
		if isProcessAlive(e.PID) {
			return true
		}
	}
	return false
}

// waitExit waits until the signaled process is gone or the timeout fires.
// The stop command's target is never a child process, so proc.Wait cannot
// reap it (ECHILD — and the old Wait-based version reported instant
// success); poll liveness instead. The timeout must comfortably cover the
// server's graceful sequence: pipeline kill + up to 5s HTTP drain + run-row
// writes + store checkpoint.
func waitExit(proc *os.Process, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for isProcessAlive(proc.Pid) {
		if !time.Now().Before(deadline) {
			return errors.New("timeout")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

func splitLines(s string) []string {
	var lines []string
	for _, l := range splitBy(s, '\n') {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func splitBy(s string, sep byte) []string {
	var parts []string
	for {
		i := indexOf(s, sep)
		if i < 0 {
			parts = append(parts, s)
			return parts
		}
		parts = append(parts, s[:i])
		s = s[i+1:]
	}
}

func indexOf(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}
