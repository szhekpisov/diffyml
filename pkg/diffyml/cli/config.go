// config.go - YAML configuration file support.
//
// Loads .diffyml.yml from the current directory (or --config path).
// Config file values are applied as defaults; CLI flags override them.
package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/szhekpisov/diffyml/pkg/diffyml"
	"go.yaml.in/yaml/v3"
)

// FileConfig represents the YAML configuration file structure.
// All scalar fields are pointers to distinguish "not set" (nil) from zero values.
type FileConfig struct {
	// Output options
	Output    *string `yaml:"output"`
	Color     *string `yaml:"color"`
	TrueColor *string `yaml:"truecolor"`

	// Comparison options
	IgnoreOrderChanges      *bool `yaml:"ignore-order-changes"`
	IgnoreWhitespaceChanges *bool `yaml:"ignore-whitespace-changes"`
	FormatStrings           *bool `yaml:"format-strings"`
	IgnoreValueChanges      *bool `yaml:"ignore-value-changes"`
	DetectKubernetes        *bool `yaml:"detect-kubernetes"`
	DetectRenames           *bool `yaml:"detect-renames"`
	IgnoreApiVersion        *bool `yaml:"ignore-api-version"`
	NoCertInspection        *bool `yaml:"no-cert-inspection"`
	Swap                    *bool `yaml:"swap"`
	Unchanged               *bool `yaml:"unchanged"`

	// Filtering options
	Filter                []string `yaml:"filter"`
	Exclude               []string `yaml:"exclude"`
	FilterRegexp          []string `yaml:"filter-regexp"`
	ExcludeRegexp         []string `yaml:"exclude-regexp"`
	AdditionalIdentifiers []string `yaml:"additional-identifier"`

	// Neat options (curated K8s/Helm/ArgoCD/Flux noise filter)
	Neat *NeatFileConfig `yaml:"neat"`

	// Sensitive value masking options
	MaskSecrets     *bool    `yaml:"mask-secrets"`
	MaskPaths       []string `yaml:"mask-path"`
	MaskPathRegexp  []string `yaml:"mask-path-regexp"`
	MaskPlaceholder *string  `yaml:"mask-placeholder"`

	// Display options
	OmitHeader            *bool `yaml:"omit-header"`
	UseGoPatchStyle       *bool `yaml:"use-go-patch-style"`
	MultiLineContextLines *int  `yaml:"multi-line-context-lines"`

	// Chroot options
	Chroot                *string `yaml:"chroot"`
	ChrootFrom            *string `yaml:"chroot-of-from"`
	ChrootTo              *string `yaml:"chroot-of-to"`
	ChrootListToDocuments *bool   `yaml:"chroot-list-to-documents"`

	// AI Summary options
	Summary      *bool   `yaml:"summary"`
	SummaryModel *string `yaml:"summary-model"`

	// Exit code behavior
	SetExitCode *bool `yaml:"set-exit-code"`

	// Custom color options
	Colors *ColorOverrides `yaml:"colors"`
}

// ColorOverrides holds custom color specifications for config file.
type ColorOverrides struct {
	Added    *string `yaml:"added"`
	Removed  *string `yaml:"removed"`
	Modified *string `yaml:"modified"`
	Context  *string `yaml:"context"`
	DocName  *string `yaml:"doc-name"`
}

// NeatFileConfig is the YAML representation of --neat options. Unlike the
// CLI which uses opt-out flags (--no-neat-helm), the config file expresses
// each profile as a positive truth-table for readability. The Enabled field
// corresponds to --neat itself.
type NeatFileConfig struct {
	Enabled   *bool    `yaml:"enabled"`
	Helm      *bool    `yaml:"helm"`
	ArgoCD    *bool    `yaml:"argocd"`
	Flux      *bool    `yaml:"flux"`
	Status    *bool    `yaml:"status"`
	StripPath []string `yaml:"strip-path"`
	Explain   *bool    `yaml:"explain"`
}

// findConfigFile returns the config path: --config flag if given (must exist),
// else .diffyml.yml or .diffyml.yaml in cwd (empty string if absent).
func findConfigFile(configFlag string) (string, error) {
	if configFlag != "" {
		if _, err := os.Stat(configFlag); err != nil {
			return "", fmt.Errorf("config file %s: %w", configFlag, err)
		}
		return configFlag, nil
	}

	for _, name := range []string{".diffyml.yml", ".diffyml.yaml"} {
		if _, err := os.Stat(name); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		return name, nil
	}
	return "", nil
}

// loadConfigFile reads and parses a YAML config file.
// Returns nil for empty files. Rejects unknown keys.
func loadConfigFile(path string) (*FileConfig, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path is from --config flag or hardcoded default
	if err != nil {
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}

	var cfg FileConfig
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil // empty file
		}
		return nil, fmt.Errorf("parsing config file %s: %w", path, err)
	}

	return &cfg, nil
}

// flagNotSet returns true if none of the given flag names were explicitly set on CLI.
func flagNotSet(cliSet map[string]bool, names ...string) bool {
	for _, n := range names {
		if cliSet[n] {
			return false
		}
	}
	return true
}

// applyOpt copies *src into *dst when src is non-nil and none of names were set on CLI.
func applyOpt[T any](dst, src *T, cliSet map[string]bool, names ...string) {
	if src != nil && flagNotSet(cliSet, names...) {
		*dst = *src
	}
}

// applySlice copies src into *dst when src is non-empty and none of names were set on CLI.
func applySlice(dst *[]string, src []string, cliSet map[string]bool, names ...string) {
	if len(src) > 0 && flagNotSet(cliSet, names...) {
		*dst = src
	}
}

// applyInverted copies !*src into *dst when src is non-nil and none of names were set on CLI.
func applyInverted(dst, src *bool, cliSet map[string]bool, names ...string) {
	if src != nil && flagNotSet(cliSet, names...) {
		*dst = !*src
	}
}

// applyFileConfig applies config file values to CLIConfig,
// skipping fields explicitly set via CLI flags (tracked in cliSet).
func (c *CLIConfig) applyFileConfig(fc *FileConfig, cliSet map[string]bool) {
	if fc == nil {
		return
	}

	// Output options
	applyOpt(&c.Output, fc.Output, cliSet, "output", "o")
	applyOpt(&c.Color, fc.Color, cliSet, "color", "c")
	applyOpt(&c.TrueColor, fc.TrueColor, cliSet, "truecolor", "t")

	// Comparison options
	applyOpt(&c.IgnoreOrderChanges, fc.IgnoreOrderChanges, cliSet, "ignore-order-changes", "i")
	applyOpt(&c.IgnoreWhitespaceChanges, fc.IgnoreWhitespaceChanges, cliSet, "ignore-whitespace-changes")
	applyOpt(&c.FormatStrings, fc.FormatStrings, cliSet, "format-strings")
	applyOpt(&c.IgnoreValueChanges, fc.IgnoreValueChanges, cliSet, "ignore-value-changes", "v")
	applyOpt(&c.DetectKubernetes, fc.DetectKubernetes, cliSet, "detect-kubernetes")
	applyOpt(&c.DetectRenames, fc.DetectRenames, cliSet, "detect-renames")
	applyOpt(&c.IgnoreApiVersion, fc.IgnoreApiVersion, cliSet, "ignore-api-version")
	applyOpt(&c.NoCertInspection, fc.NoCertInspection, cliSet, "no-cert-inspection", "x")
	applyOpt(&c.Swap, fc.Swap, cliSet, "swap")
	applyOpt(&c.Unchanged, fc.Unchanged, cliSet, "unchanged", "u")

	// Filtering options (replace semantics: CLI replaces config entirely)
	applySlice(&c.Filter, fc.Filter, cliSet, "filter")
	applySlice(&c.Exclude, fc.Exclude, cliSet, "exclude")
	applySlice(&c.FilterRegexp, fc.FilterRegexp, cliSet, "filter-regexp")
	applySlice(&c.ExcludeRegexp, fc.ExcludeRegexp, cliSet, "exclude-regexp")
	applySlice(&c.AdditionalIdentifiers, fc.AdditionalIdentifiers, cliSet, "additional-identifier")

	// Neat options. Config uses positive truth-table (helm: false ⇒ drop helm),
	// CLI uses opt-out flags (--no-neat-helm), so polarity is inverted on apply.
	if fc.Neat != nil {
		applyOpt(&c.Neat, fc.Neat.Enabled, cliSet, "neat")
		applyInverted(&c.NoNeatHelm, fc.Neat.Helm, cliSet, "no-neat-helm")
		applyInverted(&c.NoNeatArgoCD, fc.Neat.ArgoCD, cliSet, "no-neat-argocd")
		applyInverted(&c.NoNeatFlux, fc.Neat.Flux, cliSet, "no-neat-flux")
		applyInverted(&c.NoNeatStatus, fc.Neat.Status, cliSet, "no-neat-status")
		applyOpt(&c.NeatExplain, fc.Neat.Explain, cliSet, "neat-explain")
		applySlice(&c.NeatStripPath, fc.Neat.StripPath, cliSet, "neat-strip-path")
	}

	// Sensitive value masking options
	applyOpt(&c.MaskSecrets, fc.MaskSecrets, cliSet, "mask-secrets")
	applySlice(&c.MaskPaths, fc.MaskPaths, cliSet, "mask-path")
	applySlice(&c.MaskPathRegexp, fc.MaskPathRegexp, cliSet, "mask-path-regexp")
	applyOpt(&c.MaskPlaceholder, fc.MaskPlaceholder, cliSet, "mask-placeholder")

	// Display options
	applyOpt(&c.OmitHeader, fc.OmitHeader, cliSet, "omit-header", "b")
	applyOpt(&c.UseGoPatchStyle, fc.UseGoPatchStyle, cliSet, "use-go-patch-style", "g")
	applyOpt(&c.MultiLineContextLines, fc.MultiLineContextLines, cliSet, "multi-line-context-lines")

	// Chroot options
	applyOpt(&c.Chroot, fc.Chroot, cliSet, "chroot")
	applyOpt(&c.ChrootFrom, fc.ChrootFrom, cliSet, "chroot-of-from")
	applyOpt(&c.ChrootTo, fc.ChrootTo, cliSet, "chroot-of-to")
	applyOpt(&c.ChrootListToDocuments, fc.ChrootListToDocuments, cliSet, "chroot-list-to-documents")

	// AI Summary options
	applyOpt(&c.Summary, fc.Summary, cliSet, "summary", "S")
	applyOpt(&c.SummaryModel, fc.SummaryModel, cliSet, "summary-model")

	// Exit code behavior
	applyOpt(&c.SetExitCode, fc.SetExitCode, cliSet, "set-exit-code", "s")
}

// loadColorPalette builds a custom color palette from config file and environment variables.
// Environment variables override config file values. Returns nil when no custom colors are set.
func loadColorPalette(fc *FileConfig) (*diffyml.CustomColorPalette, error) {
	palette := diffyml.DefaultCustomColorPalette()
	anyCustom := false

	var colors ColorOverrides
	if fc != nil && fc.Colors != nil {
		colors = *fc.Colors
	}

	entries := []struct {
		name   string
		envVar string
		cfgVal *string
		target **diffyml.CustomColor
	}{
		{"added", "DIFFYML_COLOR_ADDED", colors.Added, &palette.Added},
		{"removed", "DIFFYML_COLOR_REMOVED", colors.Removed, &palette.Removed},
		{"modified", "DIFFYML_COLOR_MODIFIED", colors.Modified, &palette.Modified},
		{"context", "DIFFYML_COLOR_CONTEXT", colors.Context, &palette.Context},
		{"doc-name", "DIFFYML_COLOR_DOC_NAME", colors.DocName, &palette.DocName},
	}

	for _, e := range entries {
		spec := os.Getenv(e.envVar)
		source := e.envVar
		if spec == "" && e.cfgVal != nil {
			spec = *e.cfgVal
			source = "config file colors." + e.name
		}
		if spec == "" {
			continue
		}
		c, err := diffyml.ParseColor(spec)
		if err != nil {
			return nil, fmt.Errorf("invalid %s color (from %s): %w", e.name, source, err)
		}
		*e.target = c
		anyCustom = true
	}

	if !anyCustom {
		return nil, nil
	}
	return palette, nil
}
