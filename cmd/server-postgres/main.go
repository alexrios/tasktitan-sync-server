package main

import (
	"github.com/alexrios/tasktitan-sync-server/cmd/server-postgres/cmd"
)

// Version information (set by build flags)
var (
	Version   = "dev"
	BuildTime = "unknown"
	GitCommit = "unknown"
)

func main() {
	// Set version information in cmd package
	cmd.Version = Version
	cmd.BuildTime = BuildTime
	cmd.GitCommit = GitCommit

	// Execute the root command
	cmd.Execute()
}
