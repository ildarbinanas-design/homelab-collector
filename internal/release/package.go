package release

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"personalos.local/homelab-collector/internal/collection"
	"personalos.local/homelab-collector/internal/manifest"
)

const (
	CollectorVersion = manifest.CollectorVersion
	TargetOS         = "darwin"
	TargetArch       = "arm64"
)

var sourceCommitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

var contractSpecs = []Contract{
	{Name: "collector-capability-manifest", SchemaVersion: manifest.CapabilityContractVersion, SHA256: manifest.CapabilityContractSHA256},
	{Name: "collector-run-plan", SchemaVersion: collection.RunPlanContractVersion, SHA256: collection.RunPlanContractSHA256},
	{Name: "collector-bundle", SchemaVersion: collection.BundleContractVersion, SHA256: collection.BundleContractSHA256},
}

type Options struct {
	SourceDir    string
	OutputDir    string
	SourceCommit string
}

type Artifact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type Contract struct {
	Name          string `json:"name"`
	SchemaVersion int    `json:"schema_version"`
	SHA256        string `json:"sha256"`
}

type Target struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type Manifest struct {
	SchemaVersion    int        `json:"schema_version"`
	RecordType       string     `json:"record_type"`
	CollectorVersion string     `json:"collector_version"`
	SourceCommit     string     `json:"source_commit"`
	GoVersion        string     `json:"go_version"`
	Target           Target     `json:"target"`
	BuildFlags       []string   `json:"build_flags"`
	Binary           Artifact   `json:"binary"`
	Archive          Artifact   `json:"archive"`
	Contracts        []Contract `json:"contracts"`
}

type Result struct {
	Version        string `json:"version"`
	SourceCommit   string `json:"source_commit"`
	BinarySHA256   string `json:"binary_sha256"`
	ArchivePath    string `json:"archive_path"`
	ArchiveSHA256  string `json:"archive_sha256"`
	ManifestPath   string `json:"manifest_path"`
	ManifestSHA256 string `json:"manifest_sha256"`
	ChecksumsPath  string `json:"checksums_path"`
}

func BuildPackage(options Options) (Result, error) {
	if !sourceCommitPattern.MatchString(options.SourceCommit) {
		return Result{}, fmt.Errorf("source commit must be exactly 40 lowercase hexadecimal characters")
	}
	if options.SourceDir == "" || options.OutputDir == "" {
		return Result{}, fmt.Errorf("source and output directories are required")
	}
	if err := os.MkdirAll(options.OutputDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create output directory: %w", err)
	}

	contracts := make([]Contract, 0, len(contractSpecs))
	for _, contract := range contractSpecs {
		contractPath := filepath.Join(options.SourceDir, "contracts", contract.Name+".schema.json")
		contractHash, err := fileSHA256(contractPath)
		if err != nil {
			return Result{}, fmt.Errorf("hash %s contract: %w", contract.Name, err)
		}
		if contractHash != contract.SHA256 {
			return Result{}, fmt.Errorf("%s contract SHA-256 = %s, want %s", contract.Name, contractHash, contract.SHA256)
		}
		contracts = append(contracts, contract)
	}

	temporaryDir, err := os.MkdirTemp("", "homelab-collector-release-")
	if err != nil {
		return Result{}, fmt.Errorf("create temporary build directory: %w", err)
	}
	defer os.RemoveAll(temporaryDir)

	binaryPath := filepath.Join(temporaryDir, "homelab-collector")
	command := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", binaryPath, "./cmd/homelab-collector")
	command.Dir = options.SourceDir
	command.Env = replaceEnvironment(os.Environ(), map[string]string{
		"CGO_ENABLED": "0",
		"GOOS":        TargetOS,
		"GOARCH":      TargetArch,
	})
	if output, err := command.CombinedOutput(); err != nil {
		return Result{}, fmt.Errorf("build collector: %w: %s", err, strings.TrimSpace(string(output)))
	}

	binaryHash, err := fileSHA256(binaryPath)
	if err != nil {
		return Result{}, fmt.Errorf("hash collector binary: %w", err)
	}
	archiveName := "homelab-collector_" + CollectorVersion + "_darwin_arm64.tar.gz"
	archivePath := filepath.Join(options.OutputDir, archiveName)
	if err := createArchive(archivePath, binaryPath); err != nil {
		return Result{}, err
	}
	archiveHash, err := fileSHA256(archivePath)
	if err != nil {
		return Result{}, fmt.Errorf("hash release archive: %w", err)
	}

	manifest := Manifest{
		SchemaVersion:    2,
		RecordType:       "homelab_collector_release_manifest",
		CollectorVersion: CollectorVersion,
		SourceCommit:     options.SourceCommit,
		GoVersion:        runtime.Version(),
		Target:           Target{OS: TargetOS, Architecture: TargetArch},
		BuildFlags: []string{
			"CGO_ENABLED=0",
			"GOOS=darwin",
			"GOARCH=arm64",
			"-trimpath",
			"-buildvcs=false",
		},
		Binary:    Artifact{Name: "homelab-collector", SHA256: binaryHash},
		Archive:   Artifact{Name: archiveName, SHA256: archiveHash},
		Contracts: contracts,
	}
	manifestName := "homelab-collector_" + CollectorVersion + "_manifest.json"
	manifestPath := filepath.Join(options.OutputDir, manifestName)
	if err := writeJSON(manifestPath, manifest); err != nil {
		return Result{}, err
	}
	manifestHash, err := fileSHA256(manifestPath)
	if err != nil {
		return Result{}, fmt.Errorf("hash release manifest: %w", err)
	}

	checksumsName := "homelab-collector_" + CollectorVersion + "_checksums.txt"
	checksumsPath := filepath.Join(options.OutputDir, checksumsName)
	checksums := fmt.Sprintf("%s  %s\n%s  %s\n", archiveHash, archiveName, manifestHash, manifestName)
	if err := os.WriteFile(checksumsPath, []byte(checksums), 0o644); err != nil {
		return Result{}, fmt.Errorf("write checksums: %w", err)
	}

	return Result{
		Version:        CollectorVersion,
		SourceCommit:   options.SourceCommit,
		BinarySHA256:   binaryHash,
		ArchivePath:    archivePath,
		ArchiveSHA256:  archiveHash,
		ManifestPath:   manifestPath,
		ManifestSHA256: manifestHash,
		ChecksumsPath:  checksumsPath,
	}, nil
}

func createArchive(archivePath, binaryPath string) (returnError error) {
	payload, err := os.ReadFile(binaryPath)
	if err != nil {
		return fmt.Errorf("read collector binary: %w", err)
	}
	file, err := os.OpenFile(archivePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("create release archive: %w", err)
	}
	defer func() {
		if err := file.Close(); returnError == nil && err != nil {
			returnError = fmt.Errorf("close release archive: %w", err)
		}
	}()

	gzipWriter, err := gzip.NewWriterLevel(file, gzip.BestCompression)
	if err != nil {
		return fmt.Errorf("create gzip writer: %w", err)
	}
	gzipWriter.Header.ModTime = time.Unix(0, 0).UTC()
	gzipWriter.Header.OS = 255
	tarWriter := tar.NewWriter(gzipWriter)
	header := &tar.Header{
		Name:     "homelab-collector",
		Mode:     0o755,
		Size:     int64(len(payload)),
		ModTime:  time.Unix(0, 0).UTC(),
		Typeflag: tar.TypeReg,
		Format:   tar.FormatUSTAR,
	}
	if err := tarWriter.WriteHeader(header); err != nil {
		return fmt.Errorf("write archive header: %w", err)
	}
	if _, err := tarWriter.Write(payload); err != nil {
		return fmt.Errorf("write archive payload: %w", err)
	}
	if err := tarWriter.Close(); err != nil {
		return fmt.Errorf("close tar stream: %w", err)
	}
	if err := gzipWriter.Close(); err != nil {
		return fmt.Errorf("close gzip stream: %w", err)
	}
	return nil
}

func writeJSON(path string, value any) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode release manifest: %w", err)
	}
	payload = append(payload, '\n')
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		return fmt.Errorf("write release manifest: %w", err)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func replaceEnvironment(environment []string, replacements map[string]string) []string {
	result := make([]string, 0, len(environment)+len(replacements))
	for _, item := range environment {
		key, _, found := strings.Cut(item, "=")
		if found {
			if _, replace := replacements[key]; replace {
				continue
			}
		}
		result = append(result, item)
	}
	for _, key := range []string{"CGO_ENABLED", "GOOS", "GOARCH"} {
		result = append(result, key+"="+replacements[key])
	}
	return result
}
