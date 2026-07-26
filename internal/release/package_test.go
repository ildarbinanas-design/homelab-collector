package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestCreateArchiveIsByteStable(t *testing.T) {
	temporaryDir := t.TempDir()
	binaryPath := filepath.Join(temporaryDir, "binary")
	if err := os.WriteFile(binaryPath, []byte("fixed collector bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(temporaryDir, "first.tar.gz")
	second := filepath.Join(temporaryDir, "second.tar.gz")
	if err := createArchive(first, binaryPath); err != nil {
		t.Fatal(err)
	}
	if err := createArchive(second, binaryPath); err != nil {
		t.Fatal(err)
	}
	firstBytes, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	secondBytes, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("deterministic archives differ")
	}

	gzipReader, err := gzip.NewReader(bytes.NewReader(firstBytes))
	if err != nil {
		t.Fatal(err)
	}
	tarReader := tar.NewReader(gzipReader)
	header, err := tarReader.Next()
	if err != nil {
		t.Fatal(err)
	}
	if header.Name != "homelab-collector" || header.Mode != 0o755 || !header.ModTime.Equal(time.Unix(0, 0).UTC()) {
		t.Fatalf("unexpected archive header: %#v", header)
	}
}

func TestWriteJSONIsByteStable(t *testing.T) {
	temporaryDir := t.TempDir()
	manifest := Manifest{
		SchemaVersion:    2,
		RecordType:       "homelab_collector_release_manifest",
		CollectorVersion: CollectorVersion,
		SourceCommit:     "0123456789abcdef0123456789abcdef01234567",
		GoVersion:        "go1.test",
		Target:           Target{OS: TargetOS, Architecture: TargetArch},
		BuildFlags:       []string{"CGO_ENABLED=0", "GOOS=darwin", "GOARCH=arm64", "-trimpath", "-buildvcs=false"},
		Binary:           Artifact{Name: "homelab-collector", SHA256: contractSpecs[0].SHA256},
		Archive:          Artifact{Name: "archive.tar.gz", SHA256: contractSpecs[0].SHA256},
		Contracts:        append([]Contract{}, contractSpecs...),
	}
	paths := []string{filepath.Join(temporaryDir, "first.json"), filepath.Join(temporaryDir, "second.json")}
	for _, path := range paths {
		if err := writeJSON(path, manifest); err != nil {
			t.Fatal(err)
		}
	}
	first, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || len(first) == 0 || first[len(first)-1] != '\n' {
		t.Fatal("manifest JSON is not stable newline-terminated output")
	}
}

func TestReleaseBindsAllCollectorContractsAndVersion(t *testing.T) {
	if CollectorVersion != "0.2.0-poc.1" {
		t.Fatalf("collector version = %q", CollectorVersion)
	}
	if len(contractSpecs) != 3 {
		t.Fatalf("contract count = %d, want 3", len(contractSpecs))
	}
	want := []string{"collector-capability-manifest", "collector-run-plan", "collector-bundle"}
	for index, name := range want {
		if contractSpecs[index].Name != name || contractSpecs[index].SchemaVersion < 1 || len(contractSpecs[index].SHA256) != 64 {
			t.Fatalf("invalid contract binding: %#v", contractSpecs[index])
		}
	}
}

func TestBuildPackageRejectsInvalidCommitBeforeMutation(t *testing.T) {
	if _, err := BuildPackage(Options{SourceDir: t.TempDir(), OutputDir: t.TempDir(), SourceCommit: "main"}); err == nil {
		t.Fatal("invalid source commit accepted")
	}
}
