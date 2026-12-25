package install

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// The bootstrap routing contract (framework/hooks.md §Bootstrap Contract): the
// injected concepts.md carries a trigger routing table and a guide catalog whose
// rows name the command package and guide files for each trigger. These tests
// assert the closure that makes the bootstrap sufficient as an entry control point.

var bootstrapRoutingSectionStart = "## Trigger Routing"

var bootstrapFirstCellTokenPattern = regexp.MustCompile("`([^`]+)`")

var bootstrapFrameworkPathPattern = regexp.MustCompile("`(framework/[a-z_/]+\\.md)`")

var bootstrapMarkdownTokenPattern = regexp.MustCompile("`([^`]+\\.md)`")

var bootstrapGoldenTriggers = []string{
	"validate@{target}",
	"validate@{target}:check-{n}",
	"validate@{target}:{keyword}",
	"verify@{unit}",
	"verify@{unit}:{keyword}",
	"verify@{rule}",
	"revalidate@{unit}",
	"reverify@{unit}",
	"promote@{target}",
	"fresh@{target}",
	"fresh@candidate",
	"fresh@stable",
	"fresh@all",
	"validate@all",
	"revalidate@all",
	"verify@all",
	"reverify@all",
	"deps@all",
	"deps@{unit}",
	"deps@{rule}",
	"spec_flow_update",
	"spec_flow_version",
	"issue@{n}",
	"issue@{selector}",
}

// The bootstrap payload budget (framework/hooks.md §Bootstrap Contract): the
// injected payload must stay under the tightest supported platform hook-output
// cap. Claude Code caps hook additionalContext at 10,000 characters with no
// override; Codex spills additionalContext above 2,500 tokens by default
// (approx_token_count = ceil(bytes/4)). The 9,000-character budget carries a
// 10% margin under both.

const bootstrapPayloadCharacterBudget = 9000

const codexDefaultContextTokenLimit = 2500

const bootstrapInjectionPreamble = "<SPECFLOW_CONCEPTS>\nThis project uses SpecFlow to manage design documents.\n\n**Below is the SpecFlow session bootstrap — read it before starting work. It states the operating rules and routes each supported trigger to its command package, which you read on demand:**\n\n"

func TestBootstrapPayloadFitsPlatformHookCaps(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "concepts.md"))
	if err != nil {
		t.Fatalf("read framework/concepts.md: %v", err)
	}
	payload := bootstrapInjectionPreamble + string(content) + "\n</SPECFLOW_CONCEPTS>"

	if chars := utf8.RuneCountInString(payload); chars > bootstrapPayloadCharacterBudget {
		t.Fatalf("bootstrap payload is %d characters, over the %d-character budget (Claude Code caps hook additionalContext at 10,000 characters)", chars, bootstrapPayloadCharacterBudget)
	}
	if tokens := (len(payload) + 3) / 4; tokens > codexDefaultContextTokenLimit {
		t.Fatalf("bootstrap payload estimates %d tokens (ceil(bytes/4)), over the Codex default %d-token spill threshold", tokens, codexDefaultContextTokenLimit)
	}

	templateBytes, err := os.ReadFile(filepath.Join(repoRoot, "templates", ".codex", "hooks.json"))
	if err != nil {
		t.Fatalf("read templates/.codex/hooks.json: %v", err)
	}
	if strings.Contains(string(templateBytes), "additionalContextLimit") {
		t.Fatalf("Codex hook must use the platform's default context limit: %s", templateBytes)
	}
}

func TestBootstrapInjectionPreambleMatchesHook(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	hook, err := os.ReadFile(filepath.Join(repoRoot, "hooks", "session-start"))
	if err != nil {
		t.Fatalf("read hooks/session-start: %v", err)
	}
	expectedAssignment := `session_context="` + strings.ReplaceAll(bootstrapInjectionPreamble, "\n", `\n`) + `${concepts_escaped}\n</SPECFLOW_CONCEPTS>"`
	if !strings.Contains(string(hook), expectedAssignment) {
		t.Fatalf("hooks/session-start preamble drifted from the payload measured by this test")
	}
}

// TestBootstrapContractBudgetAlignment keeps the Bootstrap Contract numbers in
// framework/hooks.md and the constants this package enforces in sync. The
// patterns deliberately parse the contract's size-budget sentence: if that
// sentence is reworded, update the pattern and the wording together.

var (
	bootstrapContractBudgetPattern = regexp.MustCompile("must stay within ([0-9][0-9,]*) characters")
	bootstrapContractMarginPattern = regexp.MustCompile("is a ([0-9]+)% margin")
	claudeContextCapPattern        = regexp.MustCompile("caps hook `additionalContext` at ([0-9][0-9,]*) characters")
	codexContextLimitPattern       = regexp.MustCompile("spills `additionalContext` above ([0-9][0-9,]*) tokens by default")
)

func TestBootstrapContractBudgetAlignment(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "hooks.md"))
	if err != nil {
		t.Fatalf("read framework/hooks.md: %v", err)
	}
	contract := string(content)

	budget := parseContractNumber(t, bootstrapContractBudgetPattern, contract, "bootstrap payload budget")
	marginPercent := parseContractNumber(t, bootstrapContractMarginPattern, contract, "budget margin percentage")
	claudeCap := parseContractNumber(t, claudeContextCapPattern, contract, "Claude Code hook-output cap")
	codexLimit := parseContractNumber(t, codexContextLimitPattern, contract, "Codex additionalContext token limit")

	if budget != bootstrapPayloadCharacterBudget {
		t.Fatalf("Bootstrap Contract budget is %d characters but the enforcement constant is %d; keep framework/hooks.md and this test in sync", budget, bootstrapPayloadCharacterBudget)
	}
	if codexLimit != codexDefaultContextTokenLimit {
		t.Fatalf("Bootstrap Contract Codex limit is %d tokens but the enforcement constant is %d; keep framework/hooks.md and this test in sync", codexLimit, codexDefaultContextTokenLimit)
	}
	if budget*100 > claudeCap*(100-marginPercent) {
		t.Fatalf("Bootstrap Contract budget %d characters does not keep the declared %d%% margin under the Claude Code cap of %d characters", budget, marginPercent, claudeCap)
	}
}

func parseContractNumber(t *testing.T, pattern *regexp.Regexp, content, what string) int {
	t.Helper()
	match := pattern.FindStringSubmatch(content)
	if match == nil {
		t.Fatalf("framework/hooks.md is missing the %s wording this test parses; update the contract sentence or this test's pattern", what)
	}
	value, err := strconv.Atoi(strings.ReplaceAll(match[1], ",", ""))
	if err != nil {
		t.Fatalf("parse %s value %q: %v", what, match[1], err)
	}
	return value
}

func TestBootstrapRoutingClosure(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	conceptsPath := filepath.Join(repoRoot, "framework", "concepts.md")
	content, err := os.ReadFile(conceptsPath)
	if err != nil {
		t.Fatalf("read framework/concepts.md: %v", err)
	}

	section := bootstrapRoutingSection(t, string(content))
	rows := bootstrapRoutingRows(section)
	if len(rows) < 15 {
		t.Fatalf("expected the routing table to cover the supported triggers, got %d rows:\n%s", len(rows), section)
	}

	seen := map[string]bool{}
	for _, row := range rows {
		cells := strings.Split(row, "|")
		if len(cells) < 4 {
			t.Fatalf("routing row is missing columns: %s", row)
		}
		firstCell := cells[1]
		for _, match := range bootstrapFirstCellTokenPattern.FindAllStringSubmatch(firstCell, -1) {
			seen[match[1]] = true
		}

		paths := bootstrapFrameworkPathPattern.FindAllStringSubmatch(row, -1)
		if len(paths) == 0 {
			t.Fatalf("routing row names no command package file: %s", row)
		}
		for _, match := range bootstrapMarkdownTokenPattern.FindAllStringSubmatch(row, -1) {
			if !strings.HasPrefix(match[1], "framework/") {
				t.Fatalf("routing row uses an unqualified markdown package path %q: %s", match[1], row)
			}
		}
		for _, match := range paths {
			relPath := match[1]
			info, statErr := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
			if statErr != nil {
				t.Fatalf("routing row package file %s does not exist: %v", relPath, statErr)
			}
			if info.Size() == 0 {
				t.Fatalf("routing row package file %s is empty", relPath)
			}
		}
	}

	for _, trigger := range bootstrapGoldenTriggers {
		if !seen[trigger] {
			t.Fatalf("supported trigger %s is missing from the bootstrap routing table:\n%s", trigger, section)
		}
	}
}

func TestBootstrapRoutingSemantics(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "concepts.md"))
	if err != nil {
		t.Fatalf("read framework/concepts.md: %v", err)
	}
	text := string(content)
	section := bootstrapRoutingSection(t, text)

	requireText(t, text, "- unit: **fork/create → edit → validate → verify → promote**")
	requireText(t, text, "- rule: **fork/create → edit → validate → promote**")
	requireText(t, text, "Deletion is an ordinary file edit")
	requireText(t, text, "Read-only requests remain read-only")
	requireText(t, text, "a **mirror publication**: for the promoted unit the stable file set becomes the candidate file set")

	assertRoute := func(trigger string, required, forbidden []string) {
		t.Helper()
		row := bootstrapRouteForTrigger(t, section, trigger)
		for _, value := range required {
			requireText(t, row, value)
		}
		for _, value := range forbidden {
			if strings.Contains(row, value) {
				t.Fatalf("route %s must not contain %q: %s", trigger, value, row)
			}
		}
	}

	assertRoute("validate@{target}", []string{"specflowctl resolve --target {target}", "full run", "framework/verification_scope.md", "framework/unit_validate_checklist.md", "framework/rule_validate_checklist.md"}, nil)
	assertRoute("validate@{target}:check-{n}", []string{"specflowctl resolve --target {target}", "framework/verification_scope.md", "framework/unit_validate_checklist.md", "framework/rule_validate_checklist.md", "§Targeted Runs"}, []string{"framework/validation_cache.md", "gate-plan"})
	assertRoute("verify@{unit}", []string{"discover evidence paths", "input manifest", "full run", "--inputs-file", "framework/verification_scope.md", "framework/unit_verify_checklist.md", "framework/shared_judgments.md"}, nil)
	assertRoute("verify@{unit}:{keyword}", []string{"framework/verification_scope.md", "framework/unit_verify_checklist.md", "framework/shared_judgments.md", "§Targeted Runs"}, []string{"framework/validation_cache.md", "gate-plan"})
	assertRoute("verify@{rule}", []string{"no verify", "validate@{rule}", "framework/verification_scope.md"}, nil)
	assertRoute("revalidate@{unit}", []string{"specflowctl resolve --target {target}", "delta", "framework/verification_scope.md", "framework/unit_validate_checklist.md"}, []string{"framework/rule_validate_checklist.md"})
	assertRoute("reverify@{unit}", []string{"Preview delta scope", "discover affected evidence", "--inputs-file", "framework/verification_scope.md", "framework/unit_verify_checklist.md", "framework/shared_judgments.md"}, nil)
	assertRoute("promote@{target}", []string{"specflowctl resolve --target {target}", "framework/unit_promote_workflow.md", "framework/rule_promote_workflow.md", "applicable gates only"}, nil)
	assertRoute("fresh@{target}", []string{"For `{target}`, resolve via `framework/commands.md`", "`specflowctl fresh`", "framework/validation_cache.md"}, nil)
	for _, batchTrigger := range []string{"validate@all", "revalidate@all", "verify@all", "reverify@all"} {
		assertRoute(batchTrigger, []string{"Batch current-layer gates", "fresh --scope all", "framework/operations/batch_gates.md", "target checklist"}, []string{"gate-plan", "gate-mission", "gate-submit", "gate-finalize"})
	}
	assertRoute("issue@{n}", []string{"framework/operations/issues.md"}, nil)
	assertRoute("issue@{selector}", []string{"framework/operations/issues.md"}, nil)

	for _, metaTrigger := range []string{"`spec_flow_review`", "`spec_flow_review:full`", "`spec_flow_design_review`"} {
		if strings.Contains(section, metaTrigger) {
			t.Fatalf("meta-governance trigger %s belongs to project entry instructions, not bootstrap routing", metaTrigger)
		}
	}
}

func TestBatchGateProtocolPresent(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "operations", "batch_gates.md"))
	if err != nil {
		t.Fatalf("read framework/operations/batch_gates.md: %v", err)
	}
	text := string(content)
	for _, required := range []string{
		"validate@all",
		"revalidate@all",
		"verify@all",
		"reverify@all",
		"current layer",
		"executes exactly one review-only round",
		"No truth file is edited during the round.",
		"recorded as a **round blocker**",
		"No finding is fixed, forked, or re-checked in the round.",
		"each finalized target still writes its standard report to its result file",
		"Stable truth is never edited.",
		"Round Re-check Boundary",
		"authorizes only the current review round",
		"never authorizes a truth edit, fix, fork, or re-check",
		"no target is re-checked merely because a round ran",
		"never promotes automatically",
	} {
		requireText(t, text, required)
	}
	for _, forbidden := range []string{
		"Automatic Re-check Authorization",
		"the next round's automatic re-check",
		"automatically re-runs the affected targets",
		"approved by default",
		"serial application of the round's P0/P1 fixes",
		"apply the round's P0/P1 fixes",
		"fixes applied (pending re-check)",
	} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("framework/operations/batch_gates.md must not contain %q: single-round batches end without automatic re-check", forbidden)
		}
	}
	for _, name := range []string{"commands.md", "verification_scope.md"} {
		file, err := os.ReadFile(filepath.Join(repoRoot, "framework", name))
		if err != nil {
			t.Fatalf("read framework/%s: %v", name, err)
		}
		for _, trigger := range []string{"validate@all", "revalidate@all", "verify@all", "reverify@all"} {
			requireText(t, string(file), trigger)
		}
	}
}

// Phase procedures stay in the packages named by the bootstrap. Removing them
// from startup must not remove the execution controls themselves.
func TestBootstrapGateProceduresRemainInRoutedPackages(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	readPackage := func(name string) string {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(repoRoot, "framework", name))
		if err != nil {
			t.Fatalf("read framework/%s: %v", name, err)
		}
		return string(content)
	}
	bootstrap := readPackage("concepts.md")
	for _, command := range []string{"gate-plan", "gate-mission", "gate-submit", "gate-finalize"} {
		if strings.Contains(bootstrap, command) {
			t.Fatalf("phase execution command %s belongs in the routed packages, not the bootstrap", command)
		}
	}
	for _, checklist := range []string{"unit_validate_checklist.md", "rule_validate_checklist.md", "unit_verify_checklist.md"} {
		t.Run(checklist, func(t *testing.T) {
			content := readPackage(checklist)
			for _, required := range []string{
				"specflowctl gate-plan --gate",
				"one per report kind and lens",
				"reusing accepted public tasks and waiting for assigned tasks",
				"gate-mission --run <run_id> --keys",
				"one independent reviewer",
				"gate-submit --run <run_id>",
				"gate-mission --run <run_id> --final",
				"gate-finalize --run <run_id>",
			} {
				requireText(t, content, required)
			}
		})
	}
	scope := readPackage("verification_scope.md")
	for _, required := range []string{
		"specflowctl next --unit <name>",
		"gate-plan --mode delta --preview",
		"Discover related tests, callers, callees and context dependencies for the work to execute",
		"Give the actual plan the repo-relative paths via `--inputs-file`",
		"one `--focus KEY` per selected report key",
		"does not write or submit a report",
		"extends the open run in place",
		"only the uncovered key re-missions with the extended refs",
		"only when `gate-status` reports next action `finalize`",
		"`finalize` when ready to publish",
		"Focused unit checks use the same missions",
		"Targeted rule checks run directly in the main agent session",
	} {
		requireText(t, scope, required)
	}
	shared := readPackage("shared_judgments.md")
	for _, required := range []string{"public", "design", "architecture", "unit-private design", "waits for the assigned run"} {
		requireText(t, shared, required)
	}
}

func TestBootstrapImpactDiscoveryBoundary(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")

	concepts, err := os.ReadFile(filepath.Join(repoRoot, "framework", "concepts.md"))
	if err != nil {
		t.Fatal(err)
	}
	conceptsText := strings.ToLower(string(concepts))
	for _, required := range []string{
		"pause affected implementation mutations and follow `framework/recovery_patterns.md`",
		"read-only diagnosis may continue",
	} {
		requireText(t, conceptsText, required)
	}

	recovery, err := os.ReadFile(filepath.Join(repoRoot, "framework", "recovery_patterns.md"))
	if err != nil {
		t.Fatal(err)
	}
	recoveryText := strings.ToLower(string(recovery))
	for _, required := range []string{
		"pause affected implementation mutations",
		"read-only diagnosis may continue",
		"affected units/rules",
		"no-impact basis",
		"shared files alone do not establish impact",
		"reading or creating a candidate does not expand authorization",
		"recorded basis and authorization are clear",
	} {
		requireText(t, recoveryText, required)
	}
}

func TestFreshTargetResolutionContract(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "commands.md"))
	if err != nil {
		t.Fatalf("read framework/commands.md: %v", err)
	}
	text := string(content)

	for _, required := range []string{
		"### Existing-Target Resolution for `fresh@{target}`",
		"docs/specs/units/{candidate,stable}/unit_{target}.md",
		"docs/specs/rules/{candidate,stable}/{target}.md",
		"docs/specs/rules/{candidate,stable}/g_rule_{target}.md",
		"docs/specs/rules/{candidate,stable}/b_rule_{target}.md",
		"specflowctl fresh --unit {target}",
		"specflowctl fresh --rule {rule_id}",
		"Ambiguous. List every matching path and ask the user to choose.",
		"Report that the target does not exist.",
		"Never run bare `specflowctl fresh` for `fresh@{target}`",
	} {
		requireText(t, text, required)
	}
}

// TestBootstrapContractRequiredContent guards the Bootstrap Contract's
// identity and key-terms categories and the guide catalog in the trigger and
// guide routing category (framework/hooks.md §Bootstrap Contract items 1-2
// and item 5): these normative statements stay in the injected bootstrap, and
// the payload budget counts them.
func TestBootstrapContractRequiredContent(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "concepts.md"))
	if err != nil {
		t.Fatalf("read framework/concepts.md: %v", err)
	}
	text := string(content)
	requireText(t, text, "consensus protocol between the user and the agent")
	requireText(t, text, "independently governed engineering responsibility")
	requireText(t, text, "reusable shared constraints")
	requireText(t, text, "## Guides")
	requireText(t, text, "framework/guidance/project-framing/GUIDE.md")
}

// TestBootstrapEditingStandardPresent guards the Editing the Bootstrap rules in
// framework/hooks.md. The standard is the authoring rule for bootstrap edits; a
// review cannot enforce a rule that has been silently removed.
func TestBootstrapEditingStandardPresent(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "hooks.md"))
	if err != nil {
		t.Fatalf("read framework/hooks.md: %v", err)
	}
	text := string(content)
	for _, required := range []string{
		"### Editing the Bootstrap",
		"Keep routing, move procedure",
		"Compression preserves normative force",
		"Removal keeps an owner and a pointer",
		"Record the clause map",
	} {
		requireText(t, text, required)
	}
}

func TestBootstrapGuideCatalogClosure(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "concepts.md"))
	if err != nil {
		t.Fatalf("read framework/concepts.md: %v", err)
	}
	section := bootstrapGuideSection(t, string(content))
	seen := map[string]bool{}
	for _, line := range strings.Split(section, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") || strings.Contains(trimmed, "---") {
			continue
		}
		cells := strings.Split(trimmed, "|")
		if len(cells) < 4 || strings.TrimSpace(cells[2]) == "" {
			t.Fatalf("guide catalog row is missing a purpose or trigger: %s", trimmed)
		}
		for _, match := range bootstrapMarkdownTokenPattern.FindAllStringSubmatch(trimmed, -1) {
			path := match[1]
			if !strings.HasPrefix(path, "framework/") {
				t.Fatalf("guide catalog uses an unqualified markdown path %q: %s", path, trimmed)
			}
			info, statErr := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(path)))
			if statErr != nil {
				t.Fatalf("guide catalog file %s does not exist: %v", path, statErr)
			}
			if info.Size() == 0 {
				t.Fatalf("guide catalog file %s is empty", path)
			}
			seen[path] = true
		}
	}
	for _, required := range []string{
		"framework/agent_suggestion_rules.md",
		"framework/recovery_patterns.md",
		"framework/guidance/project-framing/GUIDE.md",
		"framework/guidance/project-inception/GUIDE.md",
		"framework/guidance/scope-cutting/GUIDE.md",
		"framework/guidance/solution-design/GUIDE.md",
	} {
		if !seen[required] {
			t.Fatalf("guide catalog is missing %s", required)
		}
	}
}

func bootstrapRouteForTrigger(t *testing.T, section, trigger string) string {
	t.Helper()
	for _, row := range bootstrapRoutingRows(section) {
		cells := strings.Split(row, "|")
		if len(cells) < 4 {
			continue
		}
		for _, match := range bootstrapFirstCellTokenPattern.FindAllStringSubmatch(cells[1], -1) {
			if match[1] == trigger {
				return row
			}
		}
	}
	t.Fatalf("routing row for %s not found", trigger)
	return ""
}

func requireText(t *testing.T, content, required string) {
	t.Helper()
	if !strings.Contains(content, required) {
		t.Fatalf("required text %q is missing", required)
	}
}

func TestBootstrapRoutesEveryTriggerToAPackage(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	content, err := os.ReadFile(filepath.Join(repoRoot, "framework", "concepts.md"))
	if err != nil {
		t.Fatalf("read framework/concepts.md: %v", err)
	}
	for _, row := range bootstrapRoutingRows(bootstrapRoutingSection(t, string(content))) {
		cells := strings.Split(row, "|")
		if len(cells) < 4 {
			t.Fatalf("routing row is missing columns: %s", row)
		}
		if !strings.Contains(row, "`framework/") {
			t.Fatalf("routing row does not name a framework command package: %s", row)
		}
	}
}

func bootstrapRoutingSection(t *testing.T, content string) string {
	t.Helper()
	start := strings.Index(content, bootstrapRoutingSectionStart)
	if start < 0 {
		t.Fatalf("framework/concepts.md is missing the %q section", bootstrapRoutingSectionStart)
	}
	rest := content[start:]
	afterHeading := rest[len(bootstrapRoutingSectionStart):]
	if end := strings.Index(afterHeading, "\n## "); end >= 0 {
		return rest[:len(bootstrapRoutingSectionStart)+end]
	}
	return rest
}

func bootstrapGuideSection(t *testing.T, content string) string {
	t.Helper()
	const heading = "## Guides"
	start := strings.Index(content, heading)
	if start < 0 {
		t.Fatalf("framework/concepts.md is missing the %q section", heading)
	}
	rest := content[start:]
	afterHeading := rest[len(heading):]
	if end := strings.Index(afterHeading, "\n## "); end >= 0 {
		return rest[:len(heading)+end]
	}
	return rest
}

func bootstrapRoutingRows(section string) []string {
	var rows []string
	for _, line := range strings.Split(section, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		if strings.Contains(trimmed, "---") {
			continue
		}
		if strings.Contains(trimmed, "Trigger") && strings.Contains(trimmed, "First action") {
			continue
		}
		rows = append(rows, trimmed)
	}
	return rows
}
