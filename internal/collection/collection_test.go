package collection

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVendoredCollectionContractHashes(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"run-plan", "collector-run-plan.schema.json", RunPlanContractSHA256},
		{"bundle", "collector-bundle.schema.json", BundleContractSHA256},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload, err := os.ReadFile(filepath.Join("..", "..", "contracts", test.path))
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(payload)
			if got := hex.EncodeToString(sum[:]); got != test.want {
				t.Fatalf("contract hash = %s, want %s", got, test.want)
			}
		})
	}
}

func TestCollectReturnsEightLayeredObservations(t *testing.T) {
	plan := fixedPlan()
	payload := canonicalPlan(t, plan)
	options, calls := fixedOptions()
	bundle, err := Collect(payload, options)
	if err != nil {
		t.Fatal(err)
	}
	if !bundle.Complete || len(bundle.Diagnostics) != 0 {
		t.Fatalf("unexpected incomplete bundle: %#v", bundle.Diagnostics)
	}
	if len(bundle.Observations.Hardware) != 4 || len(bundle.Observations.SoftwareEnvironment) != 4 {
		t.Fatalf("observation counts = %d/%d", len(bundle.Observations.Hardware), len(bundle.Observations.SoftwareEnvironment))
	}
	if len(*calls) != 7 {
		t.Fatalf("probe calls = %d, want 7", len(*calls))
	}
	planHash := sha256.Sum256(payload)
	if bundle.Collector.ExecutionPlanSHA256 != hex.EncodeToString(planHash[:]) ||
		bundle.Collector.CapabilityManifestSHA256 != plan.Collector.CapabilityManifestSHA256 ||
		bundle.Collector.ArtifactSHA256 != plan.Collector.ArtifactSHA256 {
		t.Fatal("bundle hashes do not bind the accepted plan")
	}
	if bundle.MachineID != plan.MachineID || bundle.AssemblyID != plan.AssemblyID || bundle.CollectionRunID != plan.CollectionRunID {
		t.Fatal("bundle identity does not match the plan")
	}

	seen := map[string]bool{}
	for _, result := range append(append([]ObservationResult{}, bundle.Observations.Hardware...), bundle.Observations.SoftwareEnvironment...) {
		if result.State != "observed" || result.ValueText == "" || result.Source == "" || result.Confidence != "confirmed" || result.ObservedAt == "" {
			t.Fatalf("invalid observed result: %#v", result)
		}
		if seen[result.ObservationID] {
			t.Fatalf("duplicate observation id %q", result.ObservationID)
		}
		seen[result.ObservationID] = true
	}
	payloadJSON, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"serial_number", "hardware_uuid", "provisioning_udid", "hostname", "username", "network_addresses", "installed_applications", "secrets"} {
		if bytes.Contains(payloadJSON, []byte(forbidden)) {
			t.Fatalf("bundle contains prohibited field %q", forbidden)
		}
	}
}

func TestCollectProbeFailuresAreExplicitAndSanitized(t *testing.T) {
	plan := fixedPlan()
	payload := canonicalPlan(t, plan)
	options, _ := fixedOptions()
	baseRunner := options.RunProbe
	options.RunProbe = func(path string, args ...string) (string, error) {
		key := probeKey(path, args...)
		switch key {
		case probeKey("/usr/sbin/sysctl", "-n", "hw.model"):
			return "", errors.New("private raw command output")
		case probeKey("/usr/sbin/sysctl", "-n", "hw.memsize"):
			return "", ErrProbeUnavailable
		default:
			return baseRunner(path, args...)
		}
	}
	bundle, err := Collect(payload, options)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Complete || len(bundle.Diagnostics) != 2 {
		t.Fatalf("failure bundle = complete:%v diagnostics:%d", bundle.Complete, len(bundle.Diagnostics))
	}
	states := map[string]string{}
	for _, result := range bundle.Observations.Hardware {
		states[result.Name] = result.State
	}
	if states["hardware.model_identifier"] != "error" || states["hardware.memory_total_bytes"] != "unavailable" {
		t.Fatalf("unexpected failure states: %#v", states)
	}
	diagnostics, err := json.Marshal(bundle.Diagnostics)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(diagnostics, []byte("private raw command output")) {
		t.Fatal("raw probe error leaked into diagnostics")
	}
	for _, diagnostic := range bundle.Diagnostics {
		if !diagnostic.Sanitized || diagnostic.Code == "" || diagnostic.Message == "" {
			t.Fatalf("unsanitized diagnostic: %#v", diagnostic)
		}
	}
}

func TestInvalidPlansFailClosedBeforeAnyProbe(t *testing.T) {
	valid := fixedPlan()
	canonical := canonicalPlan(t, valid)
	unknownRoot := planMap(t, valid)
	unknownRoot["unexpected"] = true

	privateObservation := fixedPlan()
	privateObservation.RequestedObservations.Hardware[0].Name = "hardware.serial_number"

	layerMixing := fixedPlan()
	layerMixing.RequestedObservations.Hardware[0].Name = "software_environment.os_name"
	layerMixing.RequestedObservations.Hardware[0].CapabilityID = "software_environment.os_version"

	duplicateID := fixedPlan()
	duplicateID.RequestedObservations.SoftwareEnvironment[0].ObservationID = duplicateID.RequestedObservations.Hardware[0].ObservationID

	missingObservation := fixedPlan()
	missingObservation.RequestedObservations.Hardware = missingObservation.RequestedObservations.Hardware[:3]

	wrongArtifact := fixedPlan()
	wrongArtifact.Collector.ArtifactSHA256 = strings.Repeat("c", 64)

	wrongIdentifier := fixedPlan()
	wrongIdentifier.MachineID = "A-synthetic1"

	noncanonical, err := json.MarshalIndent(valid, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	noncanonical = append(noncanonical, '\n')

	tests := []struct {
		name    string
		payload []byte
	}{
		{"noncanonical", noncanonical},
		{"trailing-json", append(append([]byte{}, canonical...), []byte("{}")...)},
		{"unknown-root", canonicalMap(t, unknownRoot)},
		{"private-observation", canonicalPlan(t, privateObservation)},
		{"layer-mixing", canonicalPlan(t, layerMixing)},
		{"duplicate-id", canonicalPlan(t, duplicateID)},
		{"missing-observation", canonicalPlan(t, missingObservation)},
		{"wrong-artifact", canonicalPlan(t, wrongArtifact)},
		{"wrong-identifier-prefix", canonicalPlan(t, wrongIdentifier)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			options, calls := fixedOptions()
			if _, err := Collect(test.payload, options); !errors.Is(err, ErrInvalidPlan) {
				t.Fatalf("error = %v, want ErrInvalidPlan", err)
			}
			if len(*calls) != 0 {
				t.Fatalf("invalid plan ran %d probes", len(*calls))
			}
		})
	}
}

func TestReadPlanRejectsOversizeInput(t *testing.T) {
	if _, err := readPlan(bytes.NewReader(make([]byte, MaxPlanBytes+1))); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("error = %v, want ErrInvalidPlan", err)
	}
}

func fixedPlan() Plan {
	return Plan{
		SchemaVersion:   1,
		RecordType:      "collector_run_plan",
		MachineID:       "M-synthetic1",
		AssemblyID:      "A-synthetic1",
		CollectionRunID: "RUN-synthetic1",
		Collector: CollectorRef{
			Name:                     "homelab-collector",
			Version:                  "0.2.0-poc.1",
			ArtifactSHA256:           strings.Repeat("a", 64),
			CapabilityManifestSHA256: strings.Repeat("b", 64),
			Mode:                     "read_only",
		},
		Target: Target{OSFamily: "macos", Architecture: "arm64", ExecutionEnvironment: "native"},
		RequestedObservations: RequestedObservations{
			Hardware: []ObservationRequest{
				{ObservationID: "O-hwmodel1", Name: "hardware.model_identifier", CapabilityID: "hardware.sysctl"},
				{ObservationID: "O-hwcpu01", Name: "hardware.cpu_model", CapabilityID: "hardware.sysctl"},
				{ObservationID: "O-hwcores", Name: "hardware.cpu_logical_count", CapabilityID: "hardware.sysctl"},
				{ObservationID: "O-hwmem01", Name: "hardware.memory_total_bytes", CapabilityID: "hardware.sysctl"},
			},
			SoftwareEnvironment: []ObservationRequest{
				{ObservationID: "O-swosname", Name: "software_environment.os_name", CapabilityID: "software_environment.os_version"},
				{ObservationID: "O-swosvers", Name: "software_environment.os_version", CapabilityID: "software_environment.os_version"},
				{ObservationID: "O-swbuild1", Name: "software_environment.os_build", CapabilityID: "software_environment.os_version"},
				{ObservationID: "O-swarch01", Name: "software_environment.architecture", CapabilityID: "software_environment.runtime_architecture"},
			},
		},
		Output: Output{Format: "json", Destination: "stdout", Diagnostics: "sanitized_stderr"},
		Privacy: Privacy{
			Classification:         "private",
			GitPersistence:         false,
			NetworkTransmission:    false,
			ProhibitedObservations: append([]string{}, prohibitedObservations...),
		},
	}
}

func fixedOptions() (Options, *[]string) {
	calls := []string{}
	responses := map[string]string{
		probeKey("/usr/sbin/sysctl", "-n", "hw.model"):                 "SyntheticModel1,1\n",
		probeKey("/usr/sbin/sysctl", "-n", "machdep.cpu.brand_string"): "Synthetic CPU\n",
		probeKey("/usr/sbin/sysctl", "-n", "hw.logicalcpu"):            "16\n",
		probeKey("/usr/sbin/sysctl", "-n", "hw.memsize"):               "68719476736\n",
		probeKey("/usr/bin/sw_vers", "-productName"):                   "SyntheticOS\n",
		probeKey("/usr/bin/sw_vers", "-productVersion"):                "99.1\n",
		probeKey("/usr/bin/sw_vers", "-buildVersion"):                  "SYNTH1\n",
	}
	times := []time.Time{
		time.Date(2026, 7, 26, 18, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 26, 18, 0, 1, 0, time.UTC),
	}
	timeIndex := 0
	return Options{
		GOOS:           "darwin",
		GOARCH:         "arm64",
		ArtifactSHA256: strings.Repeat("a", 64),
		Now: func() time.Time {
			value := times[timeIndex]
			timeIndex++
			return value
		},
		RunProbe: func(path string, args ...string) (string, error) {
			key := probeKey(path, args...)
			calls = append(calls, key)
			value, ok := responses[key]
			if !ok {
				return "", errors.New("unexpected synthetic probe")
			}
			return value, nil
		},
	}, &calls
}

func canonicalPlan(t *testing.T, plan Plan) []byte {
	t.Helper()
	return canonicalMap(t, planMap(t, plan))
}

func planMap(t *testing.T, plan Plan) map[string]any {
	t.Helper()
	payload, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func canonicalMap(t *testing.T, document map[string]any) []byte {
	t.Helper()
	payload, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return append(payload, '\n')
}

func probeKey(path string, args ...string) string {
	return path + "\x00" + strings.Join(args, "\x00")
}
