package cmd

import (
	"fmt"
	"log"
	"os"
	"strconv"

	"github.com/spf13/cobra"
)

// envDefault returns the value of the environment variable if set, otherwise the fallback.
func envDefault(envVar, fallback string) string {
	if v := os.Getenv(envVar); v != "" {
		return v
	}
	return fallback
}

// envDefaultInt returns the integer value of the environment variable if set, otherwise the fallback.
func envDefaultInt(envVar string, fallback int) int {
	if v := os.Getenv(envVar); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

// newRootCmd builds the full command tree. Every command except serve is
// a client of a running server's REST API.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "epd",
		Short:         "Drive an e-paper display server (epd serve) and its REST API",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newServeCmd())
	addClientCommands(root)
	return root
}

// Execute runs the CLI. It is called by main.main().
func Execute(version string) {
	log.SetFlags(0)
	root := newRootCmd()
	root.Version = version
	root.SetVersionTemplate(`{{with .Name}}{{printf "%s " .}}{{end}}{{printf "%s" .Version}}
`)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "epd:", err)
		os.Exit(1)
	}
}
