package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"personalos.local/homelab-collector/internal/collection"
	"personalos.local/homelab-collector/internal/manifest"
)

const (
	exitOK       = 0
	exitUsage    = 64
	exitData     = 65
	exitSoftware = 70
)

type dependencies struct {
	buildManifest func() (manifest.Manifest, error)
	collect       func(io.Reader) (collection.Bundle, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runWithDependencies(args, stdin, stdout, stderr, dependencies{
		buildManifest: manifest.BuildCurrent,
		collect:       collection.CollectCurrent,
	})
}

func runWithDependencies(args []string, stdin io.Reader, stdout, stderr io.Writer, deps dependencies) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Fprintf(stdout, "%s %s\n", manifest.CollectorName, manifest.CollectorVersion)
		return exitOK
	}
	if len(args) == 3 && args[0] == "doctor" && args[1] == "--format" && args[2] == "json" {
		document, err := deps.buildManifest()
		if err != nil {
			fmt.Fprintln(stderr, "COLLECTOR_ARTIFACT_ERROR")
			return exitSoftware
		}
		if err := writeJSON(stdout, document); err != nil {
			fmt.Fprintln(stderr, "MANIFEST_ENCODE_ERROR")
			return exitSoftware
		}
		return exitOK
	}
	if len(args) == 3 && args[0] == "collect" && args[1] == "--plan" && args[2] == "-" {
		bundle, err := deps.collect(stdin)
		if err != nil {
			if errors.Is(err, collection.ErrInvalidPlan) {
				fmt.Fprintln(stderr, "COLLECT_PLAN_INVALID")
				return exitData
			}
			fmt.Fprintln(stderr, "COLLECT_INTERNAL_ERROR")
			return exitSoftware
		}
		if err := writeJSON(stdout, bundle); err != nil {
			fmt.Fprintln(stderr, "BUNDLE_ENCODE_ERROR")
			return exitSoftware
		}
		return exitOK
	}
	fmt.Fprintln(stderr, "usage: homelab-collector doctor --format json | homelab-collector collect --plan - | homelab-collector version")
	return exitUsage
}

func writeJSON(output io.Writer, value any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	written, err := output.Write(payload)
	if err != nil {
		return err
	}
	if written != len(payload) {
		return io.ErrShortWrite
	}
	return nil
}
