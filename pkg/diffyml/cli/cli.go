// cli.go - Command-line interface parsing and execution.
//
// Key types: CLIConfig (all CLI options), RunConfig (runtime IO), ExitResult.
// Key functions: Run() executes the full comparison flow.
// Exit codes: 0=success, 1=differences (with -s), 255=error.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/szhekpisov/diffyml/pkg/diffyml"
)

// CLIConfig holds all command-line configuration options.
type CLIConfig struct {
	// File arguments
	FromFile string
	ToFile   string

	// Output options
	Output    string // compact, brief, github, gitlab, gitea, json, json-patch, detailed
	Color     string // always, never, auto
	TrueColor string // always, never, auto

	// Display options
	OmitHeader            bool
	UseGoPatchStyle       bool
	MultiLineContextLines int

	// Comparison options
	IgnoreOrderChanges      bool
	IgnoreWhitespaceChanges bool
	FormatStrings           bool
	IgnoreValueChanges      bool
	DetectKubernetes        bool
	DetectRenames           bool
	IgnoreApiVersion        bool
	NoCertInspection        bool
	Swap                    bool
	Unchanged               bool
	AdditionalIdentifiers   []string

	// Filtering options
	Filter        []string
	Exclude       []string
	FilterRegexp  []string
	ExcludeRegexp []string

	// Neat options (curated K8s/Helm/ArgoCD/Flux noise filter)
	Neat          bool
	NoNeatHelm    bool
	NoNeatArgoCD  bool
	NoNeatFlux    bool
	NoNeatStatus  bool
	NeatExplain   bool
	NeatStripPath []string

	// Sensitive value masking options
	MaskSecrets     bool
	MaskPaths       []string
	MaskPathRegexp  []string
	MaskPlaceholder string

	// Chroot options
	Chroot                string
	ChrootFrom            string
	ChrootTo              string
	ChrootListToDocuments bool

	// AI Summary options
	Summary      bool   // --summary / -S: enable AI summary
	SummaryModel string // --summary-model: Anthropic model override

	// Git external diff mode
	GitExternalDiff bool   // true when 7-arg GIT_EXTERNAL_DIFF convention detected
	GitDisplayPath  string // repo-relative path for display headers (rename-to when renamed)
	GitOriginalPath string // original repo-relative path (differs from GitDisplayPath on rename)

	// Config file
	ConfigFile string

	// Custom color palette (resolved from config file + env vars)
	Palette *diffyml.CustomColorPalette

	// Exit code behavior
	SetExitCode bool
	ShowHelp    bool

	// Internal flagset
	fs *flag.FlagSet
}

// NewCLIConfig creates a new CLI configuration with default values.
func NewCLIConfig() *CLIConfig {
	cfg := &CLIConfig{
		Output:                "detailed",
		Color:                 "auto",
		TrueColor:             "auto",
		DetectKubernetes:      true,
		DetectRenames:         true,
		MultiLineContextLines: 4,
		MaskPlaceholder:       diffyml.DefaultMaskPlaceholder,
	}
	cfg.initFlags()
	return cfg
}

// initFlags sets up the flag definitions.
func (c *CLIConfig) initFlags() {
	c.fs = flag.NewFlagSet("diffyml", flag.ContinueOnError)

	addSliceFlag := func(dst *[]string, name, usage string) {
		c.fs.Func(name, usage, func(s string) error {
			*dst = append(*dst, s)
			return nil
		})
	}

	// Output options
	c.fs.StringVar(&c.Output, "o", c.Output, "")
	c.fs.StringVar(&c.Output, "output", c.Output, "specify the output style: compact, brief, github, gitlab, gitea, json, json-patch, detailed")
	c.fs.StringVar(&c.Color, "c", c.Color, "")
	c.fs.StringVar(&c.Color, "color", c.Color, "specify color usage: always, never, or auto")
	c.fs.StringVar(&c.TrueColor, "t", c.TrueColor, "")
	c.fs.StringVar(&c.TrueColor, "truecolor", c.TrueColor, "specify true color usage: always, never, or auto")

	// Display options
	c.fs.BoolVar(&c.OmitHeader, "b", c.OmitHeader, "")
	c.fs.BoolVar(&c.OmitHeader, "omit-header", c.OmitHeader, "omit the diffyml summary header")
	c.fs.BoolVar(&c.UseGoPatchStyle, "g", c.UseGoPatchStyle, "")
	c.fs.BoolVar(&c.UseGoPatchStyle, "use-go-patch-style", c.UseGoPatchStyle, "use Go-Patch style paths in outputs")
	c.fs.IntVar(&c.MultiLineContextLines, "multi-line-context-lines", c.MultiLineContextLines, "multi-line context lines")

	// Comparison options
	c.fs.BoolVar(&c.IgnoreOrderChanges, "i", c.IgnoreOrderChanges, "")
	c.fs.BoolVar(&c.IgnoreOrderChanges, "ignore-order-changes", c.IgnoreOrderChanges, "ignore order changes in lists")
	c.fs.BoolVar(&c.IgnoreWhitespaceChanges, "ignore-whitespace-changes", c.IgnoreWhitespaceChanges, "ignore leading or trailing whitespace changes")
	c.fs.BoolVar(&c.FormatStrings, "format-strings", c.FormatStrings, "canonicalize embedded JSON strings before comparison")
	c.fs.BoolVar(&c.IgnoreValueChanges, "v", c.IgnoreValueChanges, "")
	c.fs.BoolVar(&c.IgnoreValueChanges, "ignore-value-changes", c.IgnoreValueChanges, "exclude changes in values")
	c.fs.BoolVar(&c.DetectKubernetes, "detect-kubernetes", c.DetectKubernetes, "detect kubernetes entities")
	c.fs.BoolVar(&c.DetectRenames, "detect-renames", c.DetectRenames, "enable detection for renames")
	c.fs.BoolVar(&c.IgnoreApiVersion, "ignore-api-version", c.IgnoreApiVersion, "ignore apiVersion when matching Kubernetes resources")
	c.fs.BoolVar(&c.NoCertInspection, "x", c.NoCertInspection, "")
	c.fs.BoolVar(&c.NoCertInspection, "no-cert-inspection", c.NoCertInspection, "disable x509 certificate inspection")
	c.fs.BoolVar(&c.Swap, "swap", c.Swap, "swap 'from' and 'to' for comparison")
	c.fs.BoolVar(&c.Unchanged, "u", c.Unchanged, "")
	c.fs.BoolVar(&c.Unchanged, "unchanged", c.Unchanged, "report keys equal between both files (inverse diff)")

	// Filter options
	addSliceFlag(&c.Filter, "filter", "filter reports to a subset of differences")
	addSliceFlag(&c.Exclude, "exclude", "exclude reports from a set of differences")
	addSliceFlag(&c.FilterRegexp, "filter-regexp", "filter reports using regular expressions")
	addSliceFlag(&c.ExcludeRegexp, "exclude-regexp", "exclude reports using regular expressions")
	addSliceFlag(&c.AdditionalIdentifiers, "additional-identifier", "use additional identifier in named entry lists")

	// Neat options
	c.fs.BoolVar(&c.Neat, "neat", c.Neat, "exclude well-known noisy K8s/Helm/ArgoCD/Flux paths")
	c.fs.BoolVar(&c.NoNeatHelm, "no-neat-helm", c.NoNeatHelm, "with --neat: keep Helm-injected paths")
	c.fs.BoolVar(&c.NoNeatArgoCD, "no-neat-argocd", c.NoNeatArgoCD, "with --neat: keep ArgoCD-injected paths")
	c.fs.BoolVar(&c.NoNeatFlux, "no-neat-flux", c.NoNeatFlux, "with --neat: keep Flux-injected paths")
	c.fs.BoolVar(&c.NoNeatStatus, "no-neat-status", c.NoNeatStatus, "with --neat: keep .status subtree and spec.nodeName")
	c.fs.BoolVar(&c.NeatExplain, "neat-explain", c.NeatExplain, "print neat exclude regexes that fired (to stderr)")
	addSliceFlag(&c.NeatStripPath, "neat-strip-path", "additional regex appended to the neat bundle (requires --neat)")

	// Sensitive value masking options
	c.fs.BoolVar(&c.MaskSecrets, "mask-secrets", c.MaskSecrets, "auto-mask data/stringData of Kubernetes Secret resources")
	addSliceFlag(&c.MaskPaths, "mask-path", "additional path to mask (dot-notation, prefix match)")
	addSliceFlag(&c.MaskPathRegexp, "mask-path-regexp", "additional path to mask (regex)")
	c.fs.StringVar(&c.MaskPlaceholder, "mask-placeholder", c.MaskPlaceholder, "placeholder for masked values")

	// Chroot options
	c.fs.StringVar(&c.Chroot, "chroot", c.Chroot, "change the root level of the input file")
	c.fs.StringVar(&c.ChrootFrom, "chroot-of-from", c.ChrootFrom, "only change the root level of the from input file")
	c.fs.StringVar(&c.ChrootTo, "chroot-of-to", c.ChrootTo, "only change the root level of the to input file")
	c.fs.BoolVar(&c.ChrootListToDocuments, "chroot-list-to-documents", c.ChrootListToDocuments, "treat chroot list as set of documents")

	// AI Summary options
	c.fs.BoolVar(&c.Summary, "S", c.Summary, "")
	c.fs.BoolVar(&c.Summary, "summary", c.Summary, "enable AI-powered summary of differences")
	c.fs.StringVar(&c.SummaryModel, "summary-model", c.SummaryModel, "specify Anthropic model for summary")

	// Config file
	c.fs.StringVar(&c.ConfigFile, "config", c.ConfigFile, "path to config file")

	// Exit code behavior
	c.fs.BoolVar(&c.SetExitCode, "s", c.SetExitCode, "")
	c.fs.BoolVar(&c.SetExitCode, "set-exit-code", c.SetExitCode, "set program exit code based on differences")
	c.fs.BoolVar(&c.ShowHelp, "h", c.ShowHelp, "")
	c.fs.BoolVar(&c.ShowHelp, "help", c.ShowHelp, "show help")
}

// CheckEarlyExitFlag scans args for -V/--version/-version or -h/--help/-help,
// stopping at "--" and skipping values of known non-boolean flags so flag
// values (e.g. "--mask-placeholder -h") and positional arguments after "--"
// are not misread as help or version flags. If an unknown/malformed flag or a
// trailing value-taking flag missing its value appears before "--", it returns
// (false, false) so ParseArgs reports the flag error. Version takes precedence
// over help.
func (c *CLIConfig) CheckEarlyExitFlag(args []string) (showVersion, showHelp bool) {
	skip := false
	for i, arg := range args {
		if skip {
			skip = false
			continue
		}
		if arg == "--" {
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			continue
		}
		if arg == "-V" || arg == "--version" || arg == "-version" {
			showVersion = true
			continue
		}
		if arg == "-h" || arg == "--help" || arg == "-help" {
			showHelp = true
			continue
		}
		name := strings.TrimLeft(arg, "-")
		name, _, hasEq := strings.Cut(name, "=")
		f := c.fs.Lookup(name)
		if f == nil || strings.HasPrefix(arg, "---") {
			return false, false
		}
		if !hasEq && !isBoolFlag(f) {
			if i+1 < len(args) {
				skip = true
			} else {
				return false, false
			}
		}
	}
	if showVersion {
		return true, false
	}
	return false, showHelp
}

// ParseArgs parses command-line arguments.
// Expects at least two non-flag arguments: <from> and <to> files,
// or 7-9 positional arguments for GIT_EXTERNAL_DIFF mode.
//
// Supports interspersed flags and positional arguments (e.g.
// "dir1 dir2 --set-exit-code") because kubectl places
// KUBECTL_EXTERNAL_DIFF flags after the directory paths.
func (c *CLIConfig) ParseArgs(args []string) error {
	reordered := reorderArgs(args, c.fs)

	if err := c.fs.Parse(reordered); err != nil {
		return err
	}

	// Load and apply config file (CLI flags override config values).
	var fc *FileConfig
	configPath, err := findConfigFile(c.ConfigFile)
	if err != nil {
		return err
	}
	if configPath != "" {
		cliSet := make(map[string]bool)
		c.fs.Visit(func(f *flag.Flag) {
			cliSet[f.Name] = true
		})
		fc, err = loadConfigFile(configPath)
		if err != nil {
			return err
		}
		c.applyFileConfig(fc, cliSet)
	}

	// Load custom color palette (env vars override config file).
	palette, err := loadColorPalette(fc)
	if err != nil {
		return err
	}
	c.Palette = palette

	// Get remaining non-flag arguments (file paths)
	remaining := c.fs.Args()

	// Detect GIT_EXTERNAL_DIFF calling convention:
	//   7 args: name old-file old-hex old-mode new-file new-hex new-mode
	//   8 args: ... rename-to
	//   9 args: ... rename-to xfrm_msg
	//
	// Detection: 7-9 positional args with valid octal modes at positions 3 and 6.
	// This heuristic is unambiguous — no normal 2-file invocation produces these.
	if len(remaining) >= 7 && len(remaining) <= 9 &&
		isOctalMode(remaining[3]) && isOctalMode(remaining[6]) {
		c.GitExternalDiff = true
		c.GitOriginalPath = remaining[0]
		c.GitDisplayPath = remaining[0]
		c.FromFile = remaining[1] // old-file
		c.ToFile = remaining[4]   // new-file
		if len(remaining) >= 8 {
			c.GitDisplayPath = remaining[7] // rename-to overrides display path
		}
		return nil
	}

	if len(remaining) < 2 {
		return fmt.Errorf("requires two file arguments: <from> <to>")
	}

	c.FromFile = remaining[0]
	c.ToFile = remaining[1]

	return nil
}

// isBoolFlag returns true if the flag is a boolean flag.
func isBoolFlag(f *flag.Flag) bool {
	// BoolVar flags have zero value "false".
	// This matches how Go's flag package internally identifies bool flags.
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag()
}

// reorderArgs moves flag arguments before positional arguments so that
// Go's flag package (which stops at the first non-flag arg) can parse
// all flags. Unknown flags are also moved ahead of positional arguments
// so fs.Parse rejects them regardless of position. Positional arguments
// preserve their relative order, and everything after "--" is preserved
// verbatim as positional arguments.
func reorderArgs(args []string, fs *flag.FlagSet) []string {
	var flags, positional []string
	hasDoubleDash := false

	skip := false
	for i, arg := range args {
		if skip {
			skip = false
			continue
		}

		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			hasDoubleDash = true
			break
		}

		if len(arg) < 2 || arg[0] != '-' {
			positional = append(positional, arg)
			continue
		}

		flags = append(flags, arg)

		// Extract flag name: strip leading dashes, remove =value.
		name := strings.TrimLeft(arg, "-")
		name, _, hasEq := strings.Cut(name, "=")

		f := fs.Lookup(name)
		if f == nil || hasEq || isBoolFlag(f) {
			continue
		}

		// Non-bool flag without "=" form: consume next arg as value, or return
		// flags alone so fs.Parse reports the missing argument instead of
		// swallowing positional[0].
		if i+1 < len(args) {
			flags = append(flags, args[i+1])
			skip = true
		} else {
			return flags
		}
	}

	if hasDoubleDash {
		flags = append(flags, "--")
	}
	return append(flags, positional...)
}

// ToCompareOptions converts CLI config to comparison Options.
func (c *CLIConfig) ToCompareOptions() *diffyml.Options {
	return &diffyml.Options{
		IgnoreOrderChanges:      c.IgnoreOrderChanges,
		IgnoreWhitespaceChanges: c.IgnoreWhitespaceChanges,
		FormatStrings:           c.FormatStrings,
		IgnoreValueChanges:      c.IgnoreValueChanges,
		DetectKubernetes:        c.DetectKubernetes,
		DetectRenames:           c.DetectRenames,
		IgnoreApiVersion:        c.IgnoreApiVersion,
		AdditionalIdentifiers:   c.AdditionalIdentifiers,
		NoCertInspection:        c.NoCertInspection,
		Swap:                    c.Swap,
		Unchanged:               c.Unchanged,
		Chroot:                  c.Chroot,
		ChrootFrom:              c.ChrootFrom,
		ChrootTo:                c.ChrootTo,
		ChrootListToDocuments:   c.ChrootListToDocuments,
	}
}

// ToFilterOptions converts CLI config to FilterOptions.
// When --neat is set, the curated neat bundle is prepended to ExcludeRegexp,
// followed by --neat-strip-path entries, then user-supplied --exclude-regexp.
// Filtering is OR-of-patterns so order does not affect which diffs survive,
// but neat-first ordering keeps --neat-explain reporting stable.
func (c *CLIConfig) ToFilterOptions() *diffyml.FilterOptions {
	excludeRegexp := c.ExcludeRegexp
	if c.Neat {
		neat := diffyml.BuildNeatExcludeRegexp(c.ToNeatOptions())
		excludeRegexp = slices.Concat(neat, c.NeatStripPath, excludeRegexp)
	}
	return &diffyml.FilterOptions{
		IncludePaths:          c.Filter,
		ExcludePaths:          c.Exclude,
		IncludeRegexp:         c.FilterRegexp,
		ExcludeRegexp:         excludeRegexp,
		AdditionalIdentifiers: c.AdditionalIdentifiers,
	}
}

// ToNeatOptions returns the diffyml.NeatOptions implied by the CLI flags.
// Only meaningful when c.Neat is true.
func (c *CLIConfig) ToNeatOptions() diffyml.NeatOptions {
	return diffyml.NeatOptions{
		K8s:    true,
		Status: !c.NoNeatStatus,
		Helm:   !c.NoNeatHelm,
		ArgoCD: !c.NoNeatArgoCD,
		Flux:   !c.NoNeatFlux,
	}
}

// ToMaskOptions converts CLI config to MaskOptions.
func (c *CLIConfig) ToMaskOptions() diffyml.MaskOptions {
	return diffyml.MaskOptions{
		MaskSecrets:           c.MaskSecrets,
		MaskPaths:             c.MaskPaths,
		MaskPathRegexp:        c.MaskPathRegexp,
		Placeholder:           c.MaskPlaceholder,
		AdditionalIdentifiers: c.AdditionalIdentifiers,
	}
}

// ToFormatOptions converts CLI config to FormatOptions.
func (c *CLIConfig) ToFormatOptions() *diffyml.FormatOptions {
	return &diffyml.FormatOptions{
		OmitHeader:       c.OmitHeader,
		UseGoPatchStyle:  c.UseGoPatchStyle,
		ContextLines:     c.MultiLineContextLines,
		NoCertInspection: c.NoCertInspection,
		Unchanged:        c.Unchanged,
		Palette:          c.Palette,
	}
}

const usageTrailer = `Custom colors:
  Colors can be customized via .diffyml.yml or environment variables.
  Accepted formats: hex (#rrggbb, #rgb)

  Config file (.diffyml.yml):
    colors:
      added: "#6aa3a5"
      removed: "#d4843e"

  Environment variables (override config file):
    DIFFYML_COLOR_ADDED, DIFFYML_COLOR_REMOVED, DIFFYML_COLOR_MODIFIED,
    DIFFYML_COLOR_CONTEXT, DIFFYML_COLOR_DOC_NAME

Git integration:
  diffyml can be used as a git external diff program. Non-YAML files are
  skipped with a warning. Git passes 7-9 positional arguments which diffyml
  auto-detects. Color and truecolor are auto-forced (use --color never to
  disable). --set-exit-code is ignored (git aborts on non-zero exit).
  Parse errors are non-fatal (warning printed, git continues).

  One-off:
    GIT_EXTERNAL_DIFF=diffyml git diff
    GIT_EXTERNAL_DIFF='diffyml -o compact' git diff

  Permanent (via .gitattributes — other file types use git's built-in diff):
    *.yaml diff=diffyml  (in .gitattributes)
    *.yml  diff=diffyml  (in .gitattributes)
    git config diff.diffyml.command diffyml
`

// Usage returns the usage help text, generated from FlagDocs().
func (c *CLIConfig) Usage() string {
	var sb strings.Builder

	sb.WriteString("diffyml - A diff tool for YAML files\n\n")
	sb.WriteString("Usage:\n")
	sb.WriteString("  diffyml [flags] <from> <to>\n\n")
	sb.WriteString("Flags:\n")

	var prevCategory string
	for _, d := range FlagDocs() {
		if prevCategory != "" && d.Category != prevCategory {
			sb.WriteString("\n")
		}
		prevCategory = d.Category
		sb.WriteString(formatFlagUsageLine(d))
	}
	sb.WriteString(formatFlagUsageLine(FlagDoc{
		Long:  "version",
		Short: "V",
		Type:  "bool",
		Usage: "show version information",
	}))
	sb.WriteString("\n")
	sb.WriteString(usageTrailer)

	return sb.String()
}

// Validate validates the CLI configuration.
// Returns an error if any configuration is invalid.
func (c *CLIConfig) Validate() error {
	// Validate file arguments
	if c.FromFile == "" {
		return fmt.Errorf("missing 'from' file argument")
	}
	if c.ToFile == "" {
		return fmt.Errorf("missing 'to' file argument")
	}

	// Validate output format
	if err := ValidateOutputFormat(c.Output); err != nil {
		return err
	}

	// Validate color mode
	if _, err := diffyml.ParseColorMode(c.Color); err != nil {
		return fmt.Errorf("invalid color mode %q, valid modes: always, never, auto", c.Color)
	}

	// Validate truecolor mode
	if _, err := diffyml.ParseColorMode(c.TrueColor); err != nil {
		return fmt.Errorf("invalid truecolor mode %q, valid modes: always, never, auto", c.TrueColor)
	}

	// Validate regex patterns
	if err := ValidateRegexPatterns(c.FilterRegexp, "filter-regexp"); err != nil {
		return err
	}
	if err := ValidateRegexPatterns(c.ExcludeRegexp, "exclude-regexp"); err != nil {
		return err
	}
	if err := ValidateRegexPatterns(c.MaskPathRegexp, "mask-path-regexp"); err != nil {
		return err
	}
	if err := ValidateRegexPatterns(c.NeatStripPath, "neat-strip-path"); err != nil {
		return err
	}

	// Neat option constraints
	if len(c.NeatStripPath) > 0 && !c.Neat {
		return fmt.Errorf("--neat-strip-path requires --neat")
	}

	// Validate AI summary configuration
	if c.Summary && os.Getenv("ANTHROPIC_API_KEY") == "" {
		return fmt.Errorf("--summary requires ANTHROPIC_API_KEY environment variable to be set")
	}

	return nil
}

// ValidateOutputFormat checks if the output format name is valid.
// Returns an error listing valid options if the format is invalid.
func ValidateOutputFormat(format string) error {
	_, err := diffyml.FormatterByName(format)
	return err
}

// ValidateRegexPatterns validates a list of regex patterns.
// Returns an error with the invalid pattern and flag name if any pattern is invalid.
func ValidateRegexPatterns(patterns []string, flagName string) error {
	for _, pattern := range patterns {
		_, err := regexp.Compile(pattern)
		if err != nil {
			return fmt.Errorf("invalid regex pattern %q in --%s: %w", pattern, flagName, err)
		}
	}
	return nil
}

// Exit code constants for program termination.
const (
	// ExitCodeSuccess indicates successful execution with no differences.
	ExitCodeSuccess = 0
	// ExitCodeDifferences indicates differences were found (with -s flag).
	ExitCodeDifferences = 1
	// ExitCodeError indicates a program error occurred.
	ExitCodeError = 255
)

// DetermineExitCode returns the appropriate exit code based on execution results.
// When setExitCode is true (-s flag):
//   - Returns 0 when no differences found
//   - Returns 1 when differences detected
//   - Returns 255 on program errors
//
// When setExitCode is false:
//   - Returns 0 on success regardless of differences
//   - Returns 255 on program errors
func DetermineExitCode(setExitCode bool, diffCount int, err error) int {
	// Error always takes precedence
	if err != nil {
		return ExitCodeError
	}

	// Without -s flag, always return success (even with differences)
	if !setExitCode {
		return ExitCodeSuccess
	}

	// With -s flag, return 1 if differences found
	if diffCount > 0 {
		return ExitCodeDifferences
	}

	return ExitCodeSuccess
}

// ExitResult encapsulates the result of program execution.
type ExitResult struct {
	Code int
	Err  error
}

// NewExitResult creates a new ExitResult.
func NewExitResult(code int, err error) *ExitResult {
	return &ExitResult{
		Code: code,
		Err:  err,
	}
}

// IsSuccess returns true if the execution was successful (code 0).
func (r *ExitResult) IsSuccess() bool {
	return r.Code == ExitCodeSuccess
}

// HasDifferences returns true if differences were detected (code 1).
func (r *ExitResult) HasDifferences() bool {
	return r.Code == ExitCodeDifferences
}

// String returns a human-readable description of the result.
func (r *ExitResult) String() string {
	switch r.Code {
	case ExitCodeSuccess:
		return "success: no differences found"
	case ExitCodeDifferences:
		return "differences detected"
	case ExitCodeError:
		if r.Err != nil {
			return fmt.Sprintf("error: %v", r.Err)
		}
		return "error: unknown error"
	default:
		return fmt.Sprintf("unknown exit code: %d", r.Code)
	}
}

// RunConfig holds runtime configuration for the Run function.
type RunConfig struct {
	// Stdout is the writer for standard output.
	Stdout io.Writer
	// Stderr is the writer for error output.
	Stderr io.Writer
	// FromContent is optional pre-loaded content for 'from' file (for testing).
	FromContent []byte
	// ToContent is optional pre-loaded content for 'to' file (for testing).
	ToContent []byte
	// FilePairs is optional in-memory file pairs for directory-mode testing.
	// Key: filename; Value: [0]=from content, [1]=to content.
	// nil content at [0] means file absent in from-dir.
	// nil content at [1] means file absent in to-dir.
	FilePairs map[string][2][]byte
	// SummaryAPIURL overrides the Anthropic API URL (for testing).
	SummaryAPIURL string
}

// NewRunConfig creates a new RunConfig with default values.
func NewRunConfig() *RunConfig {
	return &RunConfig{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
}

// loadContents loads from/to file contents from pre-loaded RunConfig or filesystem.
func loadContents(cfg *CLIConfig, rc *RunConfig) ([]byte, []byte, error) {
	var fromContent, toContent []byte
	var err error

	if rc.FromContent != nil {
		fromContent = rc.FromContent
	} else {
		fromContent, err = diffyml.LoadContent(cfg.FromFile)
		if err != nil {
			return nil, nil, err
		}
	}

	if rc.ToContent != nil {
		toContent = rc.ToContent
	} else {
		toContent, err = diffyml.LoadContent(cfg.ToFile)
		if err != nil {
			return nil, nil, err
		}
	}

	return fromContent, toContent, nil
}

// writeNeatExplain prints which neat regexes fired and their hit counts to w.
// Patterns with zero hits are suppressed. report.ExcludeHits[0:len(patterns)]
// is positionally aligned with NeatPatterns(opts) because ToFilterOptions
// prepends the neat bundle to FilterOptions.ExcludeRegexp — and
// FilterDiffsWithRegexpReport allocates ExcludeHits to match that length.
func writeNeatExplain(w io.Writer, cfg *CLIConfig, report *diffyml.FilterReport) {
	patterns := diffyml.NeatPatterns(cfg.ToNeatOptions())
	type entry struct {
		profile diffyml.NeatProfile
		label   string
		hits    int
	}
	fired := make([]entry, 0, len(patterns))
	total := 0
	for i, p := range patterns {
		hits := report.ExcludeHits[i]
		if hits == 0 {
			continue
		}
		fired = append(fired, entry{p.Profile, p.Label, hits})
		total += hits
	}
	if total == 0 {
		fmt.Fprintln(w, "neat: no patterns fired")
		return
	}
	fmt.Fprintf(w, "neat: filtered %d diffs across %d patterns\n", total, len(fired))
	for _, e := range fired {
		hitWord := "hits"
		if e.hits == 1 {
			hitWord = "hit"
		}
		fmt.Fprintf(w, "  [%s] %s (%d %s)\n", e.profile, e.label, e.hits, hitWord)
	}
}

// setupFormatting creates the formatter and resolved FormatOptions for a run.
func setupFormatting(cfg *CLIConfig) (diffyml.Formatter, *diffyml.FormatOptions, error) {
	formatter, err := diffyml.FormatterByName(cfg.Output)
	if err != nil {
		return nil, nil, err
	}

	formatOpts := cfg.ToFormatOptions()
	colorMode, _ := diffyml.ParseColorMode(cfg.Color)
	trueColorMode, _ := diffyml.ParseColorMode(cfg.TrueColor)
	useTrueColor := trueColorMode == diffyml.ColorModeAlways ||
		(trueColorMode == diffyml.ColorModeAuto && diffyml.DetectTrueColorSupport())
	colorCfg := diffyml.NewColorConfig(colorMode, useTrueColor)
	colorCfg.DetectTerminal()
	colorCfg.ToFormatOptions(formatOpts)

	return formatter, formatOpts, nil
}

// compareMaskFilter runs the compare -> mask -> filter pipeline on a YAML pair.
// Masking runs before filtering so masked diffs can still be filtered.
// When report is non-nil, per-pattern filter hit counts are recorded into it.
func compareMaskFilter(
	from, to []byte,
	compareOpts *diffyml.Options,
	maskOpts diffyml.MaskOptions,
	filterOpts *diffyml.FilterOptions,
	report *diffyml.FilterReport,
) ([]diffyml.Difference, error) {
	diffs, err := diffyml.Compare(from, to, compareOpts)
	if err != nil {
		return nil, fmt.Errorf("failed to compare files: %w", err)
	}
	diffs, err = diffyml.MaskDifferences(diffs, maskOpts)
	if err != nil {
		return nil, fmt.Errorf("mask error: %w", err)
	}
	diffs, err = diffyml.FilterDiffsWithRegexpReport(diffs, filterOpts, report)
	if err != nil {
		return nil, fmt.Errorf("filter error: %w", err)
	}
	return diffs, nil
}

// emitSummary generates and prints an AI summary for groups.
// On error, invokes fallback (if non-nil) and writes a warning to rc.Stderr.
// Does nothing when groups is empty.
func emitSummary(
	cfg *CLIConfig,
	rc *RunConfig,
	groups []diffyml.DiffGroup,
	formatOpts *diffyml.FormatOptions,
	fallback func(),
) {
	if len(groups) == 0 {
		return
	}
	summarizer := NewSummarizer(cfg.SummaryModel)
	if rc.SummaryAPIURL != "" {
		summarizer.apiURL = rc.SummaryAPIURL
	}
	summary, err := summarizer.Summarize(context.Background(), groups)
	if err != nil {
		if fallback != nil {
			fallback()
		}
		fmt.Fprintf(rc.Stderr, "Warning: AI summary unavailable: %v\n", err)
		return
	}
	summaryWriter := rc.Stdout
	if cfg.Output == "json" || cfg.Output == "json-patch" {
		summaryWriter = rc.Stderr
	}
	fmt.Fprint(summaryWriter, diffyml.FormatSummaryOutput(summary, formatOpts))
}

// runComparison performs the compare, filter, format, and optional AI summary for a single file pair.
func runComparison(cfg *CLIConfig, rc *RunConfig, fromContent, toContent []byte, formatter diffyml.Formatter, formatOpts *diffyml.FormatOptions) *ExitResult {
	var filterReport *diffyml.FilterReport
	if cfg.Neat && cfg.NeatExplain {
		filterReport = &diffyml.FilterReport{}
	}
	diffs, err := compareMaskFilter(
		fromContent, toContent,
		cfg.ToCompareOptions(), cfg.ToMaskOptions(), cfg.ToFilterOptions(),
		filterReport,
	)
	if err != nil {
		if !cfg.GitExternalDiff {
			fmt.Fprintf(rc.Stderr, "Error: %v\n", err)
		}
		return NewExitResult(ExitCodeError, err)
	}
	if filterReport != nil {
		writeNeatExplain(rc.Stderr, cfg, filterReport)
	}

	// For brief + summary: defer output until we know if the API call succeeds
	isBriefSummary := cfg.Output == "brief" && cfg.Summary

	// Format and output
	if !isBriefSummary {
		fmt.Fprint(rc.Stdout, formatter.Format(diffs, formatOpts))
	}

	// AI Summary
	if cfg.Summary && len(diffs) > 0 {
		var fallback func()
		if isBriefSummary {
			fallback = func() {
				// Fallback: show brief output since AI summary failed
				fmt.Fprint(rc.Stdout, formatter.Format(diffs, formatOpts))
			}
		}
		groups := []diffyml.DiffGroup{{FilePath: formatOpts.FilePath, Diffs: diffs}}
		emitSummary(cfg, rc, groups, formatOpts, fallback)
	} else if isBriefSummary {
		// No diffs but brief+summary: write standard brief output
		fmt.Fprint(rc.Stdout, formatter.Format(diffs, formatOpts))
	}

	// Determine exit code
	exitCode := DetermineExitCode(cfg.SetExitCode, len(diffs), nil)
	return NewExitResult(exitCode, nil)
}

// Run executes the main comparison flow with the given configuration.
// Returns an ExitResult with the appropriate exit code and any error.
func Run(cfg *CLIConfig, rc *RunConfig) *ExitResult {
	if rc == nil {
		rc = NewRunConfig()
	}

	// Handle help flag
	if cfg.ShowHelp {
		fmt.Fprint(rc.Stdout, cfg.Usage())
		return NewExitResult(ExitCodeSuccess, nil)
	}

	// In git external diff mode, skip non-YAML files with a warning
	if cfg.GitExternalDiff && !isYAMLFile(cfg.GitDisplayPath) {
		fmt.Fprintf(rc.Stderr, "Warning: skipping non-YAML file %s\n", cfg.GitDisplayPath)
		return NewExitResult(ExitCodeSuccess, nil)
	}

	// Validate configuration (unless using pre-loaded content for testing)
	if rc.FromContent == nil && rc.ToContent == nil {
		if err := cfg.Validate(); err != nil {
			fmt.Fprintf(rc.Stderr, "Error: %v\n", err)
			return NewExitResult(ExitCodeError, err)
		}
	}

	// Directory detection (skip when test content is pre-loaded)
	if rc.FromContent == nil && rc.ToContent == nil && rc.FilePairs == nil {
		fromIsDir := diffyml.IsDirectory(cfg.FromFile)
		toIsDir := diffyml.IsDirectory(cfg.ToFile)

		if fromIsDir && toIsDir {
			return runDirectory(cfg, rc, cfg.FromFile, cfg.ToFile)
		}
		if fromIsDir != toIsDir {
			err := fmt.Errorf("both arguments must be the same type (both files or both directories)")
			fmt.Fprintf(rc.Stderr, "Error: %v\n", err)
			return NewExitResult(ExitCodeError, err)
		}
	}

	formatter, formatOpts, err := setupFormatting(cfg)
	if err != nil {
		fmt.Fprintf(rc.Stderr, "Error: %v\n", err)
		return NewExitResult(ExitCodeError, err)
	}

	// In git external diff mode:
	// - Force color/truecolor on unless explicitly disabled, because git pipes
	//   external diff output through its pager (stdout is not a TTY).
	// - Suppress --set-exit-code: git aborts with "external diff died" on
	//   non-zero exit, so exit 1 would stop at the first changed file.
	if cfg.GitExternalDiff {
		if cfg.Color != "never" {
			formatOpts.Color = true
		}
		if cfg.TrueColor != "never" {
			formatOpts.TrueColor = true
		}
		cfg.SetExitCode = false
	}

	// Set file path for formatters that use it (e.g., GitLab)
	if cfg.GitExternalDiff {
		formatOpts.FilePath = cfg.GitDisplayPath
	} else {
		formatOpts.FilePath = normalizeFilePath(cfg.ToFile)
	}

	fromContent, toContent, err := loadContents(cfg, rc)
	if err != nil {
		if !cfg.GitExternalDiff {
			fmt.Fprintf(rc.Stderr, "Error: %v\n", err)
		}
		return gitExternalDiffGuard(cfg, rc, NewExitResult(ExitCodeError, err))
	}

	// In git external diff mode, print a file header so multi-file output
	// is identifiable (git concatenates external diff output with no separator).
	if cfg.GitExternalDiff {
		switch {
		case cfg.FromFile == "/dev/null":
			fmt.Fprint(rc.Stdout, diffyml.FormatFileHeader(cfg.GitDisplayPath, diffyml.FilePairOnlyTo, formatOpts))
		case cfg.ToFile == "/dev/null":
			name := cfg.GitOriginalPath
			if name == "" {
				name = cfg.GitDisplayPath
			}
			fmt.Fprint(rc.Stdout, diffyml.FormatFileHeader(name, diffyml.FilePairOnlyFrom, formatOpts))
		case cfg.GitOriginalPath != "" && cfg.GitOriginalPath != cfg.GitDisplayPath:
			fmt.Fprint(rc.Stdout, diffyml.FormatRenameFileHeader(cfg.GitOriginalPath, cfg.GitDisplayPath, formatOpts))
		default:
			fmt.Fprint(rc.Stdout, diffyml.FormatFileHeader(cfg.GitDisplayPath, diffyml.FilePairBothExist, formatOpts))
		}
	}

	result := runComparison(cfg, rc, fromContent, toContent, formatter, formatOpts)
	return gitExternalDiffGuard(cfg, rc, result)
}

// gitExternalDiffGuard converts errors to warnings in git external diff mode.
// Git aborts with "external diff died" on non-zero exit, so errors must be
// non-fatal to let git continue to the next file.
func gitExternalDiffGuard(cfg *CLIConfig, rc *RunConfig, result *ExitResult) *ExitResult {
	if cfg.GitExternalDiff && result.Code == ExitCodeError {
		fmt.Fprintf(rc.Stderr, "Warning: skipping %s: %v\n", cfg.GitDisplayPath, result.Err)
		return NewExitResult(ExitCodeSuccess, nil)
	}
	return result
}

// isOctalMode returns true if s is a 6-character octal string (e.g. "100644", "000000").
func isOctalMode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return true
}

// isYAMLFile returns true if the file path has a .yaml or .yml extension.
func isYAMLFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yaml" || ext == ".yml"
}

// normalizeFilePath converts a file path to a clean relative path.
// Strips "./" prefix, converts absolute paths to relative from CWD.
// Falls back to the original path if relative conversion fails or
// produces a parent-traversing path ("..").
func normalizeFilePath(path string) string {
	if path == "" {
		return ""
	}

	// /dev/ paths (process substitution, stdin) are inherently non-relative
	if strings.HasPrefix(path, "/dev/") {
		return path
	}

	if filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err == nil {
			rel, err := filepath.Rel(cwd, path)
			if err == nil && !strings.HasPrefix(rel, "..") {
				return strings.TrimPrefix(rel, "./")
			}
		}
		return path
	}

	return strings.TrimPrefix(path, "./")
}
