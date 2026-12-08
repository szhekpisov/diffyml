// formatter.go - Output formatting for differences.
//
// Implements 8 output styles: compact, brief, github, gitlab, gitea, json, json-patch, detailed.
// Key types: Formatter interface, FormatOptions.
// Each formatter implements Format(diffs, opts) string.
package diffyml

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Formatter formats differences for output.
type Formatter interface {
	// Format renders differences as a string according to the formatter's style.
	Format(diffs []Difference, opts *FormatOptions) string
}

// FormatOptions configures output formatting.
type FormatOptions struct {
	// Color enables ANSI color codes in output.
	Color bool
	// TrueColor enables 24-bit true color if supported.
	TrueColor bool
	// OmitHeader skips the summary header in output.
	OmitHeader bool
	// UseGoPatchStyle uses Go-Patch style paths in output.
	UseGoPatchStyle bool
	// ContextLines is the number of context lines for multi-line values.
	ContextLines int
	// NoCertInspection disables x509 certificate inspection in output.
	NoCertInspection bool
	// Unchanged marks inverse mode (Options.Unchanged) so an empty report is
	// worded "no unchanged values found" instead of "no differences found",
	// which would read backwards when the user asked for equal values.
	Unchanged bool
	// FilePath is the source file path set by the CLI layer.
	// Used by GitLabFormatter for location.path and fingerprint generation.
	// Defaults to empty string (backward compatible).
	FilePath string
	// Palette holds custom color overrides. Nil means use defaults.
	Palette *CustomColorPalette
}

// DiffGroup pairs differences from a single file with its path.
// Used by StructuredFormatter.FormatAll for aggregated directory-mode output.
type DiffGroup struct {
	FilePath string       // Relative file path (e.g., "deploy.yaml")
	Diffs    []Difference // Differences for this file
}

// StructuredFormatter is an opt-in interface for formatters that need
// aggregated output across all files in directory mode.
// Checked via type assertion in runDirectory.
type StructuredFormatter interface {
	FormatAll(groups []DiffGroup, opts *FormatOptions) string
}

// DefaultFormatOptions returns FormatOptions with default values.
func DefaultFormatOptions() *FormatOptions {
	return &FormatOptions{
		Color:           false,
		TrueColor:       false,
		OmitHeader:      false,
		UseGoPatchStyle: false,
		ContextLines:    4,
	}
}

// emptyResultMessage returns the wording for an empty report. In inverse mode
// (Options.Unchanged) it reports "no unchanged values" rather than "no
// differences", which would read backwards when the user asked for equal
// values. suffix is " found" for the compact/detailed formatters and "" for
// the terse brief formatter.
func emptyResultMessage(opts *FormatOptions, suffix string) string {
	if opts != nil && opts.Unchanged {
		return "no unchanged values" + suffix + "\n"
	}
	return "no differences" + suffix + "\n"
}

// validFormatterNames lists all supported formatter names.
var validFormatterNames = []string{"compact", "brief", "github", "gitlab", "gitea", "json", "json-patch", "detailed"}

// FormatterByName returns a formatter by name.
// Supported names: compact, brief, github, gitlab, gitea, json, json-patch, detailed.
// Returns error for invalid formatter names with list of valid options.
func FormatterByName(name string) (Formatter, error) {
	// Normalize to lowercase for case-insensitive matching
	name = strings.ToLower(name)

	switch name {
	case "compact":
		return &CompactFormatter{}, nil
	case "brief":
		return &BriefFormatter{}, nil
	case "github":
		return &GitHubFormatter{}, nil
	case "gitlab":
		return &GitLabFormatter{}, nil
	case "gitea":
		// Gitea Actions accepts the GitHub Actions workflow command syntax
		// (gitea/gitea#23722). It silently ignores annotations in the UI,
		// but the output is parseable in raw build logs.
		return &GitHubFormatter{}, nil
	case "json":
		return &JSONFormatter{}, nil
	case "json-patch":
		return &JSONPatchFormatter{}, nil
	case "detailed":
		return &DetailedFormatter{}, nil
	default:
		return nil, fmt.Errorf("unknown output format %q, valid formats: %s",
			name, strings.Join(validFormatterNames, ", "))
	}
}

// CompactFormatter renders differences in compact single-line-per-change format with color support.
// This was previously named HumanFormatter - preserved for backward compatibility with the compact output style.
type CompactFormatter struct{}

// FormatSingle renders a single difference in compact format.
func (f *CompactFormatter) FormatSingle(diff Difference, opts *FormatOptions) string {
	if opts == nil {
		opts = DefaultFormatOptions()
	}

	var sb strings.Builder
	f.formatDiff(&sb, diff, opts)
	return sb.String()
}

// Format renders differences in compact single-line-per-change format.
func (f *CompactFormatter) Format(diffs []Difference, opts *FormatOptions) string {
	if opts == nil {
		opts = DefaultFormatOptions()
	}

	if len(diffs) == 0 {
		return emptyResultMessage(opts, " found")
	}

	var sb strings.Builder

	// Add header unless omitted
	if !opts.OmitHeader {
		f.formatHeader(&sb, diffs, opts)
	}

	for _, diff := range diffs {
		f.formatDiff(&sb, diff, opts)
	}

	return sb.String()
}

func (f *CompactFormatter) formatHeader(sb *strings.Builder, diffs []Difference, opts *FormatOptions) {
	p := resolvedPalette(opts)
	sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleModified, opts.TrueColor)))
	// Inverse mode (Options.Unchanged) only ever emits DiffUnchanged entries;
	// use distinct wording. Normal mode keeps the original header byte-for-byte.
	if opts.Unchanged {
		fmt.Fprintf(sb, "Found %d unchanged value(s)", len(diffs))
		sb.WriteString(colorEnd(opts))
		sb.WriteString("\n\n")
		return
	}

	var added, removed, modified int
	for _, d := range diffs {
		switch d.Type {
		case DiffAdded:
			added++
		case DiffRemoved:
			removed++
		case DiffModified, DiffOrderChanged:
			modified++
		}
	}
	fmt.Fprintf(sb, "Found %d difference(s)", len(diffs))
	sb.WriteString(colorEnd(opts))
	fmt.Fprintf(sb, " (%d removed, %d added, %d modified)\n\n", removed, added, modified)
}

func (f *CompactFormatter) formatDiff(sb *strings.Builder, diff Difference, opts *FormatOptions) {
	var path string
	if opts.UseGoPatchStyle {
		path = diff.Path.GoPatchString()
	} else {
		path = diff.Path.String()
	}

	p := resolvedPalette(opts)
	var indicator string
	var colorCode string

	switch diff.Type {
	case DiffAdded:
		indicator = "+"
		colorCode = p.ColorCode(ColorRoleAdded, opts.TrueColor)
	case DiffRemoved:
		indicator = "-"
		colorCode = p.ColorCode(ColorRoleRemoved, opts.TrueColor)
	case DiffModified:
		indicator = "±"
		colorCode = p.ColorCode(ColorRoleModified, opts.TrueColor)
	case DiffOrderChanged:
		indicator = "⇆"
		colorCode = p.ColorCode(ColorRoleModified, opts.TrueColor)
	case DiffUnchanged:
		indicator = "="
		colorCode = p.ColorCode(ColorRoleContext, opts.TrueColor)
	}

	// Apply color for the indicator
	sb.WriteString(colorStart(opts, colorCode))
	sb.WriteString(indicator)
	sb.WriteString(colorEnd(opts))

	sb.WriteString(" ")

	sb.WriteString(path)

	if diff.DocumentName != "" {
		sb.WriteString(" ")
		sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleDocName, opts.TrueColor)))
		fmt.Fprintf(sb, "(%s)", diff.DocumentName)
		sb.WriteString(colorEnd(opts))
	}

	f.formatValuesInline(sb, diff, opts)

	sb.WriteString("\n")
}

func (f *CompactFormatter) formatValuesInline(sb *strings.Builder, diff Difference, opts *FormatOptions) {
	p := resolvedPalette(opts)
	switch diff.Type {
	case DiffModified:
		fromStr := formatValue(diff.From)
		toStr := formatValue(diff.To)

		sb.WriteString(" : ")
		f.writeCompactValueChange(sb, fromStr, toStr, p, opts)

	case DiffAdded:
		toStr := formatValue(diff.To)
		sb.WriteString(" : ")
		sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleAdded, opts.TrueColor)))
		sb.WriteString(toStr)
		sb.WriteString(colorEnd(opts))
	case DiffRemoved:
		fromStr := formatValue(diff.From)
		sb.WriteString(" : ")
		sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleRemoved, opts.TrueColor)))
		sb.WriteString(fromStr)
		sb.WriteString(colorEnd(opts))
	case DiffOrderChanged:
		sb.WriteString(" (order changed)")
	case DiffUnchanged:
		toStr := formatValue(diff.To)
		sb.WriteString(" : ")
		sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleContext, opts.TrueColor)))
		sb.WriteString(toStr)
		sb.WriteString(colorEnd(opts))
	}
}

// writeCompactValueChange writes an inline modified value with inline diff
// highlighting when applicable, otherwise falls back to full-color rendering.
func (f *CompactFormatter) writeCompactValueChange(sb *strings.Builder, from, to string, p *CustomColorPalette, opts *FormatOptions) {
	if opts.Color {
		if fromSegs, toSegs := computeInlineDiff(from, to); fromSegs != nil {
			renderInlineSegments(sb, fromSegs, p.ColorCode(ColorRoleRemoved, opts.TrueColor), dimColorCode(ColorRoleRemoved, opts), opts)
			sb.WriteString(colorEnd(opts))
			sb.WriteString(" → ")
			renderInlineSegments(sb, toSegs, p.ColorCode(ColorRoleAdded, opts.TrueColor), dimColorCode(ColorRoleAdded, opts), opts)
			sb.WriteString(colorEnd(opts))
			return
		}
	}
	sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleRemoved, opts.TrueColor)))
	sb.WriteString(from)
	sb.WriteString(colorEnd(opts))
	sb.WriteString(" → ")
	sb.WriteString(colorStart(opts, p.ColorCode(ColorRoleAdded, opts.TrueColor)))
	sb.WriteString(to)
	sb.WriteString(colorEnd(opts))
}

// formatValue converts a value to string.
// Shows full values without truncation.
// Structured types (*OrderedMap, map[string]any, []any) are
// serialized to inline YAML instead of Go's default %v representation.
func formatValue(val any) string {
	if val == nil {
		return "<nil>"
	}
	if t, ok := val.(time.Time); ok {
		return formatTimestamp(t)
	}

	if s, ok := marshalStructuredYAML(val); ok {
		return strings.TrimSpace(s)
	}

	return fmt.Sprintf("%v", val)
}

// BriefFormatter renders a concise summary of changes.
type BriefFormatter struct{}

// FormatSingle renders a single difference as a brief line.
func (f *BriefFormatter) FormatSingle(diff Difference, opts *FormatOptions) string {
	switch diff.Type {
	case DiffAdded:
		return fmt.Sprintf("+ %s\n", diff.Path)
	case DiffRemoved:
		return fmt.Sprintf("- %s\n", diff.Path)
	case DiffModified:
		return fmt.Sprintf("± %s\n", diff.Path)
	case DiffUnchanged:
		return fmt.Sprintf("= %s\n", diff.Path)
	default: // DiffOrderChanged
		return fmt.Sprintf("⇆ %s\n", diff.Path)
	}
}

// Format renders a brief summary of differences.
func (f *BriefFormatter) Format(diffs []Difference, opts *FormatOptions) string {
	if len(diffs) == 0 {
		return emptyResultMessage(opts, "")
	}

	var added, removed, modified, unchanged int
	for _, diff := range diffs {
		switch diff.Type {
		case DiffAdded:
			added++
		case DiffRemoved:
			removed++
		case DiffModified, DiffOrderChanged:
			modified++
		case DiffUnchanged:
			unchanged++
		}
	}

	var parts []string
	if removed > 0 {
		parts = append(parts, fmt.Sprintf("%d removed", removed))
	}
	if added > 0 {
		parts = append(parts, fmt.Sprintf("%d added", added))
	}
	if modified > 0 {
		parts = append(parts, fmt.Sprintf("%d modified", modified))
	}
	if unchanged > 0 {
		parts = append(parts, fmt.Sprintf("%d unchanged", unchanged))
	}

	return strings.Join(parts, ", ") + "\n"
}

// GitHubFormatter renders output compatible with GitHub Actions workflow commands.
// Uses differentiated commands (notice/warning/error) and title parameter per diff type.
type GitHubFormatter struct{}

// gitHubCommand returns the workflow command and title for a diff type.
func gitHubCommand(dt DiffType) (command, title string) {
	switch dt {
	case DiffAdded:
		return "notice", "YAML Added"
	case DiffRemoved:
		return "error", "YAML Removed"
	case DiffModified:
		return "warning", "YAML Modified"
	case DiffUnchanged:
		return "notice", "YAML Unchanged"
	default: // DiffOrderChanged
		return "notice", "YAML Order Changed"
	}
}

// diffDocSuffix returns the parenthesized document name appended to a
// difference's path in CI descriptions, or "" for unnamed documents.
func diffDocSuffix(diff Difference) string {
	if diff.DocumentName == "" {
		return ""
	}
	return fmt.Sprintf(" (%s)", diff.DocumentName)
}

// diffDescription returns a human-readable description of a difference.
// Shared by GitHub, GitLab, and Gitea formatters.
func diffDescription(diff Difference) string {
	docSuffix := diffDocSuffix(diff)
	switch diff.Type {
	case DiffAdded:
		return fmt.Sprintf("Added: %s%s = %s", diff.Path, docSuffix, formatValue(diff.To))
	case DiffRemoved:
		return fmt.Sprintf("Removed: %s%s = %s", diff.Path, docSuffix, formatValue(diff.From))
	case DiffModified:
		return fmt.Sprintf("Modified: %s%s changed from %s to %s", diff.Path, docSuffix, formatValue(diff.From), formatValue(diff.To))
	case DiffUnchanged:
		return fmt.Sprintf("Unchanged: %s%s = %s", diff.Path, docSuffix, formatValue(diff.To))
	default: // DiffOrderChanged
		return fmt.Sprintf("Order changed: %s%s", diff.Path, docSuffix)
	}
}

// gitHubAnnotationLimit is the maximum number of annotations per command type
// per step, as enforced by GitHub Actions.
const gitHubAnnotationLimit = 10

// FormatSingle renders a single difference in GitHub Actions format.
func (f *GitHubFormatter) FormatSingle(diff Difference, opts *FormatOptions) string {
	cmd, title := gitHubCommand(diff.Type)
	var sb strings.Builder
	gitHubWriteCommand(&sb, cmd, title, githubDiffDescription(diff, opts), "")
	return sb.String()
}

// Format renders differences in GitHub Actions format.
// When opts.FilePath is non-empty: ::<cmd> file=<path>,title=<title>::<message>
// When opts.FilePath is empty:     ::<cmd> title=<title>::<message>
// Tracks per-type counts; truncates at 10 per command type.
// Appends summary annotation per truncated type.
func (f *GitHubFormatter) Format(diffs []Difference, opts *FormatOptions) string {
	if len(diffs) == 0 {
		return ""
	}
	filePath := ""
	if opts != nil {
		filePath = opts.FilePath
	}
	return f.FormatAll([]DiffGroup{{FilePath: filePath, Diffs: diffs}}, opts)
}

// gitHubWriteCommand writes a single GitHub Actions workflow command to the
// builder. It is the one place workflow command syntax is produced, so it is
// also the one place escaping happens: the message is percent-encoded so that a
// multiline description stays one command line (GitHub renders the %0A escapes
// as line breaks), and the properties use the stricter property encoding.
//
// Bounding the message belongs here for the same reason. The caps in
// githubDiffDescription bound lines and line width separately, which leaves
// their product — and the difference's own path, which is not a value line at
// all — so the last bound is on the assembled message. It is applied before
// escaping, so the marker counts characters of the message rather than of its
// encoding.
//
// filePath is deliberately not bounded. It is not free-form text like the
// message: GitHub matches it against the files in the diff to attach the
// annotation, so a truncated path is a wrong path, and the annotation would
// silently attach to nothing or to another file. Passing it through intact is
// the safe failure — an over-long file= costs a long line and nothing else.
// It is bounded in practice anyway, by the filesystem: it reaches here either
// from a file that had to exist to be read or from git's own repo-relative
// path.
func gitHubWriteCommand(sb *strings.Builder, cmd, title, msg, filePath string) {
	msg = escapeGitHubData(truncateRunes(msg, gitHubMaxMessageRunes))
	title = escapeGitHubProperty(title)
	if filePath != "" {
		fmt.Fprintf(sb, "::%s file=%s,title=%s::%s\n", cmd, escapeGitHubProperty(filePath), title, msg)
	} else {
		fmt.Fprintf(sb, "::%s title=%s::%s\n", cmd, title, msg)
	}
}

// gitHubWriteSummaries appends summary annotations for each truncated command type.
// Summary annotations do not include the file= parameter and do not count toward the limit.
// Like every other annotation they go through gitHubWriteCommand, so escaping
// stays a property of emitting a command rather than of each call site.
func gitHubWriteSummaries(sb *strings.Builder, omitted map[string]int) {
	for _, cmd := range []string{"notice", "warning", "error"} {
		if n := omitted[cmd]; n > 0 {
			msg := fmt.Sprintf("%d additional %s annotations omitted due to GitHub Actions limit", n, cmd)
			gitHubWriteCommand(sb, cmd, "diffyml", msg, "")
		}
	}
}

// FormatAll produces GitHub Actions workflow commands for multiple file groups.
// Each diff uses file=<group.FilePath> for file-specific annotations.
// Annotation limits (10 per type) apply across ALL groups combined.
// Summary annotations omit the file= parameter.
// Returns empty string when all groups have zero diffs.
func (f *GitHubFormatter) FormatAll(groups []DiffGroup, opts *FormatOptions) string {
	var sb strings.Builder
	counts := map[string]int{}
	omitted := map[string]int{}

	for _, group := range groups {
		for _, diff := range group.Diffs {
			cmd, title := gitHubCommand(diff.Type)
			if counts[cmd] < gitHubAnnotationLimit {
				gitHubWriteCommand(&sb, cmd, title, githubDiffDescription(diff, opts), group.FilePath)
				counts[cmd]++
			} else {
				omitted[cmd]++
			}
		}
	}

	gitHubWriteSummaries(&sb, omitted)
	return sb.String()
}

// GitLabFormatter renders output compatible with GitLab CI Code Quality format.
// Complies with the GitLab Code Quality specification: includes check_name,
// location.lines.begin, unique SHA-256 fingerprints, and severity per diff type.
type GitLabFormatter struct{}

// gitLabSeverity returns the Code Quality severity for a diff type.
func gitLabSeverity(dt DiffType) string {
	switch dt {
	case DiffAdded:
		return "info"
	case DiffRemoved, DiffModified:
		return "major"
	case DiffUnchanged:
		return "info"
	default: // DiffOrderChanged
		return "minor"
	}
}

// gitLabCheckName returns the check_name for a diff type.
func gitLabCheckName(dt DiffType) string {
	switch dt {
	case DiffAdded:
		return "diffyml/added"
	case DiffRemoved:
		return "diffyml/removed"
	case DiffModified:
		return "diffyml/modified"
	case DiffUnchanged:
		return "diffyml/unchanged"
	default: // DiffOrderChanged
		return "diffyml/order-changed"
	}
}

// gitLabFingerprint returns a unique SHA-256 fingerprint.
// When filePath is non-empty, hashes filePath + ":" + description.
// When filePath is empty, hashes only description (backward compat).
func gitLabFingerprint(filePath, description string) string {
	input := description
	if filePath != "" {
		input = filePath + ":" + description
	}
	h := sha256.Sum256([]byte(input))
	return hex.EncodeToString(h[:])
}

// gitLabLines represents the location.lines object in a GitLab Code Quality report.
type gitLabLines struct {
	Begin int `json:"begin"`
}

// gitLabLocation represents the location object in a GitLab Code Quality report.
type gitLabLocation struct {
	Path  string      `json:"path"`
	Lines gitLabLines `json:"lines"`
}

// gitLabIssue represents a single entry in a GitLab Code Quality JSON report.
type gitLabIssue struct {
	Description string         `json:"description"`
	CheckName   string         `json:"check_name"`
	Fingerprint string         `json:"fingerprint"`
	Severity    string         `json:"severity"`
	Location    gitLabLocation `json:"location"`
}

// jsonString encodes s as an RFC 8259 JSON string literal without HTML escaping.
func jsonString(s string) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// encoding/json cannot fail on a Go string.
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// formatJSON renders a gitLabIssue as a single-line JSON object matching the
// GitLab Code Quality output layout (with spaces after colons and commas).
func (i gitLabIssue) formatJSON() string {
	return fmt.Sprintf(
		`{"description": %s, "check_name": %s, "fingerprint": %s, "severity": %s, "location": {"path": %s, "lines": {"begin": %d}}}`,
		jsonString(i.Description),
		jsonString(i.CheckName),
		jsonString(i.Fingerprint),
		jsonString(i.Severity),
		jsonString(i.Location.Path),
		i.Location.Lines.Begin,
	)
}

func newGitLabIssue(diff Difference, displayDesc, fpFilePath, fpDesc, locationPath string) gitLabIssue {
	return gitLabIssue{
		Description: displayDesc,
		CheckName:   gitLabCheckName(diff.Type),
		Fingerprint: gitLabFingerprint(fpFilePath, fpDesc),
		Severity:    gitLabSeverity(diff.Type),
		Location: gitLabLocation{
			Path:  locationPath,
			Lines: gitLabLines{Begin: 1},
		},
	}
}

func formatGitLabIssues(issues []gitLabIssue) string {
	if len(issues) == 0 {
		return "[]\n"
	}
	var sb strings.Builder
	sb.WriteString("[\n")
	for i, issue := range issues {
		sb.WriteString("  ")
		sb.WriteString(issue.formatJSON())
		if i < len(issues)-1 {
			sb.WriteByte(',')
		}
		sb.WriteByte('\n')
	}
	sb.WriteString("]\n")
	return sb.String()
}

// FormatSingle renders a single difference in GitLab CI JSON format (without array wrapper).
func (f *GitLabFormatter) FormatSingle(diff Difference, opts *FormatOptions) string {
	desc := diffDescription(diff)
	return newGitLabIssue(diff, desc, "", desc, diff.Path.String()).formatJSON() + "\n"
}

// Format renders differences in GitLab CI format.
func (f *GitLabFormatter) Format(diffs []Difference, opts *FormatOptions) string {
	if opts == nil {
		opts = DefaultFormatOptions()
	}

	issues := make([]gitLabIssue, len(diffs))
	for i, diff := range diffs {
		desc := diffDescription(diff)
		locationPath := opts.FilePath
		if locationPath == "" {
			locationPath = diff.Path.String()
		}
		issues[i] = newGitLabIssue(diff, desc, opts.FilePath, desc, locationPath)
	}
	return formatGitLabIssues(issues)
}

// FormatAll renders all diff groups as a single JSON array for directory mode.
// Implements StructuredFormatter interface.
func (f *GitLabFormatter) FormatAll(groups []DiffGroup, _ *FormatOptions) string {
	var issues []gitLabIssue
	for _, group := range groups {
		for _, diff := range group.Diffs {
			baseDesc := diffDescription(diff)
			displayDesc := fmt.Sprintf("[%s] %s", group.FilePath, baseDesc)
			issues = append(issues, newGitLabIssue(diff, displayDesc, group.FilePath, baseDesc, group.FilePath))
		}
	}
	return formatGitLabIssues(issues)
}

// JSONFormatter renders differences as machine-readable JSON.
// Output is a JSON array of objects, one per difference, with typed values.
type JSONFormatter struct{}

// jsonDiff is the JSON representation of a single difference.
type jsonDiff struct {
	Path          string `json:"path"`
	Type          string `json:"type"`
	From          any    `json:"from"`
	To            any    `json:"to"`
	DocumentIndex int    `json:"document_index"`
	DocumentName  string `json:"document_name,omitempty"`
}

// jsonDirDiff extends jsonDiff with a file path for directory mode.
type jsonDirDiff struct {
	File string `json:"file"`
	jsonDiff
}

// jsonDiffTypeName returns the string name for a DiffType.
func jsonDiffTypeName(dt DiffType) string {
	switch dt {
	case DiffAdded:
		return "added"
	case DiffRemoved:
		return "removed"
	case DiffModified:
		return "modified"
	case DiffUnchanged:
		return "unchanged"
	default: // DiffOrderChanged
		return "order_changed"
	}
}

// jsonPrepareValue converts a Difference value to a JSON-serializable form.
// *OrderedMap is converted to map[string]any since JSON has no ordered-map concept.
// float64 Inf/NaN values are converted to strings since encoding/json cannot marshal them.
func jsonPrepareValue(val any) any {
	if val == nil {
		return nil
	}
	switch v := val.(type) {
	case *OrderedMap:
		return orderedMapToPlain(v)
	case float64:
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return fmt.Sprintf("%v", v)
		}
		return v
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = jsonPrepareValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = jsonPrepareValue(item)
		}
		return out
	default:
		return val
	}
}

// orderedMapToPlain recursively converts an OrderedMap to a plain map[string]any.
func orderedMapToPlain(om *OrderedMap) map[string]any {
	out := make(map[string]any, len(om.Keys))
	for _, key := range om.Keys {
		out[key] = jsonPrepareValue(om.Values[key])
	}
	return out
}

// buildJSONDiff converts a single Difference into a jsonDiff struct.
func buildJSONDiff(diff Difference, opts *FormatOptions) jsonDiff {
	path := diff.Path.String()
	if opts.UseGoPatchStyle {
		path = diff.Path.GoPatchString()
	}
	return jsonDiff{
		Path:          path,
		Type:          jsonDiffTypeName(diff.Type),
		From:          jsonPrepareValue(diff.From),
		To:            jsonPrepareValue(diff.To),
		DocumentIndex: diff.DocumentIndex,
		DocumentName:  diff.DocumentName,
	}
}

// FormatSingle renders a single difference as a JSON object (without array wrapper).
func (f *JSONFormatter) FormatSingle(diff Difference, opts *FormatOptions) string {
	if opts == nil {
		opts = DefaultFormatOptions()
	}
	d := buildJSONDiff(diff, opts)
	out, err := json.Marshal(d)
	if err != nil {
		return "{}\n"
	}
	return string(out) + "\n"
}

// jsonMarshalIndent marshals v as indented JSON, returning "[]" on error.
func jsonMarshalIndent(v any) string {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "[]\n"
	}
	return string(out) + "\n"
}

// Format renders differences as a JSON array.
func (f *JSONFormatter) Format(diffs []Difference, opts *FormatOptions) string {
	if opts == nil {
		opts = DefaultFormatOptions()
	}

	items := make([]jsonDiff, len(diffs))
	for i, diff := range diffs {
		items[i] = buildJSONDiff(diff, opts)
	}

	return jsonMarshalIndent(items)
}

// FormatAll renders all diff groups as a single JSON array for directory mode.
// Implements StructuredFormatter interface.
func (f *JSONFormatter) FormatAll(groups []DiffGroup, opts *FormatOptions) string {
	if opts == nil {
		opts = DefaultFormatOptions()
	}

	total := 0
	for _, g := range groups {
		total += len(g.Diffs)
	}

	items := make([]jsonDirDiff, 0, total)
	for _, group := range groups {
		for _, diff := range group.Diffs {
			d := buildJSONDiff(diff, opts)
			items = append(items, jsonDirDiff{
				File:     group.FilePath,
				jsonDiff: d,
			})
		}
	}

	return jsonMarshalIndent(items)
}

// JSONPatchFormatter renders differences as an RFC 6902 JSON Patch array.
// DiffOrderChanged is skipped (RFC 6902 has no reorder operation). DiffUnchanged
// is likewise skipped (no "unchanged" op), so inverse mode yields an empty patch.
type JSONPatchFormatter struct{}

// jsonPatchOp is a single RFC 6902 operation (add/replace).
// Value is always included — RFC 6902 requires it, even when null.
type jsonPatchOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

// jsonPatchRemoveOp is an RFC 6902 "remove" operation (no value field).
type jsonPatchRemoveOp struct {
	Op   string `json:"op"`
	Path string `json:"path"`
}

// jsonPatchDirGroup wraps per-file patches for directory mode.
type jsonPatchDirGroup struct {
	File  string `json:"file"`
	Patch []any  `json:"patch"`
}

// rfc6902OpName maps DiffType to RFC 6902 operation names.
// Returns empty string for DiffOrderChanged and DiffUnchanged (both skipped).
func rfc6902OpName(dt DiffType) string {
	switch dt {
	case DiffAdded:
		return "add"
	case DiffRemoved:
		return "remove"
	case DiffModified:
		return "replace"
	default:
		return ""
	}
}

// buildJSONPatchPath builds an RFC 6901 JSON Pointer path for a difference.
// Multi-document diffs get the document index prepended as the first segment.
func buildJSONPatchPath(diff Difference) string {
	path := diff.Path

	// Prepend document index for multi-document YAML
	if idx, rest, ok := path.DocIndexPrefix(); ok {
		return "/" + strconv.Itoa(idx) + rest.JSONPointerString()
	}

	return path.JSONPointerString()
}

// expandMapKeyDiff converts a parent-path map-key diff into a child-path diff.
// The diff engine reports map key adds/removes at the parent path with a
// single-key *OrderedMap wrapping the actual key-value pair. This function
// appends the key to the path and unwraps the value for RFC 6902 compatibility.
// Multi-key OrderedMaps (e.g. list items matched by identifier) are left as-is.
func expandMapKeyDiff(diff Difference) Difference {
	switch diff.Type {
	case DiffRemoved:
		if om, ok := diff.From.(*OrderedMap); ok && len(om.Keys) == 1 {
			key := om.Keys[0]
			diff.Path = diff.Path.Append(key)
			diff.From = om.Values[key]
		}
	case DiffAdded:
		if om, ok := diff.To.(*OrderedMap); ok && len(om.Keys) == 1 {
			key := om.Keys[0]
			diff.Path = diff.Path.Append(key)
			diff.To = om.Values[key]
		}
	}
	return diff
}

// resolvedPatchDiff prepares a Difference for RFC 6902 emission, substituting
// patchPath when populated by identifier-matched sequence comparison and
// expanding parent-path map-key wrappers only when the diff is not already
// targeting a specific sequence slot.
func resolvedPatchDiff(diff Difference) Difference {
	if len(diff.patchPath) > 0 {
		isListSlot := len(diff.patchPath) > len(diff.Path)
		diff.Path = diff.patchPath
		if isListSlot {
			return diff
		}
	}
	return expandMapKeyDiff(diff)
}

// buildJSONPatchOp converts a resolved Difference to an RFC 6902 operation struct.
// Returns nil for DiffOrderChanged and DiffUnchanged.
func buildJSONPatchOp(diff Difference) any {
	op := rfc6902OpName(diff.Type)
	if op == "" {
		return nil
	}

	diff = resolvedPatchDiff(diff)
	pointer := buildJSONPatchPath(diff)

	if diff.Type == DiffRemoved {
		return jsonPatchRemoveOp{Op: op, Path: pointer}
	}

	return jsonPatchOp{
		Op:    op,
		Path:  pointer,
		Value: jsonPrepareValue(diff.To),
	}
}

const (
	patchPhaseDefault     = iota // replace & map-key ops (run on original indices)
	patchPhaseArrayRemove        // array-element removals (run descending by depth & index)
	patchPhaseArrayAdd           // array-element additions (run after removals)
)

type orderedPatchOp struct {
	op       any
	phase    int
	depth    int
	arrayIdx int
}

// buildJSONPatchOps builds RFC 6902 operations in index-safe application order:
// modifications and map-key ops first (operating on original indices), then
// array-element removals in descending index order (deeper paths first), then
// array-element additions.
func buildJSONPatchOps(diffs []Difference) []any {
	entries := make([]orderedPatchOp, 0, len(diffs))
	for _, diff := range diffs {
		op := buildJSONPatchOp(diff)
		if op == nil {
			continue
		}
		resolved := resolvedPatchDiff(diff)
		entry := orderedPatchOp{op: op}
		if !resolved.Path.IsBareDocIndex() {
			last := resolved.Path.Last()
			if diff.Type == DiffRemoved && resolved.Path.HasNumericLast() {
				entry.phase = patchPhaseArrayRemove
				entry.depth = len(resolved.Path)
				entry.arrayIdx, _ = strconv.Atoi(last)
			} else if diff.Type == DiffAdded && (last == "-" || resolved.Path.HasNumericLast()) {
				entry.phase = patchPhaseArrayAdd
			}
		}
		entries = append(entries, entry)
	}

	slices.SortStableFunc(entries, func(a, b orderedPatchOp) int {
		return cmp.Or(
			cmp.Compare(a.phase, b.phase),
			cmp.Compare(b.depth, a.depth),
			cmp.Compare(b.arrayIdx, a.arrayIdx),
		)
	})

	ops := make([]any, len(entries))
	for i, e := range entries {
		ops[i] = e.op
	}
	return ops
}

// Format renders differences as an RFC 6902 JSON Patch array.
func (f *JSONPatchFormatter) Format(diffs []Difference, _ *FormatOptions) string {
	return jsonMarshalIndent(buildJSONPatchOps(diffs))
}

// FormatAll renders all diff groups as file-grouped JSON Patch arrays for directory mode.
// Implements StructuredFormatter interface.
func (f *JSONPatchFormatter) FormatAll(groups []DiffGroup, _ *FormatOptions) string {
	result := make([]jsonPatchDirGroup, 0, len(groups))
	for _, group := range groups {
		ops := buildJSONPatchOps(group.Diffs)
		if len(ops) > 0 {
			result = append(result, jsonPatchDirGroup{
				File:  group.FilePath,
				Patch: ops,
			})
		}
	}
	return jsonMarshalIndent(result)
}
