package install

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/buildrelease"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/toolingfreshness"
)

func TestDoctorPassesForFreshBinary(t *testing.T) {
	repoRoot := t.TempDir()
	liveFingerprint := setupDoctorRepo(t, repoRoot)
	writeFingerprintProbeBinary(t, repoRoot, liveFingerprint)

	result, err := Doctor(repoRoot)
	if err != nil {
		t.Fatalf("Doctor returned error: %v", err)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("expected no failures, got %v", result.Failures)
	}
}

func TestDoctorSkipsProjectModeItems(t *testing.T) {
	repoRoot := t.TempDir()
	setupDoctorRepoAt(t, repoRoot, "specflow", "specflow/tooling")
	// Add a project-mode entry to the manifest (doctor should skip it)
	addManifestEntry(t, repoRoot, "specflow/tooling/manifest.tsv", "templates/docs/mapping.md\tdocs/mapping.md\tproject")
	// Don't create the project file — doctor should not report it
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/templates/docs/mapping.md"), "repo mapping\n")

	liveFingerprint := setupDoctorRepoLiveFingerprint(t, repoRoot)
	writeFingerprintProbeBinary(t, repoRoot, liveFingerprint)

	result, err := Doctor(repoRoot)
	if err != nil {
		t.Fatalf("Doctor returned error: %v", err)
	}
	for _, failure := range result.Failures {
		if strings.Contains(failure, "docs/mapping.md") {
			t.Fatalf("Doctor reported project-mode file as missing: %s", failure)
		}
	}
}

func TestDoctorFailsForStaleBinary(t *testing.T) {
	repoRoot := t.TempDir()
	_ = setupDoctorRepo(t, repoRoot)
	writeFingerprintProbeBinary(t, repoRoot, "stale-binary-fingerprint")

	result, err := Doctor(repoRoot)
	if err != nil {
		t.Fatalf("Doctor returned unexpected error: %v", err)
	}

	joined := strings.Join(result.Failures, "\n")
	if !strings.Contains(joined, "STALE specflow/tooling/bin/"+buildrelease.CurrentBinaryName()) {
		t.Fatalf("expected stale binary failure, got %v", result.Failures)
	}
}

func TestDoctorFailsForMissingLauncher(t *testing.T) {
	repoRoot := t.TempDir()
	setupDoctorRepo(t, repoRoot)
	writeFingerprintProbeBinary(t, repoRoot, "fresh-fingerprint")

	launcherName := buildrelease.PosixLauncherName
	if runtime.GOOS == "windows" {
		launcherName = buildrelease.WindowsLauncherName
	}
	if err := os.Remove(filepath.Join(repoRoot, "specflow/tooling/bin", launcherName)); err != nil {
		t.Fatalf("Remove launcher failed: %v", err)
	}

	result, err := Doctor(repoRoot)
	if err != nil {
		t.Fatalf("Doctor returned unexpected error: %v", err)
	}
	joined := strings.Join(result.Failures, "\n")
	if !strings.Contains(joined, "MISSING specflow/tooling/bin/"+launcherName) {
		t.Fatalf("expected missing launcher failure, got %v", result.Failures)
	}
}

func TestInstallScriptsIgnoreLocalGateState(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	for _, tc := range []struct {
		path        string
		declaration string
	}{
		{"tooling/scripts/install.sh", "IGNORE_ENTRIES=("},
		{"tooling/scripts/install.ps1", "$IgnoreEntries = @("},
	} {
		content, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(tc.path)))
		if err != nil {
			t.Fatalf("read %s: %v", tc.path, err)
		}
		line := ""
		for _, candidate := range strings.Split(string(content), "\n") {
			if strings.HasPrefix(strings.TrimSpace(candidate), tc.declaration) {
				line = candidate
				break
			}
		}
		if line == "" {
			t.Fatalf("%s is missing its ignore-entry declaration %q", tc.path, tc.declaration)
		}
		if !strings.Contains(line, `"docs/specs/meta/"`) {
			t.Fatalf("%s ignore entries must include docs/specs/meta/: %s", tc.path, line)
		}
	}
}

func TestInstallHooksCreatesCodexHooks(t *testing.T) {
	repoRoot := t.TempDir()
	setupCodexHookRepo(t, repoRoot)

	result, err := InstallHooks(repoRoot)
	if err != nil {
		t.Fatalf("InstallHooks returned error: %v", err)
	}
	if result.Copied != 1 {
		t.Fatalf("expected one installed hook file, got %d", result.Copied)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".codex/hooks.json"))
	if err != nil {
		t.Fatalf("ReadFile(.codex/hooks.json) failed: %v", err)
	}
	if !strings.Contains(string(content), "session-start codex") {
		t.Fatalf("installed Codex hook is missing the SpecFlow command: %s", content)
	}
	if strings.Contains(string(content), "additionalContextLimit") {
		t.Fatalf("installed Codex hook must use the platform default context limit: %s", content)
	}
}

func TestInstallHooksMergesCodexHooks(t *testing.T) {
	repoRoot := t.TempDir()
	setupCodexHookRepo(t, repoRoot)
	existing := `{
  "customSetting": true,
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [{"type": "command", "command": "./keep-me"}]
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [{"type": "command", "command": "./also-keep-me"}]
      }
    ]
  }
}
`
	mustWriteFile(t, filepath.Join(repoRoot, ".codex/hooks.json"), existing)

	result, err := InstallHooks(repoRoot)
	if err != nil {
		t.Fatalf("InstallHooks returned error: %v", err)
	}
	if result.Copied != 1 {
		t.Fatalf("expected one updated hook file, got %d", result.Copied)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".codex/hooks.json"))
	if err != nil {
		t.Fatalf("ReadFile(.codex/hooks.json) failed: %v", err)
	}
	for _, preserved := range []string{"customSetting", "./keep-me", "UserPromptSubmit", "./also-keep-me"} {
		if !strings.Contains(string(content), preserved) {
			t.Fatalf("merged Codex hooks lost %q: %s", preserved, content)
		}
	}
	if count := strings.Count(string(content), `"matcher": "startup|resume|clear|compact"`); count != 1 {
		t.Fatalf("expected exactly one SpecFlow Codex hook, got %d: %s", count, content)
	}
}

func TestInstallHooksReplacesManagedCodexHookAndIsIdempotent(t *testing.T) {
	repoRoot := t.TempDir()
	setupCodexHookRepo(t, repoRoot)
	existing := `{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [{"type": "command", "command": "bash /old/specflow/hooks/run-hook.cmd session-start codex"}]
      },
      {
        "matcher": "resume",
        "hooks": [{"type": "command", "command": "./keep-me"}]
      }
    ]
  }
}
`
	mustWriteFile(t, filepath.Join(repoRoot, ".codex/hooks.json"), existing)

	first, err := InstallHooks(repoRoot)
	if err != nil {
		t.Fatalf("first InstallHooks returned error: %v", err)
	}
	if first.Copied != 1 {
		t.Fatalf("expected first install to update one file, got %d", first.Copied)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".codex/hooks.json"))
	if err != nil {
		t.Fatalf("ReadFile(.codex/hooks.json) failed: %v", err)
	}
	if strings.Contains(string(content), "old-runner") {
		t.Fatalf("stale managed Codex hook was not replaced: %s", content)
	}
	if count := strings.Count(string(content), `"matcher": "startup|resume|clear|compact"`); count != 1 {
		t.Fatalf("expected exactly one SpecFlow Codex hook, got %d: %s", count, content)
	}
	if !strings.Contains(string(content), "./keep-me") {
		t.Fatalf("unrelated SessionStart hook was not preserved: %s", content)
	}

	second, err := InstallHooks(repoRoot)
	if err != nil {
		t.Fatalf("second InstallHooks returned error: %v", err)
	}
	if second.Copied != 0 {
		t.Fatalf("expected second install to be idempotent, copied %d files", second.Copied)
	}
}

func TestInstallHooksRejectsInvalidExistingCodexHooks(t *testing.T) {
	repoRoot := t.TempDir()
	setupCodexHookRepo(t, repoRoot)
	target := filepath.Join(repoRoot, ".codex/hooks.json")
	invalid := []byte("{not valid json\n")
	mustWriteFile(t, target, string(invalid))

	_, err := InstallHooks(repoRoot)
	if err == nil {
		t.Fatal("expected invalid existing .codex/hooks.json to be rejected")
	}
	after, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatalf("ReadFile(.codex/hooks.json) failed: %v", readErr)
	}
	if string(after) != string(invalid) {
		t.Fatalf("invalid existing Codex hooks were overwritten: %q", after)
	}
}

func TestSessionStartOutputsCodexAdditionalContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash hook test is not supported on windows")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not available")
	}

	hookPath := filepath.Join("..", "..", "..", "hooks", "session-start")
	output, err := exec.Command("bash", hookPath, "codex").Output()
	if err != nil {
		t.Fatalf("Codex session-start hook failed: %v", err)
	}
	var envelope struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(output, &envelope); err != nil {
		t.Fatalf("Codex session-start output is not valid JSON: %v\n%s", err, output)
	}
	if envelope.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Fatalf("unexpected hook event name: %q", envelope.HookSpecificOutput.HookEventName)
	}
	if !strings.Contains(envelope.HookSpecificOutput.AdditionalContext, "<SPECFLOW_CONCEPTS>") {
		t.Fatalf("Codex output is missing SpecFlow context: %s", output)
	}
}

const codexHookTemplateForTest = `{
  "description": "SpecFlow governance context for Codex",
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup|resume|clear|compact",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$(git rev-parse --show-toplevel)/specflow/hooks/run-hook.cmd\" session-start codex",
            "commandWindows": "powershell.exe -NoProfile -Command \"$repo = git rev-parse --show-toplevel; & (Join-Path $repo 'specflow/hooks/run-hook.cmd') session-start codex\"",
            "async": false
          }
        ]
      }
    ]
  }
}
`

func setupCodexHookRepo(t *testing.T, repoRoot string) {
	t.Helper()
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/go.mod"), "module github.com/Bingordinary/SpecFlow/specflow/tooling\n\ngo 1.22.2\n")
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/templates/.codex/hooks.json"), codexHookTemplateForTest)
}

func setupDoctorRepo(t *testing.T, repoRoot string) string {
	t.Helper()
	return setupDoctorRepoAt(t, repoRoot, "specflow", "specflow/tooling")
}

func setupDoctorRepoAt(t *testing.T, repoRoot, contentRoot, toolingRoot string) string {
	t.Helper()
	mustWriteFile(t, filepath.Join(repoRoot, filepath.FromSlash(toolingRoot), "manifest.tsv"), strings.Join([]string{
		"templates/AGENTS.md\tAGENTS.md\tframework",
	}, "\n")+"\n")
	mustWriteFile(t, filepath.Join(repoRoot, filepath.FromSlash(contentRoot), "templates/AGENTS.md"), "template\n==SPECFLOW:BEGIN==\nmanaged\n==SPECFLOW:END==\n")
	mustWriteFile(t, filepath.Join(repoRoot, "AGENTS.md"), "host\n==SPECFLOW:BEGIN==\nmanaged\n==SPECFLOW:END==\n")
	mustWriteFile(t, filepath.Join(repoRoot, filepath.FromSlash(toolingRoot), "go.mod"), "module github.com/Bingordinary/SpecFlow/specflow/tooling\n\ngo 1.22.2\n")
	mustWriteFile(t, filepath.Join(repoRoot, filepath.FromSlash(toolingRoot), "cmd/specflowctl/main.go"), "package main\n\nfunc main() {}\n")
	mustWriteFile(t, filepath.Join(repoRoot, filepath.FromSlash(toolingRoot), "internal/demo/demo.go"), "package demo\n\nfunc Value() string { return \"demo\" }\n")

	return setupDoctorRepoLiveFingerprint(t, repoRoot)
}

func setupDoctorRepoLiveFingerprint(t *testing.T, repoRoot string) string {
	t.Helper()
	fingerprint, _, err := toolingfreshness.LiveFingerprint(repoRoot)
	if err != nil {
		t.Fatalf("LiveFingerprint returned error: %v", err)
	}
	return fingerprint
}

func addManifestEntry(t *testing.T, repoRoot, manifestPath, line string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(repoRoot, filepath.FromSlash(manifestPath)), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(manifest.tsv) failed: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatalf("WriteString(manifest.tsv) failed: %v", err)
	}
}

func writeFingerprintProbeBinary(t *testing.T, repoRoot, fingerprint string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("script-based executable probe is not supported on windows")
	}
	script := "#!/usr/bin/env bash\nif [[ \"$1\" == \"" + toolingfreshness.HiddenBuildFingerprintCommand + "\" ]]; then\n  printf '%s\\n' \"" + fingerprint + "\"\n  exit 0\nfi\nexit 0\n"
	mustWriteExecutableFile(t, filepath.Join(repoRoot, "specflow/tooling/bin", buildrelease.CurrentBinaryName()), script)
	if err := buildrelease.WriteLaunchers(filepath.Join(repoRoot, "specflow/tooling/bin")); err != nil {
		t.Fatalf("WriteLaunchers failed: %v", err)
	}
}

func TestCheckProjectInitPassesWhenProjectFilesPresent(t *testing.T) {
	repoRoot := t.TempDir()
	// Setup a repo as InstalledProject with a project-mode manifest entry
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/manifest.tsv"), strings.Join([]string{
		"templates/docs/guide.md\tdocs/guide.md\tproject",
	}, "\n")+"\n")
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/go.mod"), "module github.com/Bingordinary/SpecFlow/specflow/tooling\n\ngo 1.22.2\n")
	// Create both the template source and the destination project file
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/templates/docs/guide.md"), "guide template\n")
	mustWriteFile(t, filepath.Join(repoRoot, "docs/guide.md"), "guide project file\n")

	result, err := CheckProjectInit(repoRoot)
	if err != nil {
		t.Fatalf("CheckProjectInit returned error: %v", err)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("expected no failures, got %v", result.Failures)
	}
}

func TestCheckProjectInitFailsWhenProjectFileMissing(t *testing.T) {
	repoRoot := t.TempDir()
	// Setup a repo as InstalledProject with a project-mode manifest entry
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/manifest.tsv"), strings.Join([]string{
		"templates/docs/guide.md\tdocs/guide.md\tproject",
	}, "\n")+"\n")
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/go.mod"), "module github.com/Bingordinary/SpecFlow/specflow/tooling\n\ngo 1.22.2\n")
	// Create the template but NOT the destination project file
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/templates/docs/guide.md"), "guide template\n")

	result, err := CheckProjectInit(repoRoot)
	if err != nil {
		t.Fatalf("CheckProjectInit returned error: %v", err)
	}
	if len(result.Failures) == 0 {
		t.Fatal("expected CheckProjectInit to report missing project file, but got no failures")
	}
	joined := strings.Join(result.Failures, "\n")
	if !strings.Contains(joined, "MISSING docs/guide.md") {
		t.Fatalf("expected MISSING docs/guide.md, got %v", result.Failures)
	}
}

func TestCheckProjectInitSkipsFrameworkModeItems(t *testing.T) {
	repoRoot := t.TempDir()
	// Setup a repo as InstalledProject with ONLY framework-mode entries
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/manifest.tsv"), strings.Join([]string{
		"templates/AGENTS.md\tAGENTS.md\tframework",
	}, "\n")+"\n")
	mustWriteFile(t, filepath.Join(repoRoot, "specflow/tooling/go.mod"), "module github.com/Bingordinary/SpecFlow/specflow/tooling\n\ngo 1.22.2\n")

	result, err := CheckProjectInit(repoRoot)
	if err != nil {
		t.Fatalf("CheckProjectInit returned error: %v", err)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("expected no failures for framework-only manifest, got %v", result.Failures)
	}
}

func TestRuntimePathsManifest(t *testing.T) {
	repoRoot := findRepositoryRoot(t)
	paths := readRuntimePathsForTest(t, filepath.Join(repoRoot, "tooling", "runtime-paths.txt"))
	want := []string{"framework", "hooks", "templates", "tooling"}
	if strings.Join(paths, "\n") != strings.Join(want, "\n") {
		t.Fatalf("runtime paths = %v, want %v", paths, want)
	}
	for _, path := range paths {
		info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(path)))
		if err != nil {
			t.Fatalf("runtime path %q is not accessible: %v", path, err)
		}
		if !info.IsDir() {
			t.Fatalf("runtime path %q is not a directory", path)
		}
	}
}

func TestSparseCheckoutUsesRuntimePaths(t *testing.T) {
	repoRoot := findRepositoryRoot(t)
	runtimePaths := readRuntimePathsForTest(t, filepath.Join(repoRoot, "tooling", "runtime-paths.txt"))

	source := filepath.Join(t.TempDir(), "source")
	mustWriteFile(t, filepath.Join(source, "framework", "concepts.md"), "bootstrap\n")
	mustWriteFile(t, filepath.Join(source, "hooks", "session-start"), "hook\n")
	mustWriteFile(t, filepath.Join(source, "templates", ".codex", "hooks.json"), "{}\n")
	mustWriteFile(t, filepath.Join(source, "tooling", "manifest.tsv"), "template\tdestination\tframework\n")
	mustWriteFile(t, filepath.Join(source, "tooling", "runtime-paths.txt"), strings.Join(runtimePaths, "\n")+"\n")
	mustWriteFile(t, filepath.Join(source, "assets", "hero.png"), "image\n")
	mustWriteFile(t, filepath.Join(source, "README.md"), "readme\n")

	runGitTest(t, source, "init", "-q")
	runGitTest(t, source, "config", "user.email", "test@example.com")
	runGitTest(t, source, "config", "user.name", "specflow-test")
	runGitTest(t, source, "add", ".")
	runGitTest(t, source, "commit", "-qm", "fixture")

	target := filepath.Join(t.TempDir(), "specflow")
	runGitTest(t, "", "clone", "--no-checkout", source, target)
	runGitTest(t, target, "sparse-checkout", "init", "--cone")
	runGitTest(t, target, append([]string{"sparse-checkout", "set"}, runtimePaths...)...)
	runGitTest(t, target, "checkout")

	for _, path := range []string{
		"framework/concepts.md",
		"hooks/session-start",
		"templates/.codex/hooks.json",
		"tooling/manifest.tsv",
		"README.md",
	} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(path))); err != nil {
			t.Fatalf("expected sparse checkout file %q: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "assets")); !os.IsNotExist(err) {
		t.Fatalf("development-only directory assets/ was checked out")
	}
}

func findRepositoryRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "tooling", "runtime-paths.txt")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repository root")
		}
		dir = parent
	}
}

func readRuntimePathsForTest(t *testing.T, path string) []string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) failed: %v", path, err)
	}
	paths := []string{}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		paths = append(paths, line)
	}
	return paths
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s) failed: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", path, err)
	}
}

func mustWriteExecutableFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s) failed: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", path, err)
	}
}
