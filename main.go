package main

import (
	"os"

	"github.com/szhekpisov/diffyml/pkg/diffyml/cli"
)

// Version information - can be overridden at build time using ldflags
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

// formatVersion returns the version information string
func formatVersion() string {
	return "diffyml version " + version + " (commit: " + commit + ", built: " + buildDate + ")\n"
}

func main() {
	cfg := cli.NewCLIConfig()

	showVersion, showHelp := cfg.CheckEarlyExitFlag(os.Args[1:])
	if showVersion {
		_, _ = os.Stdout.WriteString(formatVersion())
		os.Exit(0)
	}
	if showHelp {
		_, _ = os.Stdout.WriteString(cfg.Usage())
		os.Exit(0)
	}

	if err := cfg.ParseArgs(os.Args[1:]); err != nil {
		_, _ = os.Stderr.WriteString("Error: " + err.Error() + "\n")
		os.Exit(cli.ExitCodeError)
	}

	result := cli.Run(cfg, nil)
	os.Exit(result.Code)
}
