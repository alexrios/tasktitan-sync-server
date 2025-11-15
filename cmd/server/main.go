package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/alexrios/tasktitan-sync-server/cmd/server/cmd"
)

// Version information (set by build flags)
const (
	DevVersion       = "dev"
	UnknownGitCommit = "unknown"
	BuildTime        = "unknown"
)

func main() {
	version := runtime.Version()
	if version == "" {
		cmd.Version = DevVersion
	}

	cmd.GitCommit = UnknownGitCommit
	buildInfo, ok := debug.ReadBuildInfo()
	if !ok {
		// Build info not available
	}
	if buildInfo != nil {
		for _, setting := range buildInfo.Settings {
			switch setting.Key {
			case "vcs.revision":
				cmd.GitCommit = setting.Value
			}
		}
	}

	cmd.BuildTime = BuildTime

	// Execute the root command
	if err := cmd.Execute(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
