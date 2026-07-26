package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"personalos.local/homelab-collector/internal/manifest"
)

const (
	exitOK       = 0
	exitUsage    = 64
	exitSoftware = 70
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Fprintf(stdout, "%s %s\n", manifest.CollectorName, manifest.CollectorVersion)
		return exitOK
	}
	if len(args) != 3 || args[0] != "doctor" || args[1] != "--format" || args[2] != "json" {
		fmt.Fprintln(stderr, "usage: homelab-collector doctor --format json | homelab-collector version")
		return exitUsage
	}

	document, err := manifest.BuildCurrent()
	if err != nil {
		fmt.Fprintf(stderr, "COLLECTOR_ARTIFACT_ERROR: %v\n", err)
		return exitSoftware
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(document); err != nil {
		fmt.Fprintf(stderr, "MANIFEST_ENCODE_ERROR: %v\n", err)
		return exitSoftware
	}
	return exitOK
}
