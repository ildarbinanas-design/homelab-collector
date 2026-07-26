package manifest

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"
)

const (
	CollectorName             = "homelab-collector"
	CollectorVersion          = "0.2.0-poc.1"
	CapabilityContractVersion = 1
	CapabilityContractSHA256  = "fb39aff1f71bec51084ebab06555fd8a02e773558dd5bb944446c9006eababd6"
)

type Collector struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	Mode           string `json:"mode"`
}

type Target struct {
	OSFamily             string `json:"os_family"`
	Architecture         string `json:"architecture"`
	ExecutionEnvironment string `json:"execution_environment"`
}

type Permission struct {
	Kind    string `json:"kind"`
	Scope   string `json:"scope"`
	Purpose string `json:"purpose"`
}

type Capability struct {
	Layer      string      `json:"layer"`
	State      string      `json:"state"`
	ReadOnly   bool        `json:"read_only"`
	Method     string      `json:"method,omitempty"`
	ReasonCode string      `json:"reason_code,omitempty"`
	Permission *Permission `json:"permission,omitempty"`
}

type Manifest struct {
	SchemaVersion int                   `json:"schema_version"`
	RecordType    string                `json:"record_type"`
	Collector     Collector             `json:"collector"`
	Target        Target                `json:"target"`
	GeneratedAt   string                `json:"generated_at"`
	Capabilities  map[string]Capability `json:"capabilities"`
	Complete      bool                  `json:"complete"`
}

type BuildOptions struct {
	GOOS           string
	GOARCH         string
	ArtifactSHA256 string
	Now            time.Time
	ToolUsable     func(string) bool
}

func BuildCurrent() (Manifest, error) {
	hash, err := ExecutableSHA256()
	if err != nil {
		return Manifest{}, fmt.Errorf("hash collector artifact: %w", err)
	}
	return Build(BuildOptions{
		GOOS:           runtime.GOOS,
		GOARCH:         runtime.GOARCH,
		ArtifactSHA256: hash,
		Now:            time.Now().UTC(),
		ToolUsable:     executableRegularFile,
	}), nil
}

func Build(options BuildOptions) Manifest {
	toolUsable := options.ToolUsable
	if toolUsable == nil {
		toolUsable = func(string) bool { return false }
	}

	capabilities := map[string]Capability{
		"hardware.linux_sysfs": unavailable("hardware", "PLATFORM_UNSUPPORTED"),
	}
	if options.GOOS == "darwin" {
		capabilities["hardware.apple_smc_sensors"] = Capability{
			Layer:      "hardware",
			State:      "permission_required",
			ReadOnly:   true,
			ReasonCode: "KERNEL_INTERFACE_PERMISSION_REQUIRED",
			Permission: &Permission{
				Kind:    "kernel_interface",
				Scope:   "read-only access to AppleSMC sensor keys",
				Purpose: "collect thermal telemetry without changing fan or power settings",
			},
		}
		capabilities["hardware.system_profile"] = toolCapability(
			"hardware",
			"/usr/sbin/system_profiler",
			"system_profiler SPHardwareDataType",
			toolUsable,
		)
		capabilities["hardware.sysctl"] = toolCapability(
			"hardware",
			"/usr/sbin/sysctl",
			"sysctl exact C1 hardware keys",
			toolUsable,
		)
		capabilities["software_environment.os_version"] = toolCapability(
			"software_environment",
			"/usr/bin/sw_vers",
			"sw_vers",
			toolUsable,
		)
		capabilities["software_environment.runtime_architecture"] = Capability{
			Layer:    "software_environment",
			State:    "supported",
			ReadOnly: true,
			Method:   "Go runtime.GOARCH",
		}
	} else {
		capabilities["hardware.apple_smc_sensors"] = unavailable("hardware", "PLATFORM_UNSUPPORTED")
		capabilities["hardware.system_profile"] = unavailable("hardware", "PLATFORM_UNSUPPORTED")
		capabilities["hardware.sysctl"] = unavailable("hardware", "PLATFORM_UNSUPPORTED")
		capabilities["software_environment.os_version"] = unavailable("software_environment", "PLATFORM_UNSUPPORTED")
		capabilities["software_environment.runtime_architecture"] = unavailable("software_environment", "PLATFORM_UNSUPPORTED")
	}

	return Manifest{
		SchemaVersion: 1,
		RecordType:    "collector_capability_manifest",
		Collector: Collector{
			Name:           CollectorName,
			Version:        CollectorVersion,
			ArtifactSHA256: options.ArtifactSHA256,
			Mode:           "read_only",
		},
		Target: Target{
			OSFamily:             osFamily(options.GOOS),
			Architecture:         options.GOARCH,
			ExecutionEnvironment: "native",
		},
		GeneratedAt:  options.Now.UTC().Format(time.RFC3339Nano),
		Capabilities: capabilities,
		Complete:     true,
	}
}

func ExecutableSHA256() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func executableRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

func toolCapability(layer, path, method string, usable func(string) bool) Capability {
	if !usable(path) {
		return unavailable(layer, "TOOL_NOT_FOUND")
	}
	return Capability{
		Layer:    layer,
		State:    "supported",
		ReadOnly: true,
		Method:   method,
	}
}

func unavailable(layer, reason string) Capability {
	return Capability{
		Layer:      layer,
		State:      "unavailable",
		ReadOnly:   true,
		ReasonCode: reason,
	}
}

func osFamily(goos string) string {
	switch goos {
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	case "windows":
		return "windows"
	default:
		return "unknown"
	}
}
