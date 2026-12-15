package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/szhekpisov/diffyml/pkg/diffyml/cli"
)

// testBinaryName returns the build output name for the test binary, with the
// .exe extension Windows requires to recognize and execute it.
func testBinaryName() string {
	name := "diffyml_test"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// TestVersionFlag tests that the --version flag displays version information
func TestVersionFlag(t *testing.T) {
	// Build the binary for testing
	bin := testBinaryName()
	cmd := exec.Command("go", "build", "-o", bin)
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to build test binary: %v", err)
	}
	defer os.Remove(bin)

	// Test --version flag
	cmd = exec.Command("./"+bin, "--version")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Failed to run --version: %v", err)
	}

	outputStr := string(output)
	if !strings.Contains(outputStr, "diffyml version") {
		t.Errorf("Expected version output to contain 'diffyml version', got: %s", outputStr)
	}
	if !strings.Contains(outputStr, "commit:") {
		t.Errorf("Expected version output to contain 'commit:', got: %s", outputStr)
	}
	if !strings.Contains(outputStr, "built:") {
		t.Errorf("Expected version output to contain 'built:', got: %s", outputStr)
	}

	// Verify exit code is 0
	if cmd.ProcessState.ExitCode() != 0 {
		t.Errorf("Expected exit code 0, got: %d", cmd.ProcessState.ExitCode())
	}
}

// TestVersionFlagShortForm tests that the -V flag displays version information
func TestVersionFlagShortForm(t *testing.T) {
	// Build the binary for testing
	bin := testBinaryName()
	cmd := exec.Command("go", "build", "-o", bin)
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to build test binary: %v", err)
	}
	defer os.Remove(bin)

	// Test -V flag
	cmd = exec.Command("./"+bin, "-V")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Failed to run -V: %v", err)
	}

	outputStr := string(output)
	if !strings.Contains(outputStr, "diffyml version") {
		t.Errorf("Expected version output to contain 'diffyml version', got: %s", outputStr)
	}
}

// TestVersionFlagWithLdflags tests that version information can be injected via ldflags
func TestVersionFlagWithLdflags(t *testing.T) {
	// Build the binary with version injection
	bin := testBinaryName()
	cmd := exec.Command("go", "build",
		"-ldflags", "-X main.version=1.2.3 -X main.commit=abc123def -X main.buildDate=2024-01-15",
		"-o", bin)
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to build test binary with ldflags: %v", err)
	}
	defer os.Remove(bin)

	// Test --version flag
	cmd = exec.Command("./"+bin, "--version")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Failed to run --version: %v", err)
	}

	outputStr := string(output)
	expectedParts := []string{
		"diffyml version 1.2.3",
		"commit: abc123def",
		"built: 2024-01-15",
	}

	for _, part := range expectedParts {
		if !strings.Contains(outputStr, part) {
			t.Errorf("Expected version output to contain '%s', got: %s", part, outputStr)
		}
	}
}

// TestFormatVersion tests the formatVersion function
func TestFormatVersion(t *testing.T) {
	// Save original values
	origVersion := version
	origCommit := commit
	origBuildDate := buildDate

	// Restore original values after test
	defer func() {
		version = origVersion
		commit = origCommit
		buildDate = origBuildDate
	}()

	// Test with custom values
	version = "1.0.0"
	commit = "abc123"
	buildDate = "2024-01-15"

	result := formatVersion()
	expected := "diffyml version 1.0.0 (commit: abc123, built: 2024-01-15)\n"

	if result != expected {
		t.Errorf("Expected: %q, got: %q", expected, result)
	}
}

// TestFormatVersionDefaults tests the formatVersion function with default values
func TestFormatVersionDefaults(t *testing.T) {
	// Save original values
	origVersion := version
	origCommit := commit
	origBuildDate := buildDate

	// Restore original values after test
	defer func() {
		version = origVersion
		commit = origCommit
		buildDate = origBuildDate
	}()

	// Test with default values
	version = "dev"
	commit = "none"
	buildDate = "unknown"

	result := formatVersion()
	expected := "diffyml version dev (commit: none, built: unknown)\n"

	if result != expected {
		t.Errorf("Expected: %q, got: %q", expected, result)
	}
}

// Regression: main() must not hijack flag values (e.g. `--mask-placeholder -h`)
// or positional arguments after `--` (e.g. `-- -V`) as help/version requests.
func TestMain_HelpAndVersionNotHijackedByFlagValueOrDoubleDash(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, testBinaryName())
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\n%s", err, out)
	}

	fromFile := filepath.Join(dir, "from.yaml")
	toFile := filepath.Join(dir, "to.yaml")
	if err := os.WriteFile(fromFile, []byte("secret: old\n"), 0o600); err != nil {
		t.Fatalf("write from.yaml: %v", err)
	}
	if err := os.WriteFile(toFile, []byte("secret: new\n"), 0o600); err != nil {
		t.Fatalf("write to.yaml: %v", err)
	}

	t.Run("flag_value_dash_h", func(t *testing.T) {
		cmd := exec.Command(bin, "--color", "never", "-o", "compact", "--mask-path", "secret", "--mask-placeholder", "-h", fromFile, toFile)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0, got %v\noutput: %s", err, out)
		}
		got := string(out)
		if strings.Contains(got, "Usage:") {
			t.Fatalf("flag value '-h' was hijacked as --help:\n%s", got)
		}
		if !strings.Contains(got, "-h") || !strings.Contains(got, "secret") {
			t.Errorf("expected diff output with '-h' placeholder, got:\n%s", got)
		}
	})

	t.Run("flag_value_dash_V", func(t *testing.T) {
		cmd := exec.Command(bin, "--color", "never", "-o", "compact", "--mask-path", "secret", "--mask-placeholder", "-V", fromFile, toFile)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0, got %v\noutput: %s", err, out)
		}
		got := string(out)
		if strings.Contains(got, "diffyml version") {
			t.Fatalf("flag value '-V' was hijacked as --version:\n%s", got)
		}
		if !strings.Contains(got, "-V") || !strings.Contains(got, "secret") {
			t.Errorf("expected diff output with '-V' placeholder, got:\n%s", got)
		}
	})

	t.Run("flag_value_double_dash_version", func(t *testing.T) {
		cmd := exec.Command(bin, "--color", "never", "-o", "compact", "--filter", "--version", fromFile, toFile)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0, got %v\noutput: %s", err, out)
		}
		got := string(out)
		if strings.Contains(got, "diffyml version") {
			t.Fatalf("flag value '--version' was hijacked as --version:\n%s", got)
		}
	})

	t.Run("positional_after_double_dash_V", func(t *testing.T) {
		cmd := exec.Command(bin, "--", "-V", toFile)
		out, err := cmd.CombinedOutput()
		got := string(out)
		if strings.Contains(got, "diffyml version") {
			t.Fatalf("positional '-V' after '--' was hijacked as --version:\n%s", got)
		}
		if err == nil {
			t.Fatalf("expected non-zero exit for missing file '-V', got exit 0:\n%s", got)
		}
	})

	t.Run("positional_after_double_dash_h", func(t *testing.T) {
		cmd := exec.Command(bin, "--", "-h", toFile)
		out, err := cmd.CombinedOutput()
		got := string(out)
		if strings.Contains(got, "Usage:") {
			t.Fatalf("positional '-h' after '--' was hijacked as --help:\n%s", got)
		}
		if err == nil {
			t.Fatalf("expected non-zero exit for missing file '-h', got exit 0:\n%s", got)
		}
	})
}

// Regression test for https://github.com/szhekpisov/diffyml/issues/211:
// unknown flags after positional arguments must fail with exit 255 instead of
// being silently ignored, and a trailing value-taking flag without a value must
// not swallow a file path.
func TestMain_UnknownFlagAfterPositionalRejected(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, testBinaryName())
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\n%s", err, out)
	}

	fromFile := filepath.Join(dir, "from.yaml")
	toFile := filepath.Join(dir, "to.yaml")
	dashFrom := filepath.Join(dir, "-from.yaml")
	dashTo := filepath.Join(dir, "-to.yaml")
	for _, f := range []struct {
		path    string
		content string
	}{
		{fromFile, "key: old\n"},
		{toFile, "key: new\n"},
		{dashFrom, "key: old\n"},
		{dashTo, "key: new\n"},
	} {
		if err := os.WriteFile(f.path, []byte(f.content), 0o600); err != nil {
			t.Fatalf("write %s: %v", f.path, err)
		}
	}

	t.Run("unknown_flag_after_positionals", func(t *testing.T) {
		cmd := exec.Command(bin, fromFile, toFile, "--typo")
		out, err := cmd.CombinedOutput()
		got := string(out)
		if err == nil {
			t.Fatalf("expected exit %d for unknown trailing flag '--typo', got exit 0:\n%s", cli.ExitCodeError, got)
		}
		if code := cmd.ProcessState.ExitCode(); code != cli.ExitCodeError {
			t.Errorf("expected exit code %d, got %d\noutput:\n%s", cli.ExitCodeError, code, got)
		}
		if !strings.Contains(got, "typo") {
			t.Errorf("expected error output to mention 'typo', got:\n%s", got)
		}
	})

	t.Run("unknown_flag_between_positionals", func(t *testing.T) {
		cmd := exec.Command(bin, fromFile, "--typo", toFile)
		out, err := cmd.CombinedOutput()
		got := string(out)
		if err == nil {
			t.Fatalf("expected exit %d for unknown flag '--typo' between positionals, got exit 0:\n%s", cli.ExitCodeError, got)
		}
		if code := cmd.ProcessState.ExitCode(); code != cli.ExitCodeError {
			t.Errorf("expected exit code %d, got %d\noutput:\n%s", cli.ExitCodeError, code, got)
		}
		if !strings.Contains(got, "typo") || !strings.Contains(strings.ToLower(got), "flag") {
			t.Errorf("expected flag parse error mentioning 'typo', got:\n%s", got)
		}
		if strings.Contains(got, "file not found") {
			t.Errorf("expected flag parse error rather than treating '--typo' as a file path, got:\n%s", got)
		}
	})

	t.Run("trailing_value_flag_missing_value", func(t *testing.T) {
		cmd := exec.Command(bin, fromFile, toFile, "--mask-placeholder")
		out, err := cmd.CombinedOutput()
		got := string(out)
		if err == nil {
			t.Fatalf("expected exit %d for trailing flag missing value, got exit 0:\n%s", cli.ExitCodeError, got)
		}
		if code := cmd.ProcessState.ExitCode(); code != cli.ExitCodeError {
			t.Errorf("expected exit code %d, got %d\noutput:\n%s", cli.ExitCodeError, code, got)
		}
		if strings.Contains(got, "requires two file arguments") {
			t.Errorf("expected missing flag argument error, not 'requires two file arguments':\n%s", got)
		}
		if !strings.Contains(got, "flag needs an argument") {
			t.Errorf("expected error output to mention 'flag needs an argument', got:\n%s", got)
		}
	})

	t.Run("unknown_flag_with_trailing_help", func(t *testing.T) {
		cmd := exec.Command(bin, fromFile, toFile, "--typo", "--help")
		out, err := cmd.CombinedOutput()
		got := string(out)
		if err == nil {
			t.Fatalf("expected exit %d for '--typo --help', got exit 0:\n%s", cli.ExitCodeError, got)
		}
		if code := cmd.ProcessState.ExitCode(); code != cli.ExitCodeError {
			t.Errorf("expected exit code %d, got %d\noutput:\n%s", cli.ExitCodeError, code, got)
		}
		if !strings.Contains(got, "typo") {
			t.Errorf("expected error output to mention 'typo', got:\n%s", got)
		}
		if strings.Contains(got, "diffyml - A diff tool for YAML files") {
			t.Errorf("expected flag parse error rather than help output, got:\n%s", got)
		}
	})

	t.Run("dash_prefixed_files_after_double_dash_allowed", func(t *testing.T) {
		cmd := exec.Command(bin, "--color", "never", "-o", "compact", "--", "-from.yaml", "-to.yaml")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0 for dash-prefixed files after '--', got %v\noutput:\n%s", err, out)
		}
		if !strings.Contains(string(out), "key") {
			t.Errorf("expected diff output for 'key', got:\n%s", out)
		}
	})
}
