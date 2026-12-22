package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/domehahn/harnessmesh/internal/a2a"
	"github.com/domehahn/harnessmesh/internal/agent"
	"github.com/domehahn/harnessmesh/internal/bridge"
	"github.com/domehahn/harnessmesh/internal/codeintel"
	"github.com/domehahn/harnessmesh/internal/collaboration"
	"github.com/domehahn/harnessmesh/internal/config"
	"github.com/domehahn/harnessmesh/internal/contextpack"
	"github.com/domehahn/harnessmesh/internal/creditguard"
	"github.com/domehahn/harnessmesh/internal/evaluation"
	"github.com/domehahn/harnessmesh/internal/identity"
	"github.com/domehahn/harnessmesh/internal/jobs"
	"github.com/domehahn/harnessmesh/internal/knowledge"
	"github.com/domehahn/harnessmesh/internal/mcp"
	"github.com/domehahn/harnessmesh/internal/mcpgateway"
	"github.com/domehahn/harnessmesh/internal/mcpregistry"
	"github.com/domehahn/harnessmesh/internal/modelrouting"
	"github.com/domehahn/harnessmesh/internal/plugin"
	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/report"
	"github.com/domehahn/harnessmesh/internal/skills"
	"github.com/domehahn/harnessmesh/internal/store"
	appversion "github.com/domehahn/harnessmesh/internal/version"
	"github.com/domehahn/harnessmesh/internal/workflow"
)

var version = appversion.Version

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "collaborate":
		err = collaborate(os.Args[2:])
	case "space":
		err = spaceCmd(os.Args[2:])
	case "channel":
		err = channelCmd(os.Args[2:])
	case "thread":
		err = threadCmd(os.Args[2:])
	case "inbox":
		err = inboxCmd(os.Args[2:])
	case "subscriptions":
		err = subscriptionsCmd(os.Args[2:])
	case "decide":
		err = decideCmd(os.Args[2:])
	case "change":
		err = changeCmd(os.Args[2:])
	case "mcp":
		err = mcpCmd(os.Args[2:])
	case "code":
		err = codeCmd(os.Args[2:])
	case "bridge":
		err = bridgeCmd(os.Args[2:])
	case "provider":
		err = providerCmd(os.Args[2:])
	case "peer":
		err = peerCmd(os.Args[2:])
	case "agents":
		err = agentsCmd(os.Args[2:])
	case "plugins":
		err = pluginsCmd(os.Args[2:])
	case "skills":
		err = skillsCmd(os.Args[2:])
	case "marketplace":
		err = marketplaceCmd(os.Args[2:])
	case "session":
		err = sessionCmd(os.Args[2:])
	case "findings":
		err = findingsCmd(os.Args[2:])
	case "evidence":
		err = evidenceCmd(os.Args[2:])
	case "knowledge":
		err = knowledgeCmd(os.Args[2:])
	case "jobs":
		err = jobsCmd(os.Args[2:])
	case "postgres":
		err = postgresCmd(os.Args[2:])
	case "tenant":
		err = tenantCmd(os.Args[2:])
	case "config":
		err = configCmd(os.Args[2:])
	case "integrate":
		err = integrateCmd(os.Args[2:])
	case "smoke-test":
		err = smokeTestCmd(os.Args[2:])
	case "switchyard":
		err = switchyardCmd(os.Args[2:])
	case "doctor":
		err = doctor(os.Args[2:])
	case "agent-platform":
		err = agentPlatformCmd(os.Args[2:])
	case "eval":
		err = evalCmd(os.Args[2:])
	case "print-config":
		err = printConfig(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println(version)
		return
	case "help", "-h", "--help":
		usage()
		return
	default:
		usage()
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `HarnessMesh v%s - persistent multi-agent collaboration fabric for AI coding harnesses

Usage:
  harnessmesh collaborate --task "..." [options]
  harnessmesh space <list|show|create|pause|resume|stop> [options]
  harnessmesh channel <list|create|show> [options]
  harnessmesh thread <list|show|reply> [options]
  harnessmesh inbox list --space <id> [options]
  harnessmesh subscriptions <list|add|remove> [options]
  harnessmesh decide <list|propose|accept> [options]
  harnessmesh change <create|list|show|prepare|verify|evidence|gate|commit|abort> [options]
  harnessmesh integrate <antigravity|chatgpt|codex-provider> [--config <path>] [--repo <path>] [--dry-run]
  harnessmesh mcp serve [--repo <path>] [--config <path>] [--session <id>] [--caller <name>] [--endpoint <path>]
  harnessmesh mcp registry <list|validate|check> [options]
  harnessmesh code <search|impact|impact-pilot> [--repo <path>] [options]
  harnessmesh mcp install <claude|codex|antigravity|copilot> [--scope <project|user>]
  harnessmesh bridge serve [--repo <path>] [--config <path>] [--caller <name>] [--listen <addr>]
  harnessmesh provider serve [--config <path>] [--listen <addr>] [--token <token>]
  harnessmesh provider doctor [--config <path>]
  harnessmesh peer converse --message "..." [--peer <name>] [--outcome <type>] [options]
  harnessmesh peer ask --peer <name> --question "..." [options]
  harnessmesh peer review --peer <name> [options]
  harnessmesh peer status --session <id>
  harnessmesh agents <list|show <name>>
  harnessmesh plugins <list|validate> [--dir <path>] [--json]
  harnessmesh skills <list|select|plan|explain|propose|probe> [--root <path>] [--context <text>] [--skill <name>] [--json]
  harnessmesh marketplace <search|import|source|install|approve|activate|deactivate|update|rollback|uninstall> [options]
  harnessmesh session <list|show|messages|resume|stop> [options]
  harnessmesh findings <session-id> [--json]
	harnessmesh evidence <session-id> [--json]
	harnessmesh knowledge <search|import|remember|stats|compact|verify|index|export|restore|rotate-key|watch> [options]
  harnessmesh jobs <submit|list|webhook> [options]
  harnessmesh postgres migrate --dsn <postgres-dsn>
  harnessmesh tenant <create|member|key> [options]
  harnessmesh config <validate|migrate|print> [options]
  harnessmesh switchyard <doctor|routes|config validate> [options]
  harnessmesh smoke-test antigravity-codex [--config <path>]
  harnessmesh doctor [--config <path>]
  harnessmesh agent-platform <doctor|eval-export> [--config <path>] [options]
  harnessmesh eval compare --baseline <path> --candidate <path>
  harnessmesh eval export --dataset <path> [--format deepeval|golden] [--min-score <float>] [--out <path>]
  harnessmesh print-config [--config <path>]
  harnessmesh version

Run 'harnessmesh <command> --help' for details on a specific command.
`, version)
}

func agentPlatformCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh agent-platform <doctor|eval-export> [--config <path>]")
	}
	if args[0] == "eval-export" {
		return evalExportCmd(args[1:])
	}
	if args[0] != "doctor" {
		return errors.New("usage: harnessmesh agent-platform <doctor|eval-export> [--config <path>]")
	}
	fs := flag.NewFlagSet("agent-platform doctor", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	status := map[string]any{"a2a": map[string]any{"enabled": cfg.AgentPlatform.A2A.Enabled, "listen": cfg.AgentPlatform.A2A.Listen, "token_env": cfg.AgentPlatform.A2A.TokenEnv}, "evaluation": map[string]any{"enabled": cfg.AgentPlatform.Evaluation.Enabled, "min_score": cfg.AgentPlatform.Evaluation.MinScore}, "durable_workflows": map[string]any{"provider": cfg.AgentPlatform.Durable.Provider}, "memory": map[string]any{"enabled": cfg.AgentPlatform.Memory.Enabled, "provider": cfg.AgentPlatform.Memory.Provider}, "browser": map[string]any{"enabled": cfg.AgentPlatform.Browser.Enabled, "provider": cfg.AgentPlatform.Browser.Provider, "approval_required": cfg.AgentPlatform.Browser.RequireApproval}, "llm_gateway": map[string]any{"enabled": cfg.AgentPlatform.LLMGateway.Enabled, "provider": cfg.AgentPlatform.LLMGateway.Provider}, "voice": map[string]any{"enabled": cfg.AgentPlatform.Voice.Enabled, "provider": cfg.AgentPlatform.Voice.Provider}}
	raw, _ := json.MarshalIndent(status, "", "  ")
	fmt.Println(string(raw))
	return nil
}

func evalCmd(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "export":
			return evalExportCmd(args[1:])
		case "compare":
			return evalCompareCmd(args[1:])
		}
	}
	return errors.New("usage: harnessmesh eval <export|compare> [options]")
}

func evalCompareCmd(args []string) error {
	fs := flag.NewFlagSet("eval compare", flag.ContinueOnError)
	basePath := fs.String("baseline", "", "baseline runs JSONL file")
	candPath := fs.String("candidate", "", "candidate runs JSONL file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *basePath == "" || *candPath == "" || fs.NArg() != 0 {
		return errors.New("usage: harnessmesh eval compare --baseline <path> --candidate <path>")
	}
	load := func(path string) ([]evaluation.Run, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return evaluation.LoadRunsJSONL(f)
	}
	baseline, err := load(*basePath)
	if err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	candidate, err := load(*candPath)
	if err != nil {
		return fmt.Errorf("candidate: %w", err)
	}
	report, err := evaluation.ComparePaired(baseline, candidate)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func evalExportCmd(args []string) error {
	fs := flag.NewFlagSet("eval export", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	datasetPath := fs.String("dataset", "", "path to input runs JSONL file (defaults to agent_platform.evaluation.dataset_path)")
	format := fs.String("format", "deepeval", "export format (deepeval or golden)")
	minScore := fs.Float64("min-score", 0, "minimum score threshold for golden trace export")
	outPath := fs.String("out", "", "optional output file path (defaults to stdout)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	normFormat := strings.ToLower(strings.TrimSpace(*format))
	if normFormat != "deepeval" && normFormat != "golden" {
		return fmt.Errorf("unsupported eval export format %q (expected deepeval or golden)", *format)
	}
	inPath := strings.TrimSpace(*datasetPath)
	scoreThreshold := *minScore
	if cfg, err := loadConfigOrDefault(*configPath); err == nil {
		if inPath == "" {
			inPath = strings.TrimSpace(cfg.AgentPlatform.Evaluation.DatasetPath)
		}
		if scoreThreshold <= 0 {
			scoreThreshold = cfg.AgentPlatform.Evaluation.MinScore
		}
	}
	if inPath == "" {
		return errors.New("--dataset <path> or agent_platform.evaluation.dataset_path is required")
	}
	f, err := os.Open(inPath)
	if err != nil {
		return fmt.Errorf("open dataset: %w", err)
	}
	defer f.Close()
	runs, err := evaluation.LoadRunsJSONL(f)
	if err != nil {
		return fmt.Errorf("parse dataset: %w", err)
	}
	var out io.Writer = os.Stdout
	if strings.TrimSpace(*outPath) != "" {
		outFile, err := os.OpenFile(*outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("open output file: %w", err)
		}
		defer outFile.Close()
		out = outFile
	}
	if normFormat == "golden" {
		return evaluation.ExportGoldenJSONL(out, runs, scoreThreshold)
	}
	return evaluation.ExportDeepEvalJSONL(out, runs)
}

func pluginsCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh plugins <list|validate> [--dir <path>] [--json]")
	}
	subcmd := args[0]
	fs := flag.NewFlagSet("plugins "+subcmd, flag.ContinueOnError)
	dir := fs.String("dir", pluginRoot(), "plugin directory")
	jsonOutput := fs.Bool("json", false, "emit JSON")
	requireHash := fs.Bool("require-hash", os.Getenv("HARNESSMESH_PLUGIN_REQUIRE_HASH") == "1" || os.Getenv("HARNESSMESH_ENV") == "production", "require matching SHA-256")
	requireSignature := fs.Bool("require-signature", os.Getenv("HARNESSMESH_PLUGIN_REQUIRE_SIGNATURE") == "1", "require Ed25519 signature")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	trusted, err := plugin.TrustedKeysFromEnvironment()
	if err != nil {
		return err
	}
	items, err := plugin.Discover(*dir, plugin.Options{RequireHash: *requireHash, RequireSignature: *requireSignature, HarnessMeshVersion: version, TrustedPublicKeys: trusted})
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(items)
	}
	if subcmd != "list" && subcmd != "validate" {
		return fmt.Errorf("unknown plugins subcommand %q", subcmd)
	}
	fmt.Printf("%-24s %-10s %-12s %-12s %s\n", "PLUGIN", "VERSION", "STATE", "HEALTH", "ERROR")
	invalid := false
	for _, item := range items {
		fmt.Printf("%-24s %-10s %-12s %-12s %s\n", item.Manifest.Name, item.Manifest.Version, item.State, item.Health, item.Error)
		if item.Manifest.Binary != "" && item.State != "ready" && item.State != "disabled" {
			invalid = true
		}
	}
	if subcmd == "validate" && invalid {
		return errors.New("one or more executable plugins failed validation")
	}
	return nil
}

func skillsCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh skills <list|select|plan|explain|propose|probe> [options]")
	}
	subcmd := args[0]
	fs := flag.NewFlagSet("skills "+subcmd, flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	root := fs.String("root", "", "skill registry root")
	contextText := fs.String("context", "", "task context for automatic selection")
	skillName := fs.String("skill", "", "exact skill name")
	datasetPath := fs.String("dataset", "", "runs JSONL dataset for propose")
	baselinePath := fs.String("baseline", "", "baseline runs JSONL dataset for probe")
	candidatePath := fs.String("candidate", "", "candidate runs JSONL dataset for probe")
	minScore := fs.Float64("min-score", 0, "minimum score threshold for probe promotion")
	evaluationPath := fs.String("evaluation-path", "", "evaluation state file")
	requireHash := fs.Bool("require-hash", false, "require matching SHA-256")
	requireSignature := fs.Bool("require-signature", false, "require Ed25519 signature")
	jsonOutput := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if subcmd != "list" && subcmd != "select" && subcmd != "plan" && subcmd != "explain" && subcmd != "propose" && subcmd != "probe" {
		return fmt.Errorf("unknown skills subcommand %q", subcmd)
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	registryRoot := strings.TrimSpace(*root)
	if registryRoot == "" {
		registryRoot = strings.TrimSpace(cfg.Skills.Root)
	}
	if registryRoot == "" {
		registryRoot = pluginRoot()
	}
	statePath := strings.TrimSpace(*evaluationPath)
	if statePath == "" {
		statePath = strings.TrimSpace(cfg.Skills.EvaluationPath)
	}
	if envPath := strings.TrimSpace(os.Getenv("HARNESSMESH_SKILL_EVALUATION_PATH")); envPath != "" && statePath == "" {
		statePath = envPath
	}
	trusted, err := plugin.TrustedKeysFromEnvironment()
	if err != nil {
		return err
	}
	registry, err := skills.DiscoverWithOptions(registryRoot, *requireHash || cfg.Skills.RequireHash || os.Getenv("HARNESSMESH_SKILL_REQUIRE_HASH") == "1", *requireSignature || cfg.Skills.RequireSigned || os.Getenv("HARNESSMESH_SKILL_REQUIRE_SIGNED") == "1", trusted)
	if err != nil {
		return err
	}
	if statePath != "" {
		if err := registry.SetEvaluationPath(statePath); err != nil {
			return err
		}
	}
	if subcmd == "list" {
		items := make([]map[string]any, 0)
		for _, entry := range registry.List() {
			evaluation := registry.Evaluation(entry.Manifest.Name)
			items = append(items, skillStatus(entry, evaluation))
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(items)
		}
		fmt.Printf("%-28s %-12s %-10s %-10s %-12s %s\n", "SKILL", "VERSION", "RISK", "RUNS", "SUCCESS", "ROUTING")
		for _, item := range items {
			status := item["routing"]
			fmt.Printf("%-28s %-12s %-10s %-10v %-11.1f%% %v\n", item["name"], item["version"], item["risk"], item["runs"], item["success_rate"].(float64)*100, status)
		}
		return nil
	}
	if subcmd == "explain" {
		if strings.TrimSpace(*contextText) == "" {
			return errors.New("--context is required")
		}
		candidates, err := registry.ExplainContext(*contextText, nil)
		if err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(candidates)
		}
		fmt.Printf("%-28s %-10s %-10s %-10s %s\n", "SKILL", "SCORE", "RUNS", "SUCCESS", "ROUTING")
		for _, candidate := range candidates {
			fmt.Printf("%-28s %-10d %-10d %-9.1f%% %s\n", candidate.Name, candidate.Score, candidate.Evaluation.Runs, candidate.Evaluation.SuccessRate*100, candidate.Routing)
		}
		return nil
	}
	var entry skills.Entry
	if strings.TrimSpace(*skillName) != "" {
		entry, err = registry.Select(*skillName)
	} else if strings.TrimSpace(*contextText) != "" {
		entry, err = registry.SelectContext(*contextText, nil)
	} else {
		err = errors.New("--skill or --context is required")
	}
	if err != nil {
		return err
	}
	if subcmd == "select" {
		result := skillStatus(entry, registry.Evaluation(entry.Manifest.Name))
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(result)
		}
		fmt.Printf("selected %s v%s (%s, %.1f%% success over %d runs)\n", entry.Manifest.Name, entry.Manifest.Version, result["routing"], result["success_rate"].(float64)*100, result["runs"])
		return nil
	}
	if subcmd == "propose" {
		inPath := strings.TrimSpace(*datasetPath)
		if inPath == "" {
			inPath = strings.TrimSpace(cfg.AgentPlatform.Evaluation.DatasetPath)
		}
		if inPath == "" {
			return errors.New("--dataset <path> or agent_platform.evaluation.dataset_path is required")
		}
		f, err := os.Open(inPath)
		if err != nil {
			return fmt.Errorf("open dataset: %w", err)
		}
		defer f.Close()
		runs, err := evaluation.LoadRunsJSONL(f)
		if err != nil {
			return fmt.Errorf("parse dataset: %w", err)
		}
		proposal, err := skills.ProposeHarnessPatch(entry, runs)
		if err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(proposal)
		}
		fmt.Printf("%s v%s -> v%s (requires_approval=%v, strict_order=%v, +%d tools)\n", proposal.Skill, proposal.BaseVersion, proposal.ProposedVersion, proposal.RequiresApproval, proposal.EnableStrictOrder, len(proposal.AddedTools))
		return nil
	}
	if subcmd == "probe" {
		if strings.TrimSpace(*baselinePath) == "" || strings.TrimSpace(*candidatePath) == "" {
			return errors.New("--baseline <path> and --candidate <path> are required")
		}
		bf, err := os.Open(strings.TrimSpace(*baselinePath))
		if err != nil {
			return fmt.Errorf("open baseline: %w", err)
		}
		defer bf.Close()
		baseRuns, err := evaluation.LoadRunsJSONL(bf)
		if err != nil {
			return fmt.Errorf("parse baseline: %w", err)
		}
		cf, err := os.Open(strings.TrimSpace(*candidatePath))
		if err != nil {
			return fmt.Errorf("open candidate: %w", err)
		}
		defer cf.Close()
		candRuns, err := evaluation.LoadRunsJSONL(cf)
		if err != nil {
			return fmt.Errorf("parse candidate: %w", err)
		}
		threshold := *minScore
		if threshold <= 0 {
			threshold = cfg.AgentPlatform.Evaluation.MinScore
		}
		report, err := skills.ProbeHarness(entry, baseRuns, candRuns, threshold)
		if err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(report)
		}
		fmt.Printf("%s v%s -> v%s · decision=%s (delta=%+.2f, requires_approval=%v)\n", report.Skill, report.BaseVersion, report.CandidateVersion, report.Decision, report.Comparison.ScoreDelta, report.RequiresApproval)
		return nil
	}
	plan, err := skills.BuildExecutionPlan(entry, entry.SchemaTokenEstimate())
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(plan)
	}
	fmt.Printf("%s v%s · %d steps · %d estimated token savings\n", plan.Skill, plan.Version, len(plan.Steps), plan.EstimatedTokenSavings)
	for index, step := range plan.Steps {
		fmt.Printf("%d. %s\n", index+1, step.Tool)
	}
	return nil
}

func skillStatus(entry skills.Entry, evaluation skills.Evaluation) map[string]any {
	routing := "eligible"
	if evaluation.Runs >= 3 && evaluation.SuccessRate < 0.5 {
		routing = "excluded"
	} else if evaluation.Runs >= 3 {
		routing = "preferred"
	}
	return map[string]any{
		"name": entry.Manifest.Name, "version": entry.Manifest.Version, "risk": entry.Manifest.Risk,
		"tools": entry.Manifest.Tools, "verified": entry.Verified, "signature_verified": entry.SignatureVerified,
		"runs": evaluation.Runs, "successful": evaluation.Successful, "success_rate": evaluation.SuccessRate,
		"routing": routing,
	}
}

func marketplaceCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh marketplace <search|import|source|install|approve|activate|deactivate|update|rollback|uninstall>")
	}
	if args[0] == "import" {
		fs := flag.NewFlagSet("marketplace import", flag.ContinueOnError)
		path := fs.String("file", "", "Codex marketplace.json")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*path) == "" {
			return errors.New("--file is required")
		}
		entries, err := plugin.ImportCodexMarketplace(*path)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"plugins": entries})
	}
	fs := flag.NewFlagSet("marketplace", flag.ContinueOnError)
	root := fs.String("dir", pluginRoot(), "plugin/artifact directory")
	tenantID := fs.String("tenant", os.Getenv("HARNESSMESH_TENANT"), "tenant id")
	subject := fs.String("subject", os.Getenv("HARNESSMESH_SUBJECT"), "actor subject")
	query := fs.String("query", "", "search query")
	name := fs.String("plugin", "", "plugin name")
	sourceID := fs.String("source-id", "local", "source id")
	sourcePath := fs.String("path", "", "source path")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*tenantID) == "" {
		*tenantID = "local"
	}
	if strings.TrimSpace(*subject) == "" {
		*subject = "cli"
	}
	db, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer db.Close()
	manager := plugin.NewMarketplace(*root, db)
	ctx := context.Background()
	switch args[0] {
	case "search":
		result, err := manager.Snapshot(ctx, *tenantID, *query)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "source":
		if strings.TrimSpace(*sourcePath) == "" {
			return errors.New("--path is required")
		}
		result, err := manager.Mutate(ctx, *tenantID, *subject, "source_register", map[string]any{"id": *sourceID, "path": *sourcePath, "name": *sourceID})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "install", "approve", "activate", "deactivate", "update", "rollback", "uninstall":
		if strings.TrimSpace(*name) == "" {
			return errors.New("--plugin is required")
		}
		payload := map[string]any{"plugin": *name, "source_id": *sourceID}
		result, err := manager.Mutate(ctx, *tenantID, *subject, args[0], payload)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	default:
		return fmt.Errorf("unknown marketplace command %q", args[0])
	}
}

func postgresCmd(args []string) error {
	if len(args) == 0 || args[0] != "migrate" {
		return errors.New("usage: harnessmesh postgres migrate --dsn <postgres-dsn>")
	}
	fs := flag.NewFlagSet("postgres migrate", flag.ContinueOnError)
	dsn := fs.String("dsn", os.Getenv("HARNESSMESH_POSTGRES_DSN"), "PostgreSQL connection string")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("--dsn or HARNESSMESH_POSTGRES_DSN is required")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	_, db, err := store.OpenPostgresRepositories(ctx, *dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	fmt.Fprintln(os.Stdout, "postgres migrations applied")
	return nil
}

func tenantCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh tenant <create|member|key>")
	}
	fs := flag.NewFlagSet("tenant "+args[0], flag.ContinueOnError)
	dbPath := fs.String("db", "", "SQLite database path")
	id := fs.String("id", "", "tenant identifier")
	slug := fs.String("slug", "", "tenant slug")
	name := fs.String("name", "", "tenant display name")
	subject := fs.String("subject", "", "principal subject")
	role := fs.String("role", "member", "membership role")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	st, err := store.OpenSQLite(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	switch args[0] {
	case "create":
		if *id == "" || *slug == "" || *name == "" {
			return errors.New("--id, --slug, and --name are required")
		}
		t := &store.TenantRecord{ID: *id, Slug: *slug, Name: *name}
		if err := st.CreateTenant(ctx, t); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(t)
	case "member":
		if *id == "" || *subject == "" {
			return errors.New("--id (tenant id) and --subject are required")
		}
		if err := st.UpsertPrincipal(ctx, &store.PrincipalRecord{Subject: *subject}); err != nil {
			return err
		}
		m := &store.MembershipRecord{TenantID: *id, Subject: *subject, Role: *role}
		if err := st.SetMembership(ctx, m); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	case "key":
		if *id == "" || *subject == "" {
			return errors.New("--id (tenant id) and --subject are required")
		}
		secret, record, err := (identity.Service{Store: st}).IssueAPIKey(ctx, *id, *subject)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"api_key": secret, "record": record})
	default:
		return fmt.Errorf("unknown tenant action %q", args[0])
	}
}

func jobsCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh jobs <submit|list|worker|webhook>")
	}
	fs := flag.NewFlagSet("jobs "+args[0], flag.ContinueOnError)
	dbPath := fs.String("db", "", "SQLite database path (default: configured HarnessMesh database)")
	tenant := fs.String("tenant", "", "tenant identifier")
	kind := fs.String("kind", "", "job kind")
	payload := fs.String("payload", "{}", "JSON payload")
	status := fs.String("status", "", "filter status")
	limit := fs.Int("limit", 100, "maximum jobs")
	listen := fs.String("listen", "127.0.0.1:8790", "webhook listen address")
	owner := fs.String("owner", "", "worker owner identity")
	poll := fs.Duration("poll", time.Second, "worker poll interval")
	concurrency := fs.Int("concurrency", 1, "worker concurrency")
	handler := fs.String("handler", "noop", "worker handler (noop only; unknown kinds fail closed)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	var st store.Store
	closeStore := func() {}
	if dsn := strings.TrimSpace(os.Getenv("HARNESSMESH_POSTGRES_DSN")); dsn != "" {
		repositories, db, openErr := store.OpenPostgresRepositories(context.Background(), dsn)
		if openErr != nil {
			return openErr
		}
		postgresStore, storeErr := store.NewPostgresStore(repositories)
		if storeErr != nil {
			_ = db.Close()
			return storeErr
		}
		st = postgresStore
		closeStore = func() { _ = db.Close() }
	} else {
		sqliteStore, openErr := store.OpenSQLite(*dbPath)
		if openErr != nil {
			return openErr
		}
		st = sqliteStore
		closeStore = func() { _ = sqliteStore.Close() }
	}
	defer closeStore()
	ctx := context.Background()
	switch args[0] {
	case "worker":
		if *owner == "" {
			*owner = fmt.Sprintf("worker-%d", os.Getpid())
		}
		if *handler != "noop" {
			return fmt.Errorf("unsupported worker handler %q; only noop is built in", *handler)
		}
		runtime := jobs.Runtime{Store: st, Owner: *owner, Lease: 2 * time.Minute, MaxAttempts: 3, Backoff: 5 * time.Second}
		serveCtx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		fmt.Fprintf(os.Stderr, "HarnessMesh durable worker %s polling every %s with concurrency %d\n", *owner, *poll, *concurrency)
		return runtime.Run(serveCtx, jobs.WorkerConfig{PollInterval: *poll, Concurrency: *concurrency}, func(ctx context.Context, job store.DurableJob) error {
			if job.Kind != "noop" {
				return fmt.Errorf("no handler registered for job kind %q", job.Kind)
			}
			return nil
		})
	case "webhook":
		secret := strings.TrimSpace(os.Getenv("HARNESSMESH_WEBHOOK_SECRET"))
		if secret == "" {
			return errors.New("HARNESSMESH_WEBHOOK_SECRET is required")
		}
		srv := &http.Server{Addr: *listen, Handler: jobs.WebhookHandler{Runtime: jobs.Runtime{Store: st, Owner: "webhook", MaxAttempts: 3}, Secret: []byte(secret)}}
		serveCtx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		go func() {
			<-serveCtx.Done()
			shutdownCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			_ = srv.Shutdown(shutdownCtx)
		}()
		fmt.Fprintf(os.Stderr, "HarnessMesh job webhook listening on %s\n", *listen)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	case "submit":
		if *tenant == "" || *kind == "" {
			return errors.New("--tenant and --kind are required")
		}
		if !json.Valid([]byte(*payload)) {
			return errors.New("--payload must be valid JSON")
		}
		job := &store.DurableJob{ID: fmt.Sprintf("job_%d", time.Now().UnixNano()), Tenant: *tenant, Kind: *kind, Payload: json.RawMessage(*payload)}
		if err := st.CreateJob(ctx, job); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(job)
	case "list":
		jobs, err := st.ListJobs(ctx, *tenant, *status, *limit)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(jobs)
	default:
		return fmt.Errorf("unknown jobs action %q", args[0])
	}
}

// secretEnvValue reads a secret from the direct environment variable or,
// when configured, from a file such as a Docker/Kubernetes secret mount.
// Direct environment values win so explicit process configuration remains
// predictable. Secret files are trimmed because mounted secret files usually
// end with a newline.
func secretEnvValue(name string) (string, error) {
	if value := os.Getenv(name); value != "" {
		return strings.TrimSpace(value), nil
	}
	path := strings.TrimSpace(os.Getenv(name + "_FILE"))
	if path == "" {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", name+"_FILE", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

func knowledgeCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("knowledge action is required: search, import, remember, stats, or compact")
	}
	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()
	archive := st.KnowledgeArchive()
	if archive == nil {
		return errors.New("knowledge archive is disabled")
	}

	switch args[0] {
	case "search":
		fs := flag.NewFlagSet("knowledge search", flag.ContinueOnError)
		query := fs.String("query", "", "search terms")
		project := fs.String("project-id", "", "project/workspace isolation key")
		kind := fs.String("kind", "", "record kind")
		limit := fs.Int("limit", 20, "maximum records")
		offset := fs.Int("offset", 0, "result offset")
		jsonOutput := fs.Bool("json", false, "write JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		records, err := archive.Search(context.Background(), *query, knowledge.SearchOptions{ProjectID: *project, Kind: *kind, Limit: *limit, Offset: *offset})
		if err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(records)
		}
		fmt.Print(knowledge.BuildContext(records, 200000))
		return nil

	case "import", "remember":
		fs := flag.NewFlagSet("knowledge "+args[0], flag.ContinueOnError)
		text := fs.String("text", "", "text to store")
		file := fs.String("file", "", "file containing a transcript or note")
		kind := fs.String("kind", "transcript", "record kind")
		source := fs.String("source", "cli", "source label")
		project := fs.String("project-id", "", "project/workspace isolation key")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *file != "" {
			raw, err := os.ReadFile(*file)
			if err != nil {
				return err
			}
			*text = string(raw)
		}
		if strings.TrimSpace(*text) == "" {
			return errors.New("knowledge text is required via --text or --file")
		}
		var record knowledge.Record
		if args[0] == "import" {
			record, err = archive.ImportText(context.Background(), *text, *kind, *source, *project, nil)
		} else {
			record, err = archive.Remember(context.Background(), *text, *kind, *source, nil)
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(record)

	case "stats":
		stats, err := archive.Stats(context.Background())
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(stats)

	case "verify":
		records, err := archive.Verify(context.Background())
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"valid": true, "records": records})

	case "index":
		if err := archive.RebuildIndex(context.Background()); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"indexed": true, "path": archive.Path() + ".idx"})

	case "export":
		fs := flag.NewFlagSet("knowledge export", flag.ContinueOnError)
		destination := fs.String("file", "", "snapshot destination")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *destination == "" {
			return errors.New("--file is required")
		}
		return archive.ExportTo(context.Background(), *destination)

	case "restore":
		fs := flag.NewFlagSet("knowledge restore", flag.ContinueOnError)
		source := fs.String("file", "", "validated archive snapshot")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *source == "" {
			return errors.New("--file is required")
		}
		return archive.RestoreFrom(context.Background(), *source)

	case "rotate-key":
		fs := flag.NewFlagSet("knowledge rotate-key", flag.ContinueOnError)
		key := fs.String("key", "", "new archive encryption key")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *key == "" {
			return errors.New("--key is required")
		}
		return archive.RotateEncryptionKey(context.Background(), *key)

	case "watch":
		fs := flag.NewFlagSet("knowledge watch", flag.ContinueOnError)
		file := fs.String("file", "", "transcript file to watch")
		interval := fs.Duration("interval", 2*time.Second, "poll interval")
		project := fs.String("project-id", "", "project/workspace isolation key")
		source := fs.String("source", "watcher", "source label")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *file == "" {
			return errors.New("--file is required")
		}
		return watchKnowledgeFile(*file, *interval, *project, *source, archive)

	case "compact":
		fs := flag.NewFlagSet("knowledge compact", flag.ContinueOnError)
		before := fs.String("before", "", "RFC3339 cutoff; records before it are removed")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		cutoff, err := time.Parse(time.RFC3339, *before)
		if err != nil {
			return fmt.Errorf("--before must be RFC3339: %w", err)
		}
		kept, err := archive.CompactBefore(context.Background(), cutoff)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"kept_records": kept, "before": cutoff})
	default:
		return fmt.Errorf("unknown knowledge action %q", args[0])
	}
}

func watchKnowledgeFile(path string, interval time.Duration, projectID, source string, archive *knowledge.Archive) error {
	if interval < 250*time.Millisecond {
		interval = 250 * time.Millisecond
	}
	var lastMod time.Time
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.ModTime().After(lastMod) {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.TrimSpace(string(raw)) != "" {
				if _, err := archive.ImportText(ctx, string(raw), "transcript", source, projectID, []string{"watcher", filepath.Base(path)}); err != nil {
					return err
				}
			}
			lastMod = info.ModTime()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

func collaborate(args []string) error {
	fs := flag.NewFlagSet("collaborate", flag.ContinueOnError)
	task := fs.String("task", "", "task text")
	taskFile := fs.String("task-file", "", "task file")
	repo := fs.String("repo", ".", "repository")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	executorName := fs.String("executor", "", "executor agent override")
	reviewerName := fs.String("reviewer", "", "reviewer agent override")
	maxRounds := fs.Int("max-rounds", 0, "max rounds override")
	dryRun := fs.Bool("dry-run", false, "validate only")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *task != "" && *taskFile != "" {
		return errors.New("use either --task or --task-file, not both")
	}
	if *taskFile != "" {
		raw, err := os.ReadFile(*taskFile)
		if err != nil {
			return fmt.Errorf("read task file: %w", err)
		}
		*task = strings.TrimSpace(string(raw))
	}
	if strings.TrimSpace(*task) == "" {
		return errors.New("task is required")
	}

	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	trusted, trustErr := plugin.TrustedKeysFromEnvironment()
	if trustErr != nil {
		return trustErr
	}
	if _, err := plugin.RegisterDirectory(pluginRoot(), plugin.Options{RequireHash: os.Getenv("HARNESSMESH_PLUGIN_REQUIRE_HASH") == "1" || os.Getenv("HARNESSMESH_ENV") == "production", RequireSignature: os.Getenv("HARNESSMESH_PLUGIN_REQUIRE_SIGNATURE") == "1", HarnessMeshVersion: version, TrustedPublicKeys: trusted}); err != nil {
		return fmt.Errorf("load agent plugins: %w", err)
	}
	if *executorName != "" {
		cfg.Workflow.Executor = *executorName
	}
	if *reviewerName != "" {
		cfg.Workflow.Reviewer = *reviewerName
	}
	if *maxRounds > 0 {
		cfg.Workflow.MaxRounds = *maxRounds
	}

	absRepo, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}
	if err := ensureGitRepo(absRepo); err != nil {
		return err
	}

	executorCfg, ok := cfg.Agents[cfg.Workflow.Executor]
	if !ok {
		return fmt.Errorf("executor agent %q not found", cfg.Workflow.Executor)
	}
	reviewerCfg, ok := cfg.Agents[cfg.Workflow.Reviewer]
	if !ok {
		return fmt.Errorf("reviewer agent %q not found", cfg.Workflow.Reviewer)
	}

	if *dryRun {
		plan := map[string]any{
			"repo":       absRepo,
			"executor":   cfg.Workflow.Executor,
			"reviewer":   cfg.Workflow.Reviewer,
			"max_rounds": cfg.Workflow.MaxRounds,
			"switchyard": cfg.Switchyard,
		}
		return json.NewEncoder(os.Stdout).Encode(plan)
	}

	executor, err := agent.NewHarness(cfg.Workflow.Executor, executorCfg, cfg.Switchyard)
	if err != nil {
		return fmt.Errorf("executor: %w", err)
	}
	reviewer, err := agent.NewHarness(cfg.Workflow.Reviewer, reviewerCfg, cfg.Switchyard)
	if err != nil {
		return fmt.Errorf("reviewer: %w", err)
	}

	projector := contextpack.New(absRepo, cfg.Context)
	runDir, err := report.NewRunDir(absRepo)
	if err != nil {
		return err
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		fmt.Fprintln(os.Stderr, "WARNING: could not open local SQLite store:", err)
	} else {
		defer st.Close()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cfg.Workflow.MaxWallTimeMinutes > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(cfg.Workflow.MaxWallTimeMinutes)*time.Minute)
		defer cancel()
	}

	runner := workflow.Runner{
		Config:    cfg,
		Repo:      absRepo,
		RunDir:    runDir,
		Executor:  executor,
		Reviewer:  reviewer,
		Projector: projector,
		Store:     st,
	}

	result, err := runner.Run(ctx, *task)
	if result != nil {
		if writeErr := report.Write(runDir, result); writeErr != nil {
			fmt.Fprintln(os.Stderr, "WARNING: could not write report:", writeErr)
		}
		fmt.Printf("HarnessMesh run: %s\n", result.Status)
		fmt.Printf("Rounds: %d\n", len(result.Rounds))
		fmt.Printf("Report: %s\n", filepath.Join(runDir, "report.md"))
	}
	return err
}

func pluginRoot() string {
	root := strings.TrimSpace(os.Getenv("HARNESSMESH_PLUGIN_DIR"))
	if root == "" {
		return "plugins"
	}
	return root
}

func mcpCmd(args []string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, `Usage:
  harnessmesh mcp serve [--repo <path>] [--config <path>] [--session <id>] [--caller <name>]
  harnessmesh mcp registry <list|validate|check> [options]
  harnessmesh mcp tools-lock <generate|check> --file <path>
  harnessmesh mcp install <claude|codex> [--scope <project|user>]
`)
		return errors.New("subcommand required: serve, registry, tools-lock, or install")
	}

	switch args[0] {
	case "serve":
		return mcpServe(args[1:])
	case "registry":
		return mcpRegistryCmd(args[1:])
	case "tools-lock":
		return mcpToolsLockCmd(args[1:])
	case "install":
		return mcpInstall(args[1:])
	default:
		return fmt.Errorf("unknown mcp subcommand %q", args[0])
	}
}

func mcpToolsLockCmd(args []string) error {
	if len(args) == 0 || (args[0] != "generate" && args[0] != "check") {
		return errors.New("usage: harnessmesh mcp tools-lock <generate|check> --file <path>")
	}
	fs := flag.NewFlagSet("mcp tools-lock", flag.ContinueOnError)
	file := fs.String("file", "", "tool lock file")
	toolsFile := fs.String("tools-file", "", "optional JSON file containing ToolDefinition objects, including external gateway tools")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return errors.New("--file is required")
	}
	tools := []mcp.ToolDefinition{}
	if strings.TrimSpace(*toolsFile) != "" {
		raw, readErr := os.ReadFile(*toolsFile)
		if readErr != nil {
			return readErr
		}
		if err := json.Unmarshal(raw, &tools); err != nil {
			return fmt.Errorf("decode tools file: %w", err)
		}
	} else {
		server := mcp.NewServer(nil, "", "lock-generator")
		tools = server.ListTools()
	}
	if args[0] == "generate" {
		return mcp.GenerateToolLock(*file, tools)
	}
	if err := mcp.VerifyToolLock(*file, tools); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "MCP_TOOL_LOCK=PASS tools=%d\n", len(tools))
	return nil
}

func mcpRegistryCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh mcp registry <list|validate|check>")
	}
	fs := flag.NewFlagSet("mcp registry", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	server := fs.String("server", "", "registered server name")
	tool := fs.String("tool", "", "MCP tool name")
	policy := fs.String("policy", "", "policy name")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	registry, err := mcpregistry.New(cfg.MCP)
	if err != nil {
		return err
	}
	switch args[0] {
	case "validate":
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"valid": true})
	case "list":
		return json.NewEncoder(os.Stdout).Encode(registry.List())
	case "check":
		if *server == "" || *tool == "" {
			return errors.New("--server and --tool are required")
		}
		decision := registry.Check(*server, *tool, *policy)
		if err := json.NewEncoder(os.Stdout).Encode(decision); err != nil {
			return err
		}
		if !decision.Allowed {
			return errors.New(decision.Reason)
		}
		return nil
	default:
		return fmt.Errorf("unknown registry action %q", args[0])
	}
}

func codeCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh code <search|impact|impact-pilot>")
	}
	fs := flag.NewFlagSet("code "+args[0], flag.ContinueOnError)
	repo := fs.String("repo", ".", "repository path")
	query := fs.String("query", "", "symbol or file query")
	expected := fs.String("expected", "", "expected paths JSON file for impact-pilot")
	external := fs.String("external", "", "external analyzer paths JSON file for impact-pilot")
	limit := fs.Int("limit", 20, "maximum results")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	idx, err := codeintel.Build(*repo)
	if err != nil {
		return err
	}
	switch args[0] {
	case "search":
		if strings.TrimSpace(*query) == "" {
			return errors.New("--query is required")
		}
		return json.NewEncoder(os.Stdout).Encode(idx.Search(*query, *limit))
	case "impact-pilot":
		if strings.TrimSpace(*query) == "" {
			return errors.New("--query is required")
		}
		loadPaths := func(path string) ([]string, error) {
			if path == "" {
				return nil, nil
			}
			var paths []string
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(raw, &paths); err != nil || paths == nil {
				return nil, fmt.Errorf("%s must contain a JSON array of paths", path)
			}
			return paths, nil
		}
		target, err := loadPaths(*expected)
		if err != nil {
			return err
		}
		other, err := loadPaths(*external)
		if err != nil {
			return err
		}
		report, err := idx.CompareImpact(*query, target, other)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	case "impact":
		if strings.TrimSpace(*query) == "" {
			return errors.New("--query is required")
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"symbol": *query, "files": idx.Impact(*query)})
	default:
		return fmt.Errorf("unknown code action %q", args[0])
	}
}

func mcpServe(args []string) error {
	tokenDefault := strings.TrimSpace(os.Getenv("HARNESSMESH_MCP_TOKEN"))
	fs := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	sessionID := fs.String("session", "", "existing session id to attach")
	caller := fs.String("caller", "claude", "caller agent name")
	listen := fs.String("listen", "", "optional remote HTTP listen address, e.g. 127.0.0.1:8787")
	endpoint := fs.String("endpoint", "/mcp", "MCP streamable HTTP endpoint path")
	token := fs.String("token", tokenDefault, "remote MCP bearer token")
	tlsCert := fs.String("tls-cert", os.Getenv("HARNESSMESH_MCP_TLS_CERT"), "TLS certificate for remote MCP")
	tlsKey := fs.String("tls-key", os.Getenv("HARNESSMESH_MCP_TLS_KEY"), "TLS private key for remote MCP")
	skillName := fs.String("skill", "", "select a lazy-loaded skill to narrow MCP tools")
	skillRoot := fs.String("skill-root", "", "skill registry root (default plugins)")
	skillContext := fs.String("skill-context", "", "select a skill from task context when --skill is omitted")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *endpoint != "" {
		_ = os.Setenv("HARNESSMESH_MCP_PATH", *endpoint)
	}

	absRepo, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}

	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	trusted, trustErr := plugin.TrustedKeysFromEnvironment()
	if trustErr != nil {
		return trustErr
	}
	if _, err := plugin.RegisterDirectory(pluginRoot(), plugin.Options{RequireHash: os.Getenv("HARNESSMESH_PLUGIN_REQUIRE_HASH") == "1" || os.Getenv("HARNESSMESH_ENV") == "production", RequireSignature: os.Getenv("HARNESSMESH_PLUGIN_REQUIRE_SIGNATURE") == "1", HarnessMeshVersion: version, TrustedPublicKeys: trusted}); err != nil {
		return fmt.Errorf("load agent plugins: %w", err)
	}
	if registry, registryErr := mcpregistry.New(cfg.MCP); registryErr != nil {
		return fmt.Errorf("validate MCP registry: %w", registryErr)
	} else if len(registry.List()) > 0 {
		fmt.Fprintf(os.Stderr, "MCP registry loaded (%d declared servers, default_deny=%v)\n", len(registry.List()), cfg.MCP.DefaultDeny)
	}

	var st store.Store
	closeStore := func() {}
	if dsn := strings.TrimSpace(os.Getenv("HARNESSMESH_POSTGRES_DSN")); dsn != "" {
		repositories, db, openErr := store.OpenPostgresRepositories(context.Background(), dsn)
		if openErr != nil {
			return fmt.Errorf("open postgres store: %w", openErr)
		}
		postgresStore, storeErr := store.NewPostgresStore(repositories)
		if storeErr != nil {
			_ = db.Close()
			return fmt.Errorf("compose postgres store: %w", storeErr)
		}
		st = postgresStore
		closeStore = func() { _ = db.Close() }
		fmt.Fprintln(os.Stderr, "MCP persistence: postgres")
	} else {
		sqliteStore, openErr := store.OpenSQLite("")
		if openErr != nil {
			return fmt.Errorf("open sqlite store: %w", openErr)
		}
		st = sqliteStore
		closeStore = func() { _ = sqliteStore.Close() }
		fmt.Fprintln(os.Stderr, "MCP persistence: sqlite")
	}
	defer closeStore()
	marketplace := plugin.NewMarketplace(pluginRoot(), st)

	harnesses := make(map[string]agent.Harness)
	for name, aCfg := range cfg.Agents {
		if aCfg.IsExternal() {
			continue
		}
		h, err := agent.NewHarness(name, aCfg, cfg.Switchyard)
		if err == nil {
			harnesses[name] = h
		}
	}

	proj := contextpack.New(absRepo, cfg.Context)
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:      cfg,
		Store:       st,
		Repo:        absRepo,
		Projector:   proj,
		Harnesses:   harnesses,
		Marketplace: marketplace,
	})
	defer eng.Close()

	server := mcp.NewServer(eng, *sessionID, *caller)
	var skillRegistry *skills.Registry
	selectedSkill := strings.TrimSpace(*skillName)
	if selectedSkill == "" && strings.TrimSpace(*skillContext) != "" {
		selectedSkill = strings.TrimSpace(*skillContext)
	}
	if selectedSkill == "" && cfg.Skills.Enabled {
		selectedSkill = strings.TrimSpace(cfg.Skills.Selected)
	}
	if selectedSkill != "" || cfg.Skills.Enabled {
		root := strings.TrimSpace(*skillRoot)
		if root == "" {
			root = cfg.Skills.Root
		}
		if root == "" {
			root = pluginRoot()
		}
		requireSigned := cfg.Skills.RequireSigned || os.Getenv("HARNESSMESH_SKILL_REQUIRE_SIGNED") == "1"
		reg, skillErr := skills.DiscoverWithOptions(root, cfg.Skills.RequireHash || os.Getenv("HARNESSMESH_SKILL_REQUIRE_HASH") == "1", requireSigned, trusted)
		if skillErr != nil {
			return fmt.Errorf("discover skills: %w", skillErr)
		}
		evaluationPath := strings.TrimSpace(cfg.Skills.EvaluationPath)
		if envPath := strings.TrimSpace(os.Getenv("HARNESSMESH_SKILL_EVALUATION_PATH")); envPath != "" {
			evaluationPath = envPath
		}
		if evaluationPath != "" {
			if err := reg.SetEvaluationPath(evaluationPath); err != nil {
				return fmt.Errorf("configure skill evaluation path: %w", err)
			}
		}
		skillRegistry = reg
		if selectedSkill == "" {
			fmt.Fprintf(os.Stderr, "skills loaded lazily (%d metadata entries)\n", len(reg.List()))
		} else {
			var entry skills.Entry
			var selectErr error
			if strings.TrimSpace(*skillContext) != "" && strings.TrimSpace(*skillName) == "" && strings.TrimSpace(cfg.Skills.Selected) == "" {
				entry, selectErr = reg.SelectContext(*skillContext, nil)
			} else {
				entry, selectErr = reg.Select(selectedSkill)
			}
			if selectErr != nil {
				return selectErr
			}
			server.SetSkill(&entry)
			fmt.Fprintf(os.Stderr, "skill selected: %s v%s (%d estimated schema tokens)\n", entry.Manifest.Name, entry.Manifest.Version, entry.SchemaTokenEstimate())
		}
	}
	if skillRegistry != nil {
		server.SetSkillRegistry(skillRegistry)
	}
	if registry, registryErr := mcpregistry.New(cfg.MCP); registryErr != nil {
		return fmt.Errorf("validate MCP registry: %w", registryErr)
	} else if len(registry.List()) > 0 {
		gateway := mcpgateway.New(registry, os.Getenv("HARNESSMESH_MCP_GATEWAY_POLICY"), func(event mcpgateway.AuditEvent) {
			raw, _ := json.Marshal(event)
			fmt.Fprintf(os.Stderr, "MCP_GATEWAY_AUDIT %s\n", raw)
		})
		gatewayTools, gatewayErr := gateway.ListTools(context.Background())
		if gatewayErr != nil {
			if os.Getenv("HARNESSMESH_MCP_GATEWAY_STRICT") == "1" {
				return fmt.Errorf("discover external MCP tools: %w", gatewayErr)
			}
			fmt.Fprintf(os.Stderr, "WARNING: external MCP discovery unavailable: %v\n", gatewayErr)
		} else {
			server.SetGateway(gateway, gatewayTools)
			fmt.Fprintf(os.Stderr, "MCP gateway loaded (%d external tools, policy=%q)\n", len(gatewayTools), os.Getenv("HARNESSMESH_MCP_GATEWAY_POLICY"))
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *listen != "" {
		return server.ServeHTTPWithTLS(ctx, *listen, *token, *tlsCert, *tlsKey)
	}
	return server.ServeStdio(ctx, os.Stdin, os.Stdout)
}

func bridgeCmd(args []string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, `Usage:
  harnessmesh bridge serve [--repo <path>] [--config <path>] [--caller <name>] [--listen <addr>]
`)
		return errors.New("subcommand required: serve")
	}
	switch args[0] {
	case "serve":
		return bridgeServe(args[1:])
	default:
		return fmt.Errorf("unknown bridge subcommand %q", args[0])
	}
}

// bridgeServe starts the local REST+WebSocket collaboration-state API the
// VS Code extension speaks. It shares the same engine, store, and
// harness-construction path as `mcp serve` - external (ChatGPT) agents are
// never built into the invocable harness map here either.
func bridgeServe(args []string) error {
	tokenDefault := strings.TrimSpace(os.Getenv("HARNESSMESH_BRIDGE_TOKEN"))
	fs := flag.NewFlagSet("bridge serve", flag.ContinueOnError)
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	caller := fs.String("caller", "", "participant identity the bridge acts as (defaults to config.bridge or the configured writable executor)")
	listen := fs.String("listen", "", "bridge listen address (default 127.0.0.1:8788 or config.bridge.listen)")
	token := fs.String("token", tokenDefault, "bridge bearer token")
	websocketEnabled := fs.Bool("websocket", true, "enable the /api/v1/events/ws endpoint")
	if err := fs.Parse(args); err != nil {
		return err
	}

	absRepo, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	callerName := *caller
	if callerName == "" {
		// The bridge always acts as a managed, writable participant - never
		// as the ChatGPT/external role, which must never be able to reach
		// repository-write operations through this or any other transport.
		for name, a := range cfg.Agents {
			if a.Writable {
				callerName = name
				break
			}
		}
	}

	listenAddr := *listen
	if listenAddr == "" {
		listenAddr = cfg.Bridge.Listen
	}

	bridgeToken := *token
	if bridgeToken == "" {
		bridgeToken = cfg.Bridge.Token
	}
	if bridgeToken == "" && strings.TrimSpace(os.Getenv("HARNESSMESH_BRIDGE_TOKEN_FILE")) == "" {
		return errors.New("bridge requires a bearer token: pass --token, set HARNESSMESH_BRIDGE_TOKEN, or configure bridge.token")
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return fmt.Errorf("open sqlite store: %w", err)
	}
	defer st.Close()

	harnesses := make(map[string]agent.Harness)
	for name, aCfg := range cfg.Agents {
		if aCfg.IsExternal() {
			continue
		}
		h, err := agent.NewHarness(name, aCfg, cfg.Switchyard)
		if err == nil {
			harnesses[name] = h
		}
	}

	proj := contextpack.New(absRepo, cfg.Context)
	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      absRepo,
		Projector: proj,
		Harnesses: harnesses,
	})
	defer eng.Close()

	// --websocket defaults to true and is the effective control here. It is
	// intentionally not AND-ed with cfg.Bridge.WebSocketEnabled: that config
	// field has no way to represent "unset" (Go's bool zero value is
	// false), so AND-ing against it would silently disable the WebSocket
	// endpoint for every deployment that doesn't explicitly set
	// bridge.websocket_enabled: true - defeating the "enabled by default"
	// intent and breaking the VS Code extension's live updates with no
	// visible error (a 404 on the WS upgrade endpoint the extension just
	// keeps retrying). If a config-only (no-flags) way to force it off is
	// ever needed, give BridgeConfig a proper tri-state (*bool) field.
	wsEnabled := *websocketEnabled
	var a2aHandler http.Handler
	if cfg.AgentPlatform.A2A.Enabled {
		tokenEnv := cfg.AgentPlatform.A2A.TokenEnv
		a2aToken := os.Getenv(tokenEnv)
		if a2aToken == "" {
			return fmt.Errorf("A2A is enabled but %s is empty", tokenEnv)
		}
		a2aURL := cfg.AgentPlatform.A2A.PublicURL
		if a2aURL == "" {
			a2aURL = "http://" + listenAddrOrDefault(cfg.AgentPlatform.A2A.Listen)
		}
		card, cardErr := a2a.NewServer(a2a.Config{
			BearerToken: a2aToken,
			Card:        a2a.AgentCard{Name: "HarnessMesh", Description: "Tenant-scoped HarnessMesh collaboration agent", URL: a2aURL, Version: version, Capabilities: map[string]bool{"tasks": true, "streaming": false}, Skills: configuredA2ASkills(cfg.AgentPlatform.A2A.Skills)},
			Executor: func(ctx context.Context, req a2a.TaskRequest) (string, error) {
				spaceID, _ := req.Metadata["space_id"].(string)
				if strings.TrimSpace(spaceID) == "" {
					return "", errors.New("A2A task metadata.space_id is required")
				}
				channel, _ := req.Metadata["channel"].(string)
				if channel == "" {
					channel = "general"
				}
				from, _ := req.Metadata["from"].(string)
				if from == "" {
					from = "a2a-peer"
				}
				response, err := eng.Publish(ctx, &protocol.PublishRequest{SpaceID: spaceID, Channel: channel, From: from, Message: req.Input, Metadata: map[string]any{"a2a": true, "tenant": req.Tenant}})
				if err != nil {
					return "", err
				}
				return response.MessageID, nil
			},
		})
		if cardErr != nil {
			return fmt.Errorf("configure A2A: %w", cardErr)
		}
		a2aHandler = card.Handler()
	}

	srv := bridge.NewServer(eng, bridge.Config{
		Listen:                listenAddr,
		Token:                 bridgeToken,
		TokenFile:             os.Getenv("HARNESSMESH_BRIDGE_TOKEN_FILE"),
		AllowedOrigins:        cfg.Bridge.AllowedOrigins,
		WebSocketEnabled:      wsEnabled,
		Caller:                callerName,
		OAuthIntrospectionURL: os.Getenv("HARNESSMESH_BRIDGE_OAUTH_INTROSPECTION_URL"),
		OAuthClientSecret:     os.Getenv("HARNESSMESH_BRIDGE_OAUTH_CLIENT_SECRET"),
		RequiredScope:         os.Getenv("HARNESSMESH_BRIDGE_REQUIRED_SCOPE"),
		A2AHandler:            a2aHandler,
		FirewallPolicyFile:    os.Getenv("HARNESSMESH_POLICY_FILE"),
	})
	defer srv.Close()

	fmt.Fprintf(os.Stderr, "HarnessMesh bridge listening on %s (caller=%q, websocket=%v)\n", listenAddrOrDefault(listenAddr), callerName, wsEnabled)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return srv.Serve(ctx)
}

func listenAddrOrDefault(addr string) string {
	if addr == "" {
		return "127.0.0.1:8788"
	}
	return addr
}

func configuredA2ASkills(skills []string) []a2a.Skill {
	result := make([]a2a.Skill, 0, len(skills))
	for _, skill := range skills {
		if name := strings.TrimSpace(skill); name != "" {
			result = append(result, a2a.Skill{ID: name, Name: name})
		}
	}
	return result
}

func mcpInstall(args []string) error {
	fs := flag.NewFlagSet("mcp install", flag.ContinueOnError)
	scope := fs.String("scope", "project", "installation scope: 'project' or 'user'")
	repo := fs.String("repo", ".", "repository path for project scope")
	if err := fs.Parse(args); err != nil {
		return err
	}

	target := ""
	if fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	if target == "" {
		target = "claude"
	}

	switch strings.ToLower(target) {
	case "claude", "claude-code":
		return installClaudeMCP(*scope, *repo)
	case "codex":
		return installCodexMCP(*scope, *repo)
	case "antigravity", "google-antigravity":
		return installAntigravityMCP(*scope, *repo)
	case "copilot", "copilot-cli", "gh-copilot":
		return installCopilotMCP(*scope, *repo)
	default:
		return fmt.Errorf("unsupported agent for mcp install %q (supported: claude, codex, antigravity, copilot)", target)
	}
}

func installClaudeMCP(scope, repo string) error {
	binPath, err := os.Executable()
	if err != nil {
		binPath = "harnessmesh"
	}

	if scope == "project" {
		absRepo, err := filepath.Abs(repo)
		if err != nil {
			return err
		}
		mcpJSONPath := filepath.Join(absRepo, ".mcp.json")

		rootConfig := make(map[string]any)
		if data, err := os.ReadFile(mcpJSONPath); err == nil {
			_ = json.Unmarshal(data, &rootConfig)
		}

		mcpServers, ok := rootConfig["mcpServers"].(map[string]any)
		if !ok {
			mcpServers = make(map[string]any)
		}

		mcpServers["harnessmesh"] = map[string]any{
			"command": binPath,
			"args":    []string{"mcp", "serve"},
		}
		rootConfig["mcpServers"] = mcpServers

		raw, err := json.MarshalIndent(rootConfig, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(mcpJSONPath), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(mcpJSONPath, raw, 0644); err != nil {
			return fmt.Errorf("write %s: %w", mcpJSONPath, err)
		}
		fmt.Printf("✓ Successfully configured HarnessMesh MCP server in %s (merge-safe)\n", mcpJSONPath)
		fmt.Println("Claude Code will now automatically load HarnessMesh peer collaboration tools.")
		return nil
	}

	// User scope: attempt claude mcp add
	if claudeBin, err := exec.LookPath("claude"); err == nil {
		cmd := exec.Command(claudeBin, "mcp", "add", "harnessmesh", binPath, "mcp", "serve")
		out, err := cmd.CombinedOutput()
		if err == nil {
			fmt.Printf("✓ Registered HarnessMesh with Claude Code: %s\n", strings.TrimSpace(string(out)))
			return nil
		}
	}

	fmt.Println("To configure Claude Code globally, run:")
	fmt.Printf("  claude mcp add harnessmesh %s mcp serve\n", binPath)
	return nil
}

func installCodexMCP(scope, repo string) error {
	binPath, err := os.Executable()
	if err != nil {
		binPath = "harnessmesh"
	}
	absRepo, _ := filepath.Abs(repo)
	codexCfgPath := filepath.Join(absRepo, "codex-mcp.json")
	configData := map[string]any{
		"mcp_servers": map[string]any{
			"harnessmesh": map[string]any{
				"command": binPath,
				"args":    []string{"mcp", "serve", "--caller", "codex"},
			},
		},
	}
	raw, _ := json.MarshalIndent(configData, "", "  ")
	_ = os.WriteFile(codexCfgPath, raw, 0644)
	fmt.Printf("✓ Created Codex MCP configuration template in %s\n", codexCfgPath)
	return nil
}

func mergeMCPConfig(targetJSONPath, serverName string, serverEntry map[string]any, dryRun bool) error {
	var root map[string]any
	if data, err := os.ReadFile(targetJSONPath); err == nil {
		if err := json.Unmarshal(data, &root); err != nil {
			root = make(map[string]any)
		}
	} else {
		root = make(map[string]any)
	}

	servers, ok := root["mcpServers"].(map[string]any)
	if !ok {
		servers = make(map[string]any)
		root["mcpServers"] = servers
	}
	servers[serverName] = serverEntry

	raw, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("[dry-run] Would update %s with:\n%s\n", targetJSONPath, string(raw))
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(targetJSONPath), 0755); err != nil {
		return err
	}
	return os.WriteFile(targetJSONPath, raw, 0644)
}

const antigravityRuleContent = `---
trigger: always_on
---

# HarnessMesh Collaboration Fabric Rule (v0.3)

You are equipped with HarnessMesh persistent multi-agent collaboration tools via the ` + "`harnessmesh`" + ` MCP server.

## Persistent Collaboration Fabric Capabilities
You operate inside a persistent collaboration space shared with other autonomous agents (e.g. OpenAI Codex, Claude Code, GitHub Copilot CLI):
1. **Persistent Spaces & Channels**: Communicate on dedicated channels such as ` + "`#architecture`" + `, ` + "`#security`" + `, ` + "`#testing`" + `, ` + "`#findings`" + `, ` + "`#decisions`" + `, or ` + "`#general`" + `.
2. **Mentions & Autonomous Activation**: Mentioning a peer (e.g. ` + "`@codex`" + ` or ` + "`mentions: [\"codex\"]`" + `) activates that agent autonomously in the background.
3. **Inbox & Asynchronous Awareness**: Periodically check your inbox with ` + "`collaboration.inbox`" + ` to receive replies, peer reviews, or repository event notifications.
4. **Evidence-Based Decisions**: Record technical decisions, dispute resolutions, and consensus via ` + "`collaboration.decide`" + `.

## Available Collaboration MCP Tools (v0.3)
- ` + "`collaboration.publish`" + `: Publish a message, architectural proposal, or review request to a channel/thread with optional mentions and file scope.
- ` + "`collaboration.reply`" + `: Post a threaded follow-up reply in an existing conversation thread.
- ` + "`collaboration.inbox`" + `: Retrieve pending messages, mentions, and notifications addressed to you.
- ` + "`collaboration.channels`" + `: List available collaboration channels.
- ` + "`collaboration.thread`" + `: Inspect the full transcript of a collaboration thread.
- ` + "`collaboration.decide`" + `: Propose or accept an evidence-backed technical decision.
- ` + "`collaboration.status`" + `: Inspect active spaces, participant activity modes, and open findings.

## Peer Tools (Backward Compatible)
- ` + "`peer.converse`" + `: Interactive peer conversation. Maintains thread continuity across multiple turns without losing context.
- ` + "`peer.ask`" + `: Quick targeted question or code inspection.
- ` + "`peer.request_review`" + `: Structured multi-finding review.
- ` + "`peer.status`" + `: Check active session status and findings.

## Autonomous Collaboration Guidelines
- **Autonomous Invocation**: You do NOT need human permission to consult peers or publish to collaboration channels. Proactively publish or converse whenever a second opinion, security audit, or validation adds value.
- **Zero Human Transfer**: The user works ONLY with you in this chat. NEVER ask the user to copy/paste text between chat windows, terminals, or web interfaces. HarnessMesh delivers peer responses directly into your tool results and inbox.
- **Process Responses In-Context**: Read peer responses, synthesize them, challenge incorrect findings with evidence, accept confirmed recommendations, and proceed with your engineering task autonomously.
- **Iterative Dialogue**: Continue discussions within the same thread until technical agreement or resolution is achieved.
`

func installAntigravityMCP(scope, repo string) error {
	binPath, err := os.Executable()
	if err != nil {
		binPath = "harnessmesh"
	}
	absRepo, _ := filepath.Abs(repo)
	targetDir := filepath.Join(absRepo, ".agent")
	if scope == "user" {
		home, _ := os.UserHomeDir()
		targetDir = filepath.Join(home, ".gemini", "antigravity")
	}
	cfgPath := filepath.Join(targetDir, "mcp_config.json")
	serverEntry := map[string]any{
		"command": binPath,
		"args":    []string{"mcp", "serve", "--caller", "antigravity"},
	}
	if err := mergeMCPConfig(cfgPath, "harnessmesh", serverEntry, false); err != nil {
		return fmt.Errorf("write %s: %w", cfgPath, err)
	}
	fmt.Printf("✓ Successfully configured HarnessMesh MCP server for Google Antigravity in %s\n", cfgPath)
	return nil
}

func integrateCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh integrate <antigravity|chatgpt|codex-provider> [--repo <path>] [--config <path>] [--dry-run]")
	}
	switch strings.ToLower(args[0]) {
	case "antigravity", "google-antigravity":
		return integrateAntigravity(args[1:])
	case "chatgpt", "chatgpt-web", "openai-chatgpt":
		return integrateChatGPT(args[1:])
	case "codex-provider", "codex":
		return integrateCodexProvider(args[1:])
	default:
		return fmt.Errorf("unsupported integration target %q (supported: antigravity, chatgpt, codex-provider)", args[0])
	}
}

func integrateChatGPT(args []string) error {
	fs := flag.NewFlagSet("integrate chatgpt", flag.ContinueOnError)
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "configs/chatgpt-claude.json", "configuration profile to use")
	listen := fs.String("listen", "127.0.0.1:8787", "remote Streamable HTTP address for ChatGPT MCP connector")
	token := fs.String("token", "", "bearer token for ChatGPT MCP connector (auto-generated if empty)")
	installClaude := fs.Bool("install-claude", true, "also configure Claude Code .mcp.json in the repository")
	dryRun := fs.Bool("dry-run", false, "print instructions and configuration without writing files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	absRepo, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}

	absConfig, err := filepath.Abs(*configPath)
	if err != nil {
		return err
	}

	if *token == "" {
		*token = os.Getenv("HARNESSMESH_MCP_TOKEN")
		if *token == "" {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			*token = hex.EncodeToString(b)
		}
	}

	endpointURL := fmt.Sprintf("http://%s/mcp", *listen)
	if strings.HasPrefix(*listen, ":") {
		endpointURL = fmt.Sprintf("http://127.0.0.1%s/mcp", *listen)
	}

	fmt.Println("================================================================")
	fmt.Printf("  HarnessMesh v%s — ChatGPT Web Custom MCP App Integration\n", version)
	fmt.Println("================================================================")
	fmt.Printf("Repository:     %s\n", absRepo)
	fmt.Printf("Profile:        %s\n", absConfig)
	fmt.Printf("MCP Endpoint:   %s\n", endpointURL)
	fmt.Printf("Bearer Token:   %s\n", *token)
	fmt.Println()

	if !*dryRun {
		if *installClaude {
			if err := installClaudeMCP("project", absRepo); err != nil {
				fmt.Printf("Warning: could not configure Claude Code .mcp.json: %v\n", err)
			}
		}
	} else {
		fmt.Println("[dry-run] Would configure merge-safe .mcp.json for Claude Code in repository.")
	}

	fmt.Println()
	fmt.Println("ChatGPT Web Setup Instructions:")
	fmt.Println("1. Start the HarnessMesh Streamable HTTP server:")
	fmt.Printf("   harnessmesh mcp serve --caller chatgpt-browser --config %s --repo %s --listen %s --token %s\n", *configPath, *repo, *listen, *token)
	fmt.Println()
	fmt.Println("2. If hosting locally, expose via a secure tunnel (Cloudflare Tunnel, ngrok, tailscale):")
	fmt.Printf("   cloudflared tunnel --url http://%s\n", *listen)
	fmt.Println()
	fmt.Println("3. In ChatGPT Web (ChatGPT Plus/Team/Enterprise):")
	fmt.Println("   a. Open Settings > Connectors > Add MCP Connector (or enable Developer Mode)")
	fmt.Println("   b. Enter your public tunnel URL with path '/mcp' (e.g. https://<tunnel-host>/mcp)")
	fmt.Printf("   c. Select 'Bearer Token' authentication and enter: %s\n", *token)
	fmt.Println("   d. Save the connector. All HarnessMesh collaboration tools will appear in chat.")
	fmt.Println()
	fmt.Println("4. In any chat with ChatGPT:")
	fmt.Println("   - Ask ChatGPT to converse with Claude: \"Ask Claude Code to review our auth flow\"")
	fmt.Println("   - ChatGPT will invoke 'peer.converse' directly to Claude without copy/pasting!")
	fmt.Println("================================================================")
	return nil
}

func integrateAntigravity(args []string) error {
	fs := flag.NewFlagSet("integrate antigravity", flag.ContinueOnError)
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "configs/antigravity-openai-peer.json", "configuration profile to use")
	dryRun := fs.Bool("dry-run", false, "print changes without modifying files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	absRepo, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}

	absConfig, err := filepath.Abs(*configPath)
	if err != nil {
		return err
	}

	binPath, err := os.Executable()
	if err != nil {
		binPath = "harnessmesh"
	}

	// Determine agent folder: .agents if exists, otherwise .agent
	agentDirName := ".agent"
	if fi, err := os.Stat(filepath.Join(absRepo, ".agents")); err == nil && fi.IsDir() {
		agentDirName = ".agents"
	}

	mcpConfigPath := filepath.Join(absRepo, agentDirName, "mcp_config.json")
	rulePath := filepath.Join(absRepo, agentDirName, "rules", "harnessmesh.md")

	serverEntry := map[string]any{
		"command": binPath,
		"args": []string{
			"mcp",
			"serve",
			"--caller",
			"antigravity",
			"--config",
			absConfig,
			"--repo",
			absRepo,
		},
	}

	if err := mergeMCPConfig(mcpConfigPath, "harnessmesh", serverEntry, *dryRun); err != nil {
		return fmt.Errorf("configure MCP in %s: %w", mcpConfigPath, err)
	}

	if *dryRun {
		fmt.Printf("[dry-run] Would write rule to %s:\n%s\n", rulePath, antigravityRuleContent)
		fmt.Println("✓ Dry-run completed successfully.")
	} else {
		if err := os.MkdirAll(filepath.Dir(rulePath), 0755); err != nil {
			return fmt.Errorf("create rules dir: %w", err)
		}
		if err := os.WriteFile(rulePath, []byte(antigravityRuleContent), 0644); err != nil {
			return fmt.Errorf("write rule to %s: %w", rulePath, err)
		}
		fmt.Printf("✓ Successfully configured HarnessMesh MCP in %s\n", mcpConfigPath)
		fmt.Printf("✓ Successfully installed HarnessMesh peer collaboration rule in %s\n", rulePath)
		fmt.Println("Antigravity will now automatically have access to peer collaboration tools in VS Code.")
	}
	return nil
}

func installCopilotMCP(scope, repo string) error {
	binPath, err := os.Executable()
	if err != nil {
		binPath = "harnessmesh"
	}
	absRepo, _ := filepath.Abs(repo)
	targetDir := filepath.Join(absRepo, ".copilot")
	if scope == "user" {
		home, _ := os.UserHomeDir()
		targetDir = filepath.Join(home, ".copilot")
	}
	_ = os.MkdirAll(targetDir, 0755)
	cfgPath := filepath.Join(targetDir, "mcp.json")
	configData := map[string]any{
		"mcpServers": map[string]any{
			"harnessmesh": map[string]any{
				"command": binPath,
				"args":    []string{"mcp", "serve", "--caller", "copilot"},
			},
		},
	}
	raw, _ := json.MarshalIndent(configData, "", "  ")
	if err := os.WriteFile(cfgPath, raw, 0644); err != nil {
		return fmt.Errorf("write %s: %w", cfgPath, err)
	}
	fmt.Printf("✓ Successfully configured HarnessMesh MCP server for GitHub Copilot CLI in %s\n", cfgPath)
	return nil
}

func peerCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("peer subcommand required: converse, ask, review, or status")
	}
	switch args[0] {
	case "converse":
		return peerConverse(args[1:])
	case "ask":
		return peerAsk(args[1:])
	case "review":
		return peerReview(args[1:])
	case "status":
		return peerStatus(args[1:])
	default:
		return fmt.Errorf("unknown peer subcommand %q", args[0])
	}
}

func peerAsk(args []string) error {
	fs := flag.NewFlagSet("peer ask", flag.ContinueOnError)
	peerName := fs.String("peer", "", "target peer agent name (required)")
	question := fs.String("question", "", "question or inspection request (required)")
	sessionID := fs.String("session", "", "collaboration session id")
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	caller := fs.String("caller", "user", "caller agent name")
	jsonOut := fs.Bool("json", false, "output result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *peerName == "" || *question == "" {
		return errors.New("--peer and --question are required")
	}

	absRepo, _ := filepath.Abs(*repo)
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	harnesses := make(map[string]agent.Harness)
	for name, aCfg := range cfg.Agents {
		h, err := agent.NewHarness(name, aCfg, cfg.Switchyard)
		if err == nil {
			harnesses[name] = h
		}
	}

	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      absRepo,
		Projector: contextpack.New(absRepo, cfg.Context),
		Harnesses: harnesses,
	})

	ctx := context.Background()
	if *sessionID == "" {
		sess, err := eng.CreateSession(ctx, "", "CLI peer ask")
		if err != nil {
			return err
		}
		*sessionID = sess.ID
	}

	ans, err := eng.Ask(ctx, *sessionID, *caller, protocol.AskRequest{
		Peer:     *peerName,
		Question: *question,
		Context: protocol.AskContextOptions{
			IncludeDiff:      true,
			IncludeGitStatus: true,
		},
	}, 1, "")
	if err != nil {
		return err
	}

	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(ans)
	}

	fmt.Printf("[%s -> %s]: %s\n", *caller, *peerName, ans.Answer)
	return nil
}

func peerReview(args []string) error {
	fs := flag.NewFlagSet("peer review", flag.ContinueOnError)
	peerName := fs.String("peer", "", "target peer reviewer name (required)")
	sessionID := fs.String("session", "", "collaboration session id")
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	caller := fs.String("caller", "user", "caller agent name")
	focus := fs.String("focus", "", "comma-separated focus areas")
	jsonOut := fs.Bool("json", false, "output result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *peerName == "" {
		return errors.New("--peer is required")
	}

	absRepo, _ := filepath.Abs(*repo)
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	harnesses := make(map[string]agent.Harness)
	for name, aCfg := range cfg.Agents {
		h, err := agent.NewHarness(name, aCfg, cfg.Switchyard)
		if err == nil {
			harnesses[name] = h
		}
	}

	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      absRepo,
		Projector: contextpack.New(absRepo, cfg.Context),
		Harnesses: harnesses,
	})

	ctx := context.Background()
	if *sessionID == "" {
		sess, err := eng.CreateSession(ctx, "", "CLI peer review")
		if err != nil {
			return err
		}
		*sessionID = sess.ID
	}

	var focusList []string
	if *focus != "" {
		for _, f := range strings.Split(*focus, ",") {
			f = strings.TrimSpace(f)
			if f != "" {
				focusList = append(focusList, f)
			}
		}
	}

	rev, err := eng.RequestReview(ctx, *sessionID, *caller, protocol.ReviewRequestPayload{
		Peer:         *peerName,
		Focus:        focusList,
		IncludeDiff:  true,
		IncludeTests: len(cfg.Workflow.TestCommand) > 0,
	}, 1, "")
	if err != nil {
		return err
	}

	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(rev)
	}

	fmt.Printf("Review Status: %s\nSummary: %s\nFindings: %d\n", rev.Status, rev.Summary, len(rev.Findings))
	for _, f := range rev.Findings {
		fmt.Printf("  - [%s] %s (%s:%d): %s\n", strings.ToUpper(f.Severity), f.ID, f.File, f.Line, f.Claim)
	}
	return nil
}

func peerConverse(args []string) error {
	fs := flag.NewFlagSet("peer converse", flag.ContinueOnError)
	peerName := fs.String("peer", "", "target peer agent name")
	capability := fs.String("capability", "", "capability to route to")
	message := fs.String("message", "", "message or request (required)")
	expectedOutcome := fs.String("outcome", "", "expected outcome: second_opinion, review, architecture_check, debugging_help, security_analysis, validation")
	sessionID := fs.String("session", "", "collaboration session id")
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "configs/antigravity-openai-peer.json", "config file")
	caller := fs.String("caller", "antigravity", "caller agent name")
	causationID := fs.String("causation-id", "", "causation message ID")
	jsonOut := fs.Bool("json", false, "output result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *message == "" {
		return errors.New("--message is required")
	}

	absRepo, _ := filepath.Abs(*repo)
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	harnesses := make(map[string]agent.Harness)
	for name, aCfg := range cfg.Agents {
		h, err := agent.NewHarness(name, aCfg, cfg.Switchyard)
		if err == nil {
			harnesses[name] = h
		}
	}

	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      absRepo,
		Projector: contextpack.New(absRepo, cfg.Context),
		Harnesses: harnesses,
	})

	ctx := context.Background()
	if *sessionID == "" {
		sess, err := eng.CreateSession(ctx, "", "CLI peer converse")
		if err != nil {
			return err
		}
		*sessionID = sess.ID
	}

	resp, err := eng.Converse(ctx, *sessionID, *caller, protocol.ConverseRequest{
		Peer:                 *peerName,
		Capability:           *capability,
		Message:              *message,
		ExpectedResponseType: *expectedOutcome,
		CausationID:          *causationID,
		Context: protocol.ConverseContextOptions{
			IncludeDiff:      true,
			IncludeGitStatus: true,
		},
	}, 1, "")
	if err != nil {
		return err
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}

	fmt.Printf("[%s -> %s] Type: %s (Status: %s)\n", *caller, resp.Peer, resp.Type, resp.Status)
	fmt.Printf("Message ID: %s\n\n", resp.MessageID)
	fmt.Println(resp.Response)
	if len(resp.Findings) > 0 {
		fmt.Printf("\nFindings (%d):\n", len(resp.Findings))
		for _, f := range resp.Findings {
			fmt.Printf("  - [%s] %s: %s\n", strings.ToUpper(f.Severity), f.ID, f.Claim)
		}
	}
	return nil
}

func peerStatus(args []string) error {
	fs := flag.NewFlagSet("peer status", flag.ContinueOnError)
	sessionID := fs.String("session", "", "collaboration session id (required)")
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	jsonOut := fs.Bool("json", false, "output result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *sessionID == "" {
		return errors.New("--session is required")
	}

	absRepo, _ := filepath.Abs(*repo)
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config:    cfg,
		Store:     st,
		Repo:      absRepo,
		Projector: contextpack.New(absRepo, cfg.Context),
		Harnesses: map[string]agent.Harness{},
	})

	ctx := context.Background()
	status, err := eng.Status(ctx, *sessionID)
	if err != nil {
		return err
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(status)
	}

	fmt.Printf("Session %s Status:\n", status.SessionID)
	fmt.Printf("  Participants:            %s\n", strings.Join(status.Participants, ", "))
	fmt.Printf("  Open Findings:           %d\n", status.OpenFindings)
	fmt.Printf("  Disputed Findings:       %d\n", status.DisputedFindings)
	fmt.Printf("  Resolved Findings:       %d\n", status.ResolvedFindings)
	fmt.Printf("  Peer Calls:              %d\n", status.PeerCalls)
	fmt.Printf("  Remaining Peer Rounds:   %d\n", status.RemainingPeerRounds)
	return nil
}

func sessionCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("session subcommand required: list, show, resume, or stop")
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	ctx := context.Background()
	switch args[0] {
	case "list":
		sessions, err := st.ListSessions(ctx)
		if err != nil {
			return err
		}
		if len(sessions) == 0 {
			fmt.Println("No collaboration sessions found.")
			return nil
		}
		fmt.Printf("%-24s %-12s %-20s %s\n", "SESSION ID", "STATUS", "CREATED", "TASK")
		for _, s := range sessions {
			taskBrief := s.Task
			if len(taskBrief) > 40 {
				taskBrief = taskBrief[:37] + "..."
			}
			fmt.Printf("%-24s %-12s %-20s %s\n", s.ID, s.Status, s.CreatedAt.Format("2006-01-02 15:04"), taskBrief)
		}
		return nil

	case "show":
		if len(args) < 2 {
			return errors.New("session id required: harnessmesh session show <id>")
		}
		s, err := st.GetSession(ctx, args[1])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(s)

	case "messages":
		if len(args) < 2 {
			return errors.New("session id required: harnessmesh session messages <id>")
		}
		msgs, err := st.GetMessages(ctx, args[1])
		if err != nil {
			return err
		}
		if len(msgs) == 0 {
			fmt.Printf("No messages found for session %s.\n", args[1])
			return nil
		}
		fmt.Printf("Session %s Conversation Transcript (%d envelopes):\n\n", args[1], len(msgs))
		for _, m := range msgs {
			causation := ""
			if m.CausationID != "" {
				causation = fmt.Sprintf(" (causation: %s)", m.CausationID)
			}
			duration := ""
			if m.DurationMS > 0 {
				duration = fmt.Sprintf(" [%dms]", m.DurationMS)
			}
			status := ""
			if m.Status != "" {
				status = fmt.Sprintf(" (status: %s)", m.Status)
			}
			fmt.Printf("[%s] %s -> %s | type: %s%s%s%s\n",
				m.CreatedAt.Format("15:04:05.000"), m.From, m.To, m.Type, causation, status, duration)
			if len(m.Payload) > 0 {
				payloadStr := string(m.Payload)
				if len(payloadStr) > 200 {
					payloadStr = payloadStr[:197] + "..."
				}
				fmt.Printf("    payload: %s\n", payloadStr)
			}
			fmt.Println()
		}
		return nil

	case "stop":
		if len(args) < 2 {
			return errors.New("session id required: harnessmesh session stop <id>")
		}
		return st.UpdateSessionStatus(ctx, args[1], "completed", "stopped by user")

	case "resume":
		if len(args) < 2 {
			return errors.New("session id required: harnessmesh session resume <id>")
		}
		s, err := st.GetSession(ctx, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("Resuming session %s (Task: %s)\n", s.ID, s.Task)
		return nil

	default:
		return fmt.Errorf("unknown session subcommand %q", args[0])
	}
}

func findingsCmd(args []string) error {
	if len(args) < 1 {
		return errors.New("session id required: harnessmesh findings <session-id>")
	}
	sessionID := args[0]
	jsonOut := false
	if len(args) > 1 && args[1] == "--json" {
		jsonOut = true
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	findings, err := st.GetFindings(context.Background(), sessionID)
	if err != nil {
		return err
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(findings)
	}

	if len(findings) == 0 {
		fmt.Printf("No findings found for session %s.\n", sessionID)
		return nil
	}

	fmt.Printf("Findings for session %s:\n\n", sessionID)
	for _, f := range findings {
		dupInfo := ""
		if f.DuplicateOf != "" {
			dupInfo = fmt.Sprintf(" [duplicate of %s]", f.DuplicateOf)
		}
		source := ""
		if f.SourceParticipant != "" {
			source = fmt.Sprintf(" (reported by %s)", f.SourceParticipant)
		}
		fmt.Printf("[%s] %s (%s)%s%s\n", strings.ToUpper(f.Severity), f.ID, f.Status, dupInfo, source)
		if f.File != "" {
			fmt.Printf("  Location: %s:%d\n", f.File, f.Line)
		}
		fmt.Printf("  Claim: %s\n", f.Claim)
		fmt.Printf("  Evidence: %s\n", f.Evidence)
		fmt.Printf("  Recommendation: %s\n\n", f.Recommendation)
	}
	return nil
}

func evidenceCmd(args []string) error {
	if len(args) < 1 {
		return errors.New("session id required: harnessmesh evidence <session-id>")
	}
	sessionID := args[0]
	jsonOut := len(args) > 1 && args[1] == "--json"

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	evs, err := st.GetEvidence(context.Background(), sessionID)
	if err != nil {
		return err
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(evs)
	}

	if len(evs) == 0 {
		fmt.Printf("No evidence recorded for session %s.\n", sessionID)
		return nil
	}

	fmt.Printf("Evidence items for session %s:\n\n", sessionID)
	for _, ev := range evs {
		findingRef := ""
		if ev.FindingID != "" {
			findingRef = fmt.Sprintf(" (finding: %s)", ev.FindingID)
		}
		fmt.Printf("[%s] Type: %s%s\n", ev.ID, ev.Type, findingRef)
		if ev.Command != "" {
			fmt.Printf("  Command: %s (exit: %d)\n", ev.Command, ev.ExitCode)
		}
		if ev.Excerpt != "" {
			fmt.Printf("  Excerpt: %s\n", ev.Excerpt)
		}
		if ev.Result != "" {
			fmt.Printf("  Result: %s\n", ev.Result)
		}
		fmt.Println()
	}
	return nil
}

func agentsCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("agents subcommand required: list or show <name>")
	}
	fs := flag.NewFlagSet("agents", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	subcmd := args[0]
	var remaining []string
	if strings.HasPrefix(subcmd, "-") {
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return errors.New("agents subcommand required: list or show <name>")
		}
		subcmd = fs.Arg(0)
		remaining = fs.Args()[1:]
	} else {
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		remaining = fs.Args()
	}

	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	switch subcmd {
	case "list":
		fmt.Printf("%-18s %-16s %-12s %-10s %s\n", "AGENT", "ADAPTER", "ROLE", "WRITABLE", "CAPABILITIES")
		for name, a := range cfg.Agents {
			adapter := a.Kind
			if a.Adapter != "" {
				adapter = a.Adapter
			}
			role := a.Role
			if len(a.Roles) > 0 {
				role = strings.Join(a.Roles, ",")
			}
			writable := "no"
			if a.Writable {
				writable = "yes"
			}
			caps := fmt.Sprintf("read:%t write:%t review:%t ask:%t evidence:%t",
				a.Capabilities.ReadRepository,
				a.Capabilities.WriteRepository,
				a.Capabilities.Review,
				a.Capabilities.AnswerQuestions,
				a.Capabilities.SubmitEvidence)
			fmt.Printf("%-18s %-16s %-12s %-10s %s\n", name, adapter, role, writable, caps)
		}
		return nil
	case "show":
		if len(remaining) < 1 {
			return errors.New("usage: harnessmesh agents show <name>")
		}
		name := remaining[0]
		a, ok := cfg.Agents[name]
		if !ok {
			return fmt.Errorf("agent %q not found in config", name)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(a)
	default:
		return fmt.Errorf("unknown agents subcommand %q", subcmd)
	}
}

func configCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("config subcommand required: validate, migrate, or print")
	}
	switch args[0] {
	case "validate":
		fs := flag.NewFlagSet("config validate", flag.ContinueOnError)
		configPath := fs.String("config", "harnessmesh.json", "config file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		path := *configPath
		if fs.NArg() > 0 {
			path = fs.Arg(0)
		}
		cfg, err := config.Load(path)
		if err != nil {
			return fmt.Errorf("config validation failed: %w", err)
		}
		fmt.Printf("✓ Configuration file %s is valid (version %d, %d agents configured)\n", path, cfg.Version, len(cfg.Agents))
		return nil
	case "migrate":
		if len(args) < 2 {
			return errors.New("usage: harnessmesh config migrate <v1-config.json> [v2-output.json]")
		}
		v1Path := args[1]
		data, err := os.ReadFile(v1Path)
		if err != nil {
			return fmt.Errorf("read %s: %w", v1Path, err)
		}
		migrated, err := config.MigrateV1ToV2(data)
		if err != nil {
			return fmt.Errorf("migrate config: %w", err)
		}
		if len(args) > 2 {
			outPath := args[2]
			if err := os.WriteFile(outPath, migrated, 0644); err != nil {
				return fmt.Errorf("write %s: %w", outPath, err)
			}
			fmt.Printf("✓ Successfully migrated v1 config to v2 at %s\n", outPath)
		} else {
			fmt.Println(string(migrated))
		}
		return nil
	case "print":
		return printConfig(args[1:])
	default:
		return fmt.Errorf("unknown config subcommand %q", args[0])
	}
}

func doctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	configPath := fs.String("config", "configs/antigravity-openai-peer.json", "config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	failed := false
	fmt.Printf("HarnessMesh v%s doctor\n\n", version)

	// Check Antigravity integration
	agMcpFound := false
	for _, cand := range []string{".agent/mcp_config.json", ".agents/mcp_config.json"} {
		if data, err := os.ReadFile(cand); err == nil {
			var mcpMap map[string]any
			if json.Unmarshal(data, &mcpMap) == nil {
				if srvs, ok := mcpMap["mcpServers"].(map[string]any); ok && srvs["harnessmesh"] != nil {
					fmt.Printf("PASS antigravity MCP server configured (%s)\n", cand)
					agMcpFound = true
					break
				}
			}
		}
	}
	if !agMcpFound {
		fmt.Println("INFO antigravity MCP integration not found (run 'harnessmesh integrate antigravity')")
	}

	agRuleFound := false
	for _, cand := range []string{".agent/rules/harnessmesh.md", ".agents/rules/harnessmesh.md"} {
		if _, err := os.Stat(cand); err == nil {
			fmt.Printf("PASS antigravity rule installed (%s)\n", cand)
			agRuleFound = true
			break
		}
	}
	if !agRuleFound {
		fmt.Println("INFO antigravity collaboration rule not found (run 'harnessmesh integrate antigravity')")
	}

	ctx := context.Background()
	for name, a := range cfg.Agents {
		h, err := agent.NewHarness(name, a, cfg.Switchyard)
		if err != nil {
			fmt.Printf("FAIL agent %-20s adapter init failed: %v\n", name, err)
			failed = true
			continue
		}
		if err := h.Health(ctx); err != nil {
			var authErr *protocol.HarnessAuthenticationRequiredError
			if errors.As(err, &authErr) {
				fmt.Printf("WARN agent %-20s [%s] requires authentication (run '%s login' or check API key)\n", name, h.AdapterType(), h.AdapterType())
			} else {
				fmt.Printf("WARN agent %-20s [%s] %v\n", name, h.AdapterType(), err)
			}
		} else {
			fmt.Printf("PASS agent %-20s [%s] healthy\n", name, h.AdapterType())
		}
	}

	// Check model routing backends
	backends := modelrouting.BuildRegistry(cfg)
	hasSwitchyard := false
	for name, b := range backends {
		if b.Type() == "switchyard" {
			hasSwitchyard = true
			if err := b.Health(ctx); err != nil {
				fmt.Printf("FAIL model-routing switchyard [%s] %v\n", name, err)
				failed = true
			} else {
				fmt.Printf("PASS model-routing switchyard [%s] %s reachable\n", name, b.Diagnostics())
			}
		} else {
			fmt.Printf("INFO model-routing %-10s [%s] %s\n", b.Type(), name, b.Diagnostics())
		}
	}
	if !hasSwitchyard {
		fmt.Println("INFO model-routing switchyard disabled")
	}

	if _, err := exec.LookPath("git"); err != nil {
		fmt.Println("FAIL git                    not found")
		failed = true
	} else {
		fmt.Println("PASS git")
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		fmt.Printf("FAIL sqlite store           %v\n", err)
		failed = true
	} else {
		fmt.Println("PASS sqlite store")
		st.Close()
	}

	if doctorChatGPT(cfg) {
		failed = true
	}

	if doctorProvider(cfg) {
		failed = true
	}

	if failed {
		return errors.New("doctor found one or more problems")
	}
	return nil
}

// doctorChatGPT diagnoses the ChatGPT collaboration-bridge path: remote MCP
// availability, auth configuration, the chatgpt participant's role and
// capabilities, credit isolation, single-writer status, and bridge/TLS
// readiness. Returns true if it found a problem.
func doctorChatGPT(cfg *config.Config) bool {
	fmt.Println("\nChatGPT bridge:")
	failed := false

	chatgptName := cfg.ChatGPT.Participant
	if chatgptName == "" {
		for name, a := range cfg.Agents {
			if a.IsExternal() {
				chatgptName = name
				break
			}
		}
	}
	if chatgptName == "" {
		fmt.Println("INFO no external (ChatGPT-role) participant configured - run 'harnessmesh integrate chatgpt'")
		return false
	}
	aCfg, ok := cfg.Agents[chatgptName]
	if !ok {
		fmt.Printf("FAIL chatgpt.participant %q is not defined under agents\n", chatgptName)
		return true
	}

	if aCfg.IsExternal() {
		fmt.Printf("PASS participant %q execution_mode=external\n", chatgptName)
	} else {
		fmt.Printf("FAIL participant %q must have execution_mode=external\n", chatgptName)
		failed = true
	}
	if !aCfg.Writable {
		fmt.Printf("PASS participant %q is not repository-writable\n", chatgptName)
	} else {
		fmt.Printf("FAIL participant %q must not be writable (single-writer invariant)\n", chatgptName)
		failed = true
	}

	writableCount := 0
	writer := ""
	for name, a := range cfg.Agents {
		if a.Writable {
			writableCount++
			writer = name
		}
	}
	switch writableCount {
	case 0:
		fmt.Println("INFO no writable/managed executor configured yet")
	case 1:
		fmt.Printf("PASS single writer: %q\n", writer)
	default:
		fmt.Printf("FAIL %d agents are writable; single-writer invariant requires exactly 1\n", writableCount)
		failed = true
	}

	mode := creditguard.ResolveMode(cfg.ChatGPT.CreditIsolation)
	if err := creditguard.CheckParticipant(mode, chatgptName, true, aCfg.Kind); err != nil {
		fmt.Printf("FAIL credit isolation: %v\n", err)
		failed = true
	} else {
		fmt.Printf("PASS credit isolation mode=%q, adapter=%q is not a metered backend\n", mode, aCfg.Kind)
	}
	if os.Getenv("OPENAI_API_KEY") != "" {
		fmt.Println("INFO OPENAI_API_KEY is set in this environment; the ChatGPT bridge path never reads it (credit isolation is structural + enforced, not env-based)")
	}

	if cfg.Bridge.Enabled || cfg.Bridge.Listen != "" {
		fmt.Printf("PASS local VS Code bridge configured (listen=%s)\n", listenAddrOrDefault(cfg.Bridge.Listen))
		if cfg.Bridge.Token == "" && os.Getenv("HARNESSMESH_BRIDGE_TOKEN") == "" {
			fmt.Println("FAIL bridge has no token configured (bridge.token or HARNESSMESH_BRIDGE_TOKEN) - it will refuse to serve")
			failed = true
		}
	} else {
		fmt.Println("INFO local VS Code bridge not configured (harnessmesh bridge serve will use defaults)")
	}

	fmt.Println("INFO remote MCP: 'harnessmesh mcp serve --listen <host:port>' exposes /mcp (Streamable HTTP); put a TLS-terminating reverse proxy or the OpenAI-supported secure tunnel mechanism in front of it for production use - see docs/chatgpt-integration.md")

	return failed
}

func smokeTestCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh smoke-test antigravity-codex [--config <path>] [--repo <path>]")
	}
	switch strings.ToLower(args[0]) {
	case "antigravity-codex", "codex":
		return smokeTestAntigravityCodex(args[1:])
	default:
		return fmt.Errorf("unknown smoke-test target %q (supported: antigravity-codex)", args[0])
	}
}

func smokeTestAntigravityCodex(args []string) error {
	fs := flag.NewFlagSet("smoke-test antigravity-codex", flag.ContinueOnError)
	configPath := fs.String("config", "configs/antigravity-openai-peer.json", "config path")
	repo := fs.String("repo", ".", "repository path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	fmt.Println("=== HarnessMesh Smoke Test: Antigravity <-> OpenAI Codex Peer ===")
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	fmt.Printf("1. Configuration loaded: %s (%d agents configured)\n", *configPath, len(cfg.Agents))

	absRepo, _ := filepath.Abs(*repo)
	st, err := store.OpenSQLite("")
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	fmt.Println("2. SQLite collaboration store initialized.")

	// Check if codex executable is present
	codexBin, err := exec.LookPath("codex")
	if err != nil {
		fmt.Println("STATUS: NOT EXECUTED")
		fmt.Println("Reason: 'codex' executable was not found in PATH.")
		fmt.Println("Remediation: Install OpenAI Codex CLI or ensure it is accessible in PATH.")
		return nil
	}
	fmt.Printf("3. Codex executable found at: %s\n", codexBin)

	// Test Codex health / auth
	peerAgentName := "openai-reviewer"
	peerCfg, ok := cfg.Agents[peerAgentName]
	if !ok {
		peerAgentName = "codex-reviewer"
		peerCfg, ok = cfg.Agents[peerAgentName]
	}
	if !ok {
		for name, a := range cfg.Agents {
			if a.Kind == "codex" || a.Adapter == "codex" {
				peerAgentName = name
				peerCfg = a
				ok = true
				break
			}
		}
	}
	if !ok {
		return fmt.Errorf("no codex peer agent configured in %s", *configPath)
	}

	codexHarness, err := agent.NewHarness(peerAgentName, peerCfg, cfg.Switchyard)
	if err != nil {
		fmt.Println("STATUS: NOT EXECUTED")
		fmt.Printf("Reason: could not initialize Codex harness adapter: %v\n", err)
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := codexHarness.Health(ctx); err != nil {
		fmt.Println("STATUS: NOT EXECUTED")
		fmt.Printf("Reason: OpenAI Codex CLI health check did not pass: %v\n", err)
		var authErr *protocol.HarnessAuthenticationRequiredError
		if errors.As(err, &authErr) {
			fmt.Println("Remediation: Run 'codex login' or provide OPENAI_API_KEY environment variable.")
		} else {
			fmt.Println("Remediation: Check your Codex CLI installation, network connectivity, or sandbox permissions.")
		}
		return nil
	}

	fmt.Printf("4. Codex peer adapter (%s) is authenticated and healthy.\n", peerAgentName)
	_ = absRepo
	fmt.Println("STATUS: PASSED")
	return nil
}

func switchyardCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: harnessmesh switchyard <doctor|routes|config validate> [options]")
	}
	switch args[0] {
	case "doctor":
		return switchyardDoctor(args[1:])
	case "routes":
		return switchyardRoutes(args[1:])
	case "config":
		if len(args) > 1 && args[1] == "validate" {
			return switchyardConfigValidate(args[2:])
		}
		return fmt.Errorf("usage: harnessmesh switchyard config validate [--config <path>]")
	default:
		return fmt.Errorf("unknown switchyard subcommand: %s", args[0])
	}
}

func switchyardDoctor(args []string) error {
	fs := flag.NewFlagSet("switchyard doctor", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	ctx := context.Background()
	backends := modelrouting.BuildRegistry(cfg)
	var foundSwitchyard bool
	for name, b := range backends {
		if b.Type() == "switchyard" {
			foundSwitchyard = true
			fmt.Printf("Checking switchyard backend %q (%s)...\n", name, b.Diagnostics())
			if err := b.Health(ctx); err != nil {
				return fmt.Errorf("switchyard backend %q unhealthy: %w", name, err)
			}
			fmt.Printf("PASS switchyard backend %q is healthy and reachable\n", name)
		}
	}
	if !foundSwitchyard {
		if !cfg.Switchyard.Enabled {
			fmt.Println("INFO: Switchyard is disabled or not configured.")
			return nil
		}
		if err := agent.CheckSwitchyard(ctx, cfg.Switchyard); err != nil {
			return fmt.Errorf("switchyard unhealthy: %w", err)
		}
		fmt.Printf("PASS switchyard at %s is healthy\n", cfg.Switchyard.BaseURL)
	}
	return nil
}

func switchyardRoutes(args []string) error {
	fs := flag.NewFlagSet("switchyard routes", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	fmt.Printf("%-20s %-15s %-20s %-30s\n", "AGENT", "BACKEND", "ROUTE_ID", "ENDPOINT/INFO")
	for name, a := range cfg.Agents {
		backendName := "fixed"
		routeID := "default"
		endpoint := "direct"
		if a.ModelRouting != nil {
			backendName = a.ModelRouting.Backend
			if backendName == "" {
				backendName = a.ModelRouting.Type
			}
			if backendName == "" {
				backendName = "default"
			}
			if a.ModelRouting.Route != "" {
				routeID = a.ModelRouting.Route
			}
			if b, ok := cfg.ModelRoutingBackends[backendName]; ok && b.BaseURL != "" {
				endpoint = b.BaseURL
			}
		} else if a.UseSwitchyard || cfg.Switchyard.Enabled {
			backendName = "switchyard"
			if a.SwitchyardRouteID != "" {
				routeID = a.SwitchyardRouteID
			} else if cfg.Switchyard.RouteID != "" {
				routeID = cfg.Switchyard.RouteID
			}
			endpoint = cfg.Switchyard.BaseURL
		}
		fmt.Printf("%-20s %-15s %-20s %-30s\n", name, backendName, routeID, endpoint)
	}
	return nil
}

func switchyardConfigValidate(args []string) error {
	fs := flag.NewFlagSet("switchyard config validate", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}

	hasSwitchyard := false
	if cfg.Switchyard.Enabled {
		hasSwitchyard = true
		if cfg.Switchyard.BaseURL == "" {
			return fmt.Errorf("switchyard.base_url is required when switchyard.enabled is true")
		}
	}
	for name, b := range cfg.ModelRoutingBackends {
		if strings.ToLower(b.Type) == "switchyard" {
			hasSwitchyard = true
			if b.BaseURL == "" {
				return fmt.Errorf("model_routing_backends.%s.base_url is required for switchyard backend", name)
			}
		}
	}
	if !hasSwitchyard {
		fmt.Println("INFO: No Switchyard backends configured (running in fixed/external mode).")
		return nil
	}
	fmt.Println("PASS Switchyard configuration is valid.")
	return nil
}

func printConfig(args []string) error {
	fs := flag.NewFlagSet("print-config", flag.ContinueOnError)
	configPath := fs.String("config", "harnessmesh.json", "config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfigOrDefault(*configPath)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(cfg.Redacted())
}

func loadConfigOrDefault(path string) (*config.Config, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		// Return standard defaults if file does not exist
		return config.Parse([]byte(`{
			"version": 2,
			"collaboration": {"max_peer_rounds": 3, "max_peer_depth": 2, "max_peer_calls": 10},
			"workflow": {"executor": "claude", "reviewer": "codex", "max_rounds": 3},
			"agents": {
				"claude": {"kind": "claude", "role": "executor", "writable": true},
				"codex": {"kind": "codex", "role": "reviewer", "writable": false}
			}
		}`))
	}
	return config.Load(path)
}

func ensureGitRepo(repo string) error {
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--show-toplevel")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s is not a git repository: %s", repo, strings.TrimSpace(string(out)))
	}
	return nil
}

// -------------------------------------------------------------------------
// v0.3 Collaboration Space CLI Commands
// -------------------------------------------------------------------------

func spaceCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh space <list|show|create|pause|resume|stop> [options]")
	}
	switch args[0] {
	case "list":
		return spaceList(args[1:])
	case "show":
		return spaceShow(args[1:])
	case "create":
		return spaceCreate(args[1:])
	case "pause":
		return spaceLifecycleAction(args[1:], protocol.SpaceStatePaused)
	case "resume":
		return spaceLifecycleAction(args[1:], protocol.SpaceStateActive)
	case "stop":
		return spaceLifecycleAction(args[1:], protocol.SpaceStateStopped)
	default:
		return fmt.Errorf("unknown space subcommand %q", args[0])
	}
}

func spaceList(args []string) error {
	fs := flag.NewFlagSet("space list", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	spaces, err := st.ListSpaces(context.Background())
	if err != nil {
		return err
	}

	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(spaces)
	}

	if len(spaces) == 0 {
		fmt.Println("No collaboration spaces found.")
		return nil
	}

	fmt.Printf("%-24s %-12s %-16s %s\n", "SPACE ID", "STATUS", "WRITER", "TITLE")
	for _, sp := range spaces {
		fmt.Printf("%-24s %-12s %-16s %s\n", sp.ID, sp.LifecycleState, sp.WriterParticipant, sp.Title)
	}
	return nil
}

func spaceShow(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh space show <id> [--json]")
	}
	spaceID := args[0]
	jsonOut := false
	if len(args) > 1 && args[1] == "--json" {
		jsonOut = true
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	sp, err := st.GetSpace(context.Background(), spaceID)
	if err != nil {
		return err
	}

	if jsonOut {
		return json.NewEncoder(os.Stdout).Encode(sp)
	}

	fmt.Printf("Space ID:        %s\n", sp.ID)
	fmt.Printf("Title:           %s\n", sp.Title)
	fmt.Printf("Purpose:         %s\n", sp.Purpose)
	fmt.Printf("Status:          %s\n", sp.LifecycleState)
	fmt.Printf("Writer:          %s\n", sp.WriterParticipant)
	fmt.Printf("Participants (%d):\n", len(sp.Participants))
	for _, p := range sp.Participants {
		fmt.Printf("  - %-14s (adapter: %-10s mode: %-10s writable: %v)\n", p.ID, p.Adapter, p.Mode, p.Writable)
	}
	fmt.Printf("Channels (%d):\n", len(sp.Channels))
	for _, ch := range sp.Channels {
		fmt.Printf("  - #%-14s %s\n", ch.Name, ch.Description)
	}
	return nil
}

func spaceCreate(args []string) error {
	fs := flag.NewFlagSet("space create", flag.ContinueOnError)
	id := fs.String("id", "", "space ID (optional)")
	title := fs.String("title", "Collaboration Space", "space title")
	purpose := fs.String("purpose", "Multi-agent coding collaboration", "purpose")
	writer := fs.String("writer", "antigravity", "writer participant ID")
	configPath := fs.String("config", "harnessmesh.json", "config file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, _ := loadConfigOrDefault(*configPath)
	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	eng := collaboration.NewEngine(collaboration.EngineConfig{
		Config: cfg,
		Store:  st,
	})

	participants := make(map[string]protocol.SpaceParticipant)
	if cfg != nil {
		for name, a := range cfg.Agents {
			mode := protocol.ParticipantModeActive
			if !a.Writable {
				mode = protocol.ParticipantModeOnDemand
			}
			participants[name] = protocol.SpaceParticipant{
				ID:       name,
				Adapter:  a.Kind,
				Mode:     mode,
				Writable: a.Writable,
			}
		}
	}
	if len(participants) == 0 {
		participants[*writer] = protocol.SpaceParticipant{
			ID:       *writer,
			Adapter:  "antigravity",
			Mode:     protocol.ParticipantModeActive,
			Writable: true,
		}
	}

	sp, err := eng.SpaceService().CreateSpace(context.Background(), *id, ".", *title, *purpose, *writer, participants)
	if err != nil {
		return err
	}

	fmt.Printf("✓ Created collaboration space: %s (channels: %d, participants: %d)\n", sp.ID, len(sp.Channels), len(sp.Participants))
	return nil
}

func spaceLifecycleAction(args []string, state protocol.SpaceLifecycleState) error {
	if len(args) == 0 {
		return fmt.Errorf("space ID required")
	}
	spaceID := args[0]
	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.UpdateSpaceLifecycle(context.Background(), spaceID, state); err != nil {
		return err
	}
	fmt.Printf("✓ Space %s state updated to: %s\n", spaceID, state)
	return nil
}

func channelCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh channel <list|create|show> [options]")
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("channel list", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		jsonOut := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" {
			return errors.New("--space is required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		channels, err := st.ListChannels(context.Background(), *spaceID)
		if err != nil {
			return err
		}
		if *jsonOut {
			return json.NewEncoder(os.Stdout).Encode(channels)
		}
		for _, ch := range channels {
			fmt.Printf("#%-16s %s\n", ch.Name, ch.Description)
		}
		return nil

	case "create":
		fs := flag.NewFlagSet("channel create", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		name := fs.String("name", "", "channel name (required)")
		desc := fs.String("description", "", "channel description")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" || *name == "" {
			return errors.New("--space and --name are required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		ch := &protocol.Channel{
			ID:          *name,
			SpaceID:     *spaceID,
			Name:        *name,
			Description: *desc,
			Visibility:  protocol.ChannelVisibilityAll,
			CreatedBy:   "cli",
		}
		if err := st.CreateChannel(context.Background(), ch); err != nil {
			return err
		}
		fmt.Printf("✓ Created channel #%s in space %s\n", *name, *spaceID)
		return nil

	default:
		return fmt.Errorf("unknown channel subcommand %q", args[0])
	}
}

func threadCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh thread <list|show|reply> [options]")
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("thread list", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		channelID := fs.String("channel", "", "channel name/ID (optional)")
		jsonOut := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" {
			return errors.New("--space is required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		threads, err := st.ListThreads(context.Background(), *spaceID, *channelID)
		if err != nil {
			return err
		}
		if *jsonOut {
			return json.NewEncoder(os.Stdout).Encode(threads)
		}
		for _, th := range threads {
			fmt.Printf("%-24s #%-12s %-8s %s\n", th.ID, th.ChannelID, th.Status, th.Title)
		}
		return nil

	case "show":
		if len(args) < 2 {
			return errors.New("usage: harnessmesh thread show <thread-id> [--space <space-id>]")
		}
		threadID := args[1]
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		th, err := st.GetThread(context.Background(), threadID)
		if err != nil {
			return err
		}
		msgs, err := st.GetSpaceMessages(context.Background(), th.SpaceID, th.ChannelID, threadID, 100)
		if err != nil {
			return err
		}
		fmt.Printf("Thread: %s (Title: %s, Channel: #%s, Status: %s)\n", th.ID, th.Title, th.ChannelID, th.Status)
		fmt.Println("---------------------------------------------------------------------")
		for _, m := range msgs {
			fmt.Printf("[%s] %s -> %s: %s\n", m.CreatedAt.Format("15:04:05"), m.From, m.To, string(m.Payload))
		}
		return nil

	case "reply":
		fs := flag.NewFlagSet("thread reply", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		channelID := fs.String("channel", "", "channel name/ID (required)")
		threadID := fs.String("thread", "", "thread ID (required)")
		message := fs.String("message", "", "reply message (required)")
		from := fs.String("from", "human", "from participant")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" || *threadID == "" || *message == "" {
			return errors.New("--space, --thread, and --message are required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		eng := collaboration.NewEngine(collaboration.EngineConfig{Store: st})
		resp, err := eng.PublishReply(context.Background(), *spaceID, *channelID, *threadID, *from, *message, nil, nil)
		if err != nil {
			return err
		}
		fmt.Printf("✓ Reply published (message: %s, thread: %s)\n", resp.MessageID, resp.ThreadID)
		return nil

	default:
		return fmt.Errorf("unknown thread subcommand %q", args[0])
	}
}

func inboxCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh inbox list --space <id> [--participant <name>] [--unread]")
	}
	fs := flag.NewFlagSet("inbox list", flag.ContinueOnError)
	spaceID := fs.String("space", "", "space ID (required)")
	participant := fs.String("participant", "antigravity", "participant ID")
	unread := fs.Bool("unread", false, "unread only")
	jsonOut := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *spaceID == "" {
		return errors.New("--space is required")
	}

	st, err := store.OpenSQLite("")
	if err != nil {
		return err
	}
	defer st.Close()

	eng := collaboration.NewEngine(collaboration.EngineConfig{Store: st})
	inbox, err := eng.GetInbox(context.Background(), *spaceID, *participant, nil, *unread)
	if err != nil {
		return err
	}

	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(inbox)
	}

	fmt.Printf("Inbox for %s in space %s (Total: %d):\n", *participant, *spaceID, len(inbox.Items))
	for _, it := range inbox.Items {
		flag := " "
		if it.MentionsMe {
			flag = "@"
		}
		fmt.Printf("%s [%s] from %-12s #%-12s: %s\n", flag, it.CreatedAt.Format("15:04"), it.From, it.ChannelID, it.Summary)
	}
	return nil
}

func subscriptionsCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh subscriptions <list|add|remove> [options]")
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("subscriptions list", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		participant := fs.String("participant", "", "optional participant filter")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" {
			return errors.New("--space is required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()

		var subs []protocol.Subscription
		if *participant != "" {
			subs, err = st.GetParticipantSubscriptions(context.Background(), *spaceID, *participant)
		} else {
			subs, err = st.GetSubscriptions(context.Background(), *spaceID)
		}
		if err != nil {
			return err
		}
		for _, s := range subs {
			fmt.Printf("%-24s %-12s channels: %v events: %v\n", s.ID, s.ParticipantID, s.Channels, s.EventTypes)
		}
		return nil

	case "add":
		fs := flag.NewFlagSet("subscriptions add", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		participant := fs.String("participant", "", "participant ID (required)")
		channelsStr := fs.String("channels", "", "comma-separated channels")
		eventsStr := fs.String("events", "", "comma-separated event types")
		scopeStr := fs.String("scope", "", "comma-separated scope patterns")
		modeStr := fs.String("mode", "active", "activity mode (active, passive, reviewer, coordinator)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" {
			return errors.New("--space is required")
		}
		if *participant == "" {
			return errors.New("--participant is required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()

		var channels []string
		if *channelsStr != "" {
			for _, c := range strings.Split(*channelsStr, ",") {
				if tr := strings.TrimSpace(c); tr != "" {
					channels = append(channels, tr)
				}
			}
		}
		var events []string
		if *eventsStr != "" {
			for _, e := range strings.Split(*eventsStr, ",") {
				if tr := strings.TrimSpace(e); tr != "" {
					events = append(events, tr)
				}
			}
		}
		var scopes []string
		if *scopeStr != "" {
			for _, s := range strings.Split(*scopeStr, ",") {
				if tr := strings.TrimSpace(s); tr != "" {
					scopes = append(scopes, tr)
				}
			}
		}
		sub := &protocol.Subscription{
			ID:            fmt.Sprintf("sub_%d", time.Now().UnixNano()),
			SpaceID:       *spaceID,
			ParticipantID: *participant,
			Channels:      channels,
			EventTypes:    events,
			ScopePatterns: scopes,
			Mode:          protocol.ParticipantActivityMode(*modeStr),
			CreatedAt:     time.Now().UTC(),
		}
		if err := st.SaveSubscription(context.Background(), sub); err != nil {
			return err
		}
		fmt.Printf("✓ Created subscription %s for participant %s in space %s\n", sub.ID, sub.ParticipantID, *spaceID)
		return nil

	case "remove":
		fs := flag.NewFlagSet("subscriptions remove", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		id := fs.String("id", "", "subscription ID")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		subID := *id
		if subID == "" && len(fs.Args()) > 0 {
			subID = fs.Args()[0]
		}
		if *spaceID == "" {
			return errors.New("--space is required")
		}
		if subID == "" {
			return errors.New("subscription ID is required (use --id <id> or provide as argument)")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.DeleteSubscription(context.Background(), *spaceID, subID); err != nil {
			return err
		}
		fmt.Printf("✓ Removed subscription %s from space %s\n", subID, *spaceID)
		return nil

	default:
		return fmt.Errorf("unknown subscriptions subcommand %q", args[0])
	}
}

func decideCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: harnessmesh decide <list|propose|accept> [options]")
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("decide list", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		jsonOut := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" {
			return errors.New("--space is required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		decs, err := st.ListDecisions(context.Background(), *spaceID)
		if err != nil {
			return err
		}
		if *jsonOut {
			return json.NewEncoder(os.Stdout).Encode(decs)
		}
		for _, d := range decs {
			fmt.Printf("%-20s %-12s proposed_by: %-12s %s\n", d.ID, d.Status, d.ProposedBy, d.Title)
		}
		return nil

	case "propose":
		fs := flag.NewFlagSet("decide propose", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		title := fs.String("title", "", "decision title (required)")
		statement := fs.String("statement", "", "decision statement (required)")
		rationale := fs.String("rationale", "", "decision rationale")
		from := fs.String("from", "human", "proposer participant ID")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" || *title == "" || *statement == "" {
			return errors.New("--space, --title, and --statement are required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		eng := collaboration.NewEngine(collaboration.EngineConfig{Store: st})
		d, err := eng.CreateDecision(context.Background(), *spaceID, *title, *statement, *rationale, *from, nil)
		if err != nil {
			return err
		}
		fmt.Printf("✓ Proposed decision: %s (%s)\n", d.ID, d.Title)
		return nil

	case "accept":
		fs := flag.NewFlagSet("decide accept", flag.ContinueOnError)
		spaceID := fs.String("space", "", "space ID (required)")
		decisionID := fs.String("decision", "", "decision ID (required)")
		from := fs.String("from", "human", "accepting participant ID")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *spaceID == "" || *decisionID == "" {
			return errors.New("--space and --decision are required")
		}
		st, err := store.OpenSQLite("")
		if err != nil {
			return err
		}
		defer st.Close()
		eng := collaboration.NewEngine(collaboration.EngineConfig{Store: st})
		d, err := eng.AcceptDecision(context.Background(), *spaceID, *decisionID, *from)
		if err != nil {
			return err
		}
		fmt.Printf("✓ Accepted decision: %s (status: %s)\n", d.ID, d.Status)
		return nil

	default:
		return fmt.Errorf("unknown decide subcommand %q", args[0])
	}
}
