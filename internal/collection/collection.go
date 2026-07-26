package collection

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"personalos.local/homelab-collector/internal/manifest"
)

const (
	MaxPlanBytes           = 64 * 1024
	RunPlanContractVersion = 1
	RunPlanContractSHA256  = "fdfc0f88b1f2a18a0f637d472903a778cebb7a6d8b77d4c4ad19784d1745537e"
	BundleContractVersion  = 3
	BundleContractSHA256   = "a284232fbf70fc53d59177ed5ed6ddaffd5ff57fb9ea6f51b65349ec33dd0acd"
)

var (
	ErrInvalidPlan       = errors.New("invalid collector run plan")
	ErrProbeUnavailable  = errors.New("probe unavailable")
	machineIDPattern     = regexp.MustCompile(`^M-[a-z0-9][a-z0-9-]{5,63}$`)
	assemblyIDPattern    = regexp.MustCompile(`^A-[a-z0-9][a-z0-9-]{5,63}$`)
	runIDPattern         = regexp.MustCompile(`^RUN-[a-z0-9][a-z0-9-]{5,63}$`)
	observationIDPattern = regexp.MustCompile(`^O-[a-z0-9][a-z0-9-]{5,63}$`)
	sha256Pattern        = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type CollectorRef struct {
	Name                     string `json:"name"`
	Version                  string `json:"version"`
	ArtifactSHA256           string `json:"artifact_sha256"`
	CapabilityManifestSHA256 string `json:"capability_manifest_sha256"`
	Mode                     string `json:"mode"`
}

type Target struct {
	OSFamily             string `json:"os_family"`
	Architecture         string `json:"architecture"`
	ExecutionEnvironment string `json:"execution_environment"`
}

type ObservationRequest struct {
	ObservationID string `json:"observation_id"`
	Name          string `json:"name"`
	CapabilityID  string `json:"capability_id"`
}

type RequestedObservations struct {
	Hardware            []ObservationRequest `json:"hardware"`
	SoftwareEnvironment []ObservationRequest `json:"software_environment"`
}

type Output struct {
	Format      string `json:"format"`
	Destination string `json:"destination"`
	Diagnostics string `json:"diagnostics"`
}

type Privacy struct {
	Classification         string   `json:"classification"`
	GitPersistence         bool     `json:"git_persistence"`
	NetworkTransmission    bool     `json:"network_transmission"`
	ProhibitedObservations []string `json:"prohibited_observations"`
}

type Plan struct {
	SchemaVersion         int                   `json:"schema_version"`
	RecordType            string                `json:"record_type"`
	MachineID             string                `json:"machine_id"`
	AssemblyID            string                `json:"assembly_id"`
	CollectionRunID       string                `json:"collection_run_id"`
	Collector             CollectorRef          `json:"collector"`
	Target                Target                `json:"target"`
	RequestedObservations RequestedObservations `json:"requested_observations"`
	Output                Output                `json:"output"`
	Privacy               Privacy               `json:"privacy"`
}

type BundleCollector struct {
	Name                     string `json:"name"`
	Version                  string `json:"version"`
	ArtifactSHA256           string `json:"artifact_sha256"`
	CapabilityManifestSHA256 string `json:"capability_manifest_sha256"`
	ExecutionPlanSHA256      string `json:"execution_plan_sha256"`
	Mode                     string `json:"mode"`
}

type ObservationResult struct {
	ObservationID string `json:"observation_id"`
	Name          string `json:"name"`
	CapabilityID  string `json:"capability_id"`
	State         string `json:"state"`
	ValueText     string `json:"value_text,omitempty"`
	Unit          string `json:"unit,omitempty"`
	Source        string `json:"source,omitempty"`
	Confidence    string `json:"confidence,omitempty"`
	ObservedAt    string `json:"observed_at,omitempty"`
	ReasonCode    string `json:"reason_code,omitempty"`
}

type BundleObservations struct {
	Hardware            []ObservationResult `json:"hardware"`
	SoftwareEnvironment []ObservationResult `json:"software_environment"`
}

type Diagnostic struct {
	Severity  string `json:"severity"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Sanitized bool   `json:"sanitized"`
}

type Bundle struct {
	SchemaVersion   int                `json:"schema_version"`
	RecordType      string             `json:"record_type"`
	MachineID       string             `json:"machine_id"`
	AssemblyID      string             `json:"assembly_id"`
	CollectionRunID string             `json:"collection_run_id"`
	Collector       BundleCollector    `json:"collector"`
	StartedAt       string             `json:"started_at"`
	EndedAt         string             `json:"ended_at"`
	Observations    BundleObservations `json:"observations"`
	Diagnostics     []Diagnostic       `json:"diagnostics"`
	Complete        bool               `json:"complete"`
}

type Options struct {
	GOOS           string
	GOARCH         string
	ArtifactSHA256 string
	Now            func() time.Time
	RunProbe       func(path string, args ...string) (string, error)
}

type probeSpec struct {
	CapabilityID string
	Path         string
	Args         []string
	Source       string
	Unit         string
	RuntimeValue func(Options) string
}

var hardwareProbes = map[string]probeSpec{
	"hardware.model_identifier": {
		CapabilityID: "hardware.sysctl",
		Path:         "/usr/sbin/sysctl",
		Args:         []string{"-n", "hw.model"},
		Source:       "sysctl hw.model",
	},
	"hardware.cpu_model": {
		CapabilityID: "hardware.sysctl",
		Path:         "/usr/sbin/sysctl",
		Args:         []string{"-n", "machdep.cpu.brand_string"},
		Source:       "sysctl machdep.cpu.brand_string",
	},
	"hardware.cpu_logical_count": {
		CapabilityID: "hardware.sysctl",
		Path:         "/usr/sbin/sysctl",
		Args:         []string{"-n", "hw.logicalcpu"},
		Source:       "sysctl hw.logicalcpu",
		Unit:         "count",
	},
	"hardware.memory_total_bytes": {
		CapabilityID: "hardware.sysctl",
		Path:         "/usr/sbin/sysctl",
		Args:         []string{"-n", "hw.memsize"},
		Source:       "sysctl hw.memsize",
		Unit:         "bytes",
	},
}

var softwareEnvironmentProbes = map[string]probeSpec{
	"software_environment.os_name": {
		CapabilityID: "software_environment.os_version",
		Path:         "/usr/bin/sw_vers",
		Args:         []string{"-productName"},
		Source:       "sw_vers -productName",
	},
	"software_environment.os_version": {
		CapabilityID: "software_environment.os_version",
		Path:         "/usr/bin/sw_vers",
		Args:         []string{"-productVersion"},
		Source:       "sw_vers -productVersion",
	},
	"software_environment.os_build": {
		CapabilityID: "software_environment.os_version",
		Path:         "/usr/bin/sw_vers",
		Args:         []string{"-buildVersion"},
		Source:       "sw_vers -buildVersion",
	},
	"software_environment.architecture": {
		CapabilityID: "software_environment.runtime_architecture",
		Source:       "collector runtime.GOARCH",
		RuntimeValue: func(options Options) string { return options.GOARCH },
	},
}

var prohibitedObservations = []string{
	"hardware.serial_number",
	"hardware.hardware_uuid",
	"hardware.provisioning_udid",
	"software_environment.hostname",
	"software_environment.username",
	"software_environment.network_addresses",
	"software_environment.installed_applications",
	"secrets",
}

func CollectCurrent(input io.Reader) (Bundle, error) {
	payload, err := readPlan(input)
	if err != nil {
		return Bundle{}, err
	}
	artifactSHA256, err := manifest.ExecutableSHA256()
	if err != nil {
		return Bundle{}, fmt.Errorf("hash collector artifact: %w", err)
	}
	return Collect(payload, Options{
		GOOS:           runtime.GOOS,
		GOARCH:         runtime.GOARCH,
		ArtifactSHA256: artifactSHA256,
		Now:            time.Now,
		RunProbe:       commandProbe,
	})
}

func Collect(payload []byte, options Options) (Bundle, error) {
	plan, err := parseAndValidatePlan(payload, options)
	if err != nil {
		return Bundle{}, err
	}
	if options.Now == nil || options.RunProbe == nil {
		return Bundle{}, errors.New("collector dependencies are incomplete")
	}
	started := options.Now().UTC().Format(time.RFC3339Nano)
	planHash := sha256.Sum256(payload)
	bundle := Bundle{
		SchemaVersion:   3,
		RecordType:      "collector_bundle",
		MachineID:       plan.MachineID,
		AssemblyID:      plan.AssemblyID,
		CollectionRunID: plan.CollectionRunID,
		Collector: BundleCollector{
			Name:                     manifest.CollectorName,
			Version:                  manifest.CollectorVersion,
			ArtifactSHA256:           options.ArtifactSHA256,
			CapabilityManifestSHA256: plan.Collector.CapabilityManifestSHA256,
			ExecutionPlanSHA256:      hex.EncodeToString(planHash[:]),
			Mode:                     "read_only",
		},
		StartedAt: started,
		Observations: BundleObservations{
			Hardware:            make([]ObservationResult, 0, len(plan.RequestedObservations.Hardware)),
			SoftwareEnvironment: make([]ObservationResult, 0, len(plan.RequestedObservations.SoftwareEnvironment)),
		},
		Diagnostics: []Diagnostic{},
		Complete:    true,
	}

	for _, request := range plan.RequestedObservations.Hardware {
		result, diagnostic := observe(request, hardwareProbes[request.Name], started, options)
		bundle.Observations.Hardware = append(bundle.Observations.Hardware, result)
		if diagnostic != nil {
			bundle.Diagnostics = append(bundle.Diagnostics, *diagnostic)
			bundle.Complete = false
		}
	}
	for _, request := range plan.RequestedObservations.SoftwareEnvironment {
		result, diagnostic := observe(request, softwareEnvironmentProbes[request.Name], started, options)
		bundle.Observations.SoftwareEnvironment = append(bundle.Observations.SoftwareEnvironment, result)
		if diagnostic != nil {
			bundle.Diagnostics = append(bundle.Diagnostics, *diagnostic)
			bundle.Complete = false
		}
	}
	bundle.EndedAt = options.Now().UTC().Format(time.RFC3339Nano)
	return bundle, nil
}

func readPlan(input io.Reader) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(input, MaxPlanBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: input read failed", ErrInvalidPlan)
	}
	if len(payload) == 0 || len(payload) > MaxPlanBytes {
		return nil, fmt.Errorf("%w: input size", ErrInvalidPlan)
	}
	return payload, nil
}

func parseAndValidatePlan(payload []byte, options Options) (Plan, error) {
	genericDecoder := json.NewDecoder(bytes.NewReader(payload))
	genericDecoder.UseNumber()
	var generic any
	if err := genericDecoder.Decode(&generic); err != nil {
		return Plan{}, fmt.Errorf("%w: malformed JSON", ErrInvalidPlan)
	}
	if err := requireEOF(genericDecoder); err != nil {
		return Plan{}, err
	}
	canonical, err := json.Marshal(generic)
	if err != nil {
		return Plan{}, fmt.Errorf("%w: canonicalization", ErrInvalidPlan)
	}
	canonical = append(canonical, '\n')
	if !bytes.Equal(payload, canonical) {
		return Plan{}, fmt.Errorf("%w: noncanonical bytes", ErrInvalidPlan)
	}

	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var plan Plan
	if err := decoder.Decode(&plan); err != nil {
		return Plan{}, fmt.Errorf("%w: unexpected shape", ErrInvalidPlan)
	}
	if err := requireEOF(decoder); err != nil {
		return Plan{}, err
	}
	if err := validatePlan(plan, options); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

func requireEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%w: trailing input", ErrInvalidPlan)
	}
	return nil
}

func validatePlan(plan Plan, options Options) error {
	invalid := func(reason string) error { return fmt.Errorf("%w: %s", ErrInvalidPlan, reason) }
	if plan.SchemaVersion != 1 || plan.RecordType != "collector_run_plan" {
		return invalid("root contract")
	}
	if !machineIDPattern.MatchString(plan.MachineID) || !assemblyIDPattern.MatchString(plan.AssemblyID) ||
		!runIDPattern.MatchString(plan.CollectionRunID) {
		return invalid("identifier")
	}
	if plan.Collector.Name != manifest.CollectorName || plan.Collector.Version != manifest.CollectorVersion ||
		plan.Collector.ArtifactSHA256 != options.ArtifactSHA256 || plan.Collector.Mode != "read_only" ||
		!sha256Pattern.MatchString(plan.Collector.CapabilityManifestSHA256) {
		return invalid("collector binding")
	}
	if options.GOOS != "darwin" || options.GOARCH != "arm64" || plan.Target.OSFamily != "macos" ||
		plan.Target.Architecture != "arm64" || plan.Target.ExecutionEnvironment != "native" {
		return invalid("target")
	}
	if plan.Output.Format != "json" || plan.Output.Destination != "stdout" || plan.Output.Diagnostics != "sanitized_stderr" {
		return invalid("output")
	}
	if plan.Privacy.Classification != "private" || plan.Privacy.GitPersistence || plan.Privacy.NetworkTransmission ||
		!equalStrings(plan.Privacy.ProhibitedObservations, prohibitedObservations) {
		return invalid("privacy")
	}
	if err := validateRequests(plan.RequestedObservations); err != nil {
		return err
	}
	return nil
}

func validateRequests(requested RequestedObservations) error {
	if len(requested.Hardware) != len(hardwareProbes) || len(requested.SoftwareEnvironment) != len(softwareEnvironmentProbes) {
		return fmt.Errorf("%w: observation count", ErrInvalidPlan)
	}
	identifiers := map[string]bool{}
	if err := validateLayer(requested.Hardware, hardwareProbes, identifiers); err != nil {
		return err
	}
	if err := validateLayer(requested.SoftwareEnvironment, softwareEnvironmentProbes, identifiers); err != nil {
		return err
	}
	return nil
}

func validateLayer(requests []ObservationRequest, allowed map[string]probeSpec, identifiers map[string]bool) error {
	seen := map[string]bool{}
	for _, request := range requests {
		spec, ok := allowed[request.Name]
		if !ok || request.CapabilityID != spec.CapabilityID || !observationIDPattern.MatchString(request.ObservationID) ||
			seen[request.Name] || identifiers[request.ObservationID] {
			return fmt.Errorf("%w: observation request", ErrInvalidPlan)
		}
		seen[request.Name] = true
		identifiers[request.ObservationID] = true
	}
	return nil
}

func observe(request ObservationRequest, spec probeSpec, observedAt string, options Options) (ObservationResult, *Diagnostic) {
	value := ""
	var err error
	if spec.RuntimeValue != nil {
		value = spec.RuntimeValue(options)
	} else {
		value, err = options.RunProbe(spec.Path, spec.Args...)
	}
	if err != nil {
		state := "error"
		code := "PROBE_FAILED"
		message := "One requested observation failed."
		if errors.Is(err, ErrProbeUnavailable) {
			state = "unavailable"
			code = "PROBE_UNAVAILABLE"
			message = "One requested observation was unavailable."
		}
		return ObservationResult{
			ObservationID: request.ObservationID,
			Name:          request.Name,
			CapabilityID:  request.CapabilityID,
			State:         state,
			ReasonCode:    code,
		}, &Diagnostic{Severity: "warning", Code: code, Message: message, Sanitized: true}
	}
	value = strings.TrimSpace(value)
	if value == "" {
		const code = "EMPTY_PROBE_OUTPUT"
		return ObservationResult{
			ObservationID: request.ObservationID,
			Name:          request.Name,
			CapabilityID:  request.CapabilityID,
			State:         "error",
			ReasonCode:    code,
		}, &Diagnostic{Severity: "warning", Code: code, Message: "One requested observation returned no value.", Sanitized: true}
	}
	return ObservationResult{
		ObservationID: request.ObservationID,
		Name:          request.Name,
		CapabilityID:  request.CapabilityID,
		State:         "observed",
		ValueText:     value,
		Unit:          spec.Unit,
		Source:        spec.Source,
		Confidence:    "confirmed",
		ObservedAt:    observedAt,
	}, nil
}

func commandProbe(path string, args ...string) (string, error) {
	output, err := exec.Command(path, args...).Output()
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return "", ErrProbeUnavailable
	}
	if err != nil {
		return "", err
	}
	return string(output), nil
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
