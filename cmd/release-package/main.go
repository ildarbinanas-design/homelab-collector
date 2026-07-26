package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"personalos.local/homelab-collector/internal/release"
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
	flags := flag.NewFlagSet("release-package", flag.ContinueOnError)
	flags.SetOutput(stderr)
	sourceDir := flags.String("source-dir", ".", "collector source repository")
	outputDir := flags.String("output-dir", "", "release asset output directory")
	sourceCommit := flags.String("source-commit", "", "exact 40-character source commit")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if flags.NArg() != 0 || *outputDir == "" || *sourceCommit == "" {
		fmt.Fprintln(stderr, "usage: release-package --source-commit <commit> --output-dir <directory> [--source-dir <repository>]")
		return exitUsage
	}
	result, err := release.BuildPackage(release.Options{
		SourceDir:    *sourceDir,
		OutputDir:    *outputDir,
		SourceCommit: *sourceCommit,
	})
	if err != nil {
		fmt.Fprintf(stderr, "RELEASE_PACKAGE_ERROR: %v\n", err)
		return exitSoftware
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(result); err != nil {
		fmt.Fprintf(stderr, "RELEASE_RESULT_ENCODE_ERROR: %v\n", err)
		return exitSoftware
	}
	return exitOK
}
