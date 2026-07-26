package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"
	"time"
)

func fixedManifest() Manifest {
	return Build(BuildOptions{
		GOOS:           "darwin",
		GOARCH:         "arm64",
		ArtifactSHA256: "a4d26868017c0ccffe2efe50944ef4211834660cca83423626c5ef9ceef12822",
		Now:            time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC),
		ToolUsable: func(path string) bool {
			return path == "/usr/sbin/system_profiler" || path == "/usr/sbin/sysctl" || path == "/usr/bin/sw_vers"
		},
	})
}

func TestVendoredContractHash(t *testing.T) {
	path := filepath.Join("..", "..", "contracts", "collector-capability-manifest.schema.json")
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	if got := hex.EncodeToString(sum[:]); got != CapabilityContractSHA256 {
		t.Fatalf("contract hash = %s, want %s", got, CapabilityContractSHA256)
	}
}

func TestGeneratedManifestMatchesVendoredV1Contract(t *testing.T) {
	payload, err := json.Marshal(fixedManifest())
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatal(err)
	}
	validateManifestDocument(t, document)
}

func TestDarwinManifestCoversAllRuntimeStates(t *testing.T) {
	states := map[string]bool{}
	for _, capability := range fixedManifest().Capabilities {
		states[capability.State] = true
	}
	for _, state := range []string{"supported", "unavailable", "permission_required"} {
		if !states[state] {
			t.Errorf("runtime state %q not represented", state)
		}
	}
}

func TestDarwinManifestSupportsBoundedCollectionCapabilities(t *testing.T) {
	capabilities := fixedManifest().Capabilities
	for _, name := range []string{"hardware.sysctl", "software_environment.runtime_architecture"} {
		capability, ok := capabilities[name]
		if !ok || capability.State != "supported" || !capability.ReadOnly || capability.Method == "" {
			t.Fatalf("capability %q is not supported read-only: %#v", name, capability)
		}
	}
}

func TestFixedInputsAreByteStable(t *testing.T) {
	first, err := json.Marshal(fixedManifest())
	if err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(fixedManifest())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("manifest is not byte-stable for identical inputs")
	}
}

func validateManifestDocument(t *testing.T, document map[string]any) {
	t.Helper()
	requireKeys(t, document, "capabilities", "collector", "complete", "generated_at", "record_type", "schema_version", "target")
	if document["schema_version"] != float64(1) || document["record_type"] != "collector_capability_manifest" || document["complete"] != true {
		t.Fatal("invalid manifest root constants")
	}
	if _, err := time.Parse(time.RFC3339Nano, document["generated_at"].(string)); err != nil {
		t.Fatalf("invalid generated_at: %v", err)
	}

	collector := document["collector"].(map[string]any)
	requireKeys(t, collector, "artifact_sha256", "mode", "name", "version")
	shaPattern := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if !shaPattern.MatchString(collector["artifact_sha256"].(string)) || collector["mode"] != "read_only" {
		t.Fatal("invalid collector contract")
	}

	target := document["target"].(map[string]any)
	requireKeys(t, target, "architecture", "execution_environment", "os_family")
	if target["os_family"] != "macos" || target["architecture"] != "arm64" || target["execution_environment"] != "native" {
		t.Fatal("invalid target contract")
	}

	namePattern := regexp.MustCompile(`^[a-z][a-z0-9]*(?:[._-][a-z0-9]+)*$`)
	reasonPattern := regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
	capabilities := document["capabilities"].(map[string]any)
	if len(capabilities) == 0 {
		t.Fatal("capabilities must not be empty")
	}
	for name, raw := range capabilities {
		if !namePattern.MatchString(name) {
			t.Fatalf("invalid capability name %q", name)
		}
		capability := raw.(map[string]any)
		if capability["read_only"] != true {
			t.Fatalf("capability %q is not read-only", name)
		}
		layer := capability["layer"]
		if layer != "hardware" && layer != "software_environment" {
			t.Fatalf("capability %q has invalid layer", name)
		}
		switch capability["state"] {
		case "supported":
			requireKeys(t, capability, "layer", "method", "read_only", "state")
			if capability["method"] == "" {
				t.Fatalf("capability %q has empty method", name)
			}
		case "unavailable":
			requireKeys(t, capability, "layer", "read_only", "reason_code", "state")
			if !reasonPattern.MatchString(capability["reason_code"].(string)) {
				t.Fatalf("capability %q has invalid reason code", name)
			}
		case "permission_required":
			requireKeys(t, capability, "layer", "permission", "read_only", "reason_code", "state")
			if !reasonPattern.MatchString(capability["reason_code"].(string)) {
				t.Fatalf("capability %q has invalid reason code", name)
			}
			permission := capability["permission"].(map[string]any)
			requireKeys(t, permission, "kind", "purpose", "scope")
			if permission["kind"] != "kernel_interface" || permission["scope"] == "" || permission["purpose"] == "" {
				t.Fatalf("capability %q has invalid permission", name)
			}
		default:
			t.Fatalf("capability %q has invalid state", name)
		}
	}
}

func requireKeys(t *testing.T, value map[string]any, expected ...string) {
	t.Helper()
	actual := make([]string, 0, len(value))
	for key := range value {
		actual = append(actual, key)
	}
	sort.Strings(actual)
	sort.Strings(expected)
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("keys = %v, want %v", actual, expected)
	}
}
