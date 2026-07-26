package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"

	"personalos.local/homelab-collector/internal/collection"
	"personalos.local/homelab-collector/internal/manifest"
)

func TestDoctorEmitsOnlyOneManifestToStdout(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"doctor", "--format", "json"}, bytes.NewReader(nil), &stdout, &stderr); code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
	decoder := json.NewDecoder(&stdout)
	var document manifest.Manifest
	if err := decoder.Decode(&document); err != nil {
		t.Fatal(err)
	}
	if document.RecordType != "collector_capability_manifest" || !document.Complete {
		t.Fatal("doctor returned an incomplete or wrong record")
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		t.Fatal("doctor emitted more than one JSON value")
	}
}

func TestDoctorIsStableExceptGeneratedAt(t *testing.T) {
	read := func() manifest.Manifest {
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		if code := run([]string{"doctor", "--format", "json"}, bytes.NewReader(nil), &stdout, &stderr); code != exitOK {
			t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
		}
		var document manifest.Manifest
		if err := json.Unmarshal(stdout.Bytes(), &document); err != nil {
			t.Fatal(err)
		}
		document.GeneratedAt = ""
		return document
	}
	if first, second := read(), read(); !reflect.DeepEqual(first, second) {
		t.Fatal("doctor output changed outside generated_at")
	}
}

func TestInvalidInvocationIsFailClosed(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"doctor"}, bytes.NewReader(nil), &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
	if stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatal("invalid invocation must keep stdout empty and explain usage on stderr")
	}
}

func TestVersion(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"version"}, bytes.NewReader(nil), &stdout, &stderr); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if got, want := stdout.String(), "homelab-collector 0.2.0-poc.1\n"; got != want {
		t.Fatalf("version = %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}

func TestCollectEmitsOnlySyntheticBundle(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	deps := dependencies{
		collect: func(io.Reader) (collection.Bundle, error) {
			return collection.Bundle{SchemaVersion: 3, RecordType: "collector_bundle", Complete: true}, nil
		},
	}
	if code := runWithDependencies(
		[]string{"collect", "--plan", "-"},
		bytes.NewBufferString("synthetic-plan"),
		&stdout,
		&stderr,
		deps,
	); code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
	decoder := json.NewDecoder(&stdout)
	var bundle collection.Bundle
	if err := decoder.Decode(&bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.RecordType != "collector_bundle" || bundle.SchemaVersion != 3 {
		t.Fatal("collect returned the wrong synthetic bundle")
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		t.Fatal("collect emitted more than one JSON value")
	}
}

func TestCollectPlanFailureIsSanitized(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	deps := dependencies{
		collect: func(io.Reader) (collection.Bundle, error) {
			return collection.Bundle{}, fmt.Errorf("%w: raw-value-must-not-leak", collection.ErrInvalidPlan)
		},
	}
	if code := runWithDependencies(
		[]string{"collect", "--plan", "-"},
		bytes.NewReader(nil),
		&stdout,
		&stderr,
		deps,
	); code != exitData {
		t.Fatalf("exit = %d, want %d", code, exitData)
	}
	if stdout.Len() != 0 || stderr.String() != "COLLECT_PLAN_INVALID\n" {
		t.Fatalf("unsanitized collect failure: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

type shortWriter struct{}

func (shortWriter) Write(payload []byte) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}
	return len(payload) - 1, nil
}

func TestWriteJSONRejectsShortWrite(t *testing.T) {
	err := writeJSON(shortWriter{}, collection.Bundle{
		SchemaVersion: 3,
		RecordType:    "collector_bundle",
		Complete:      true,
	})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("error = %v, want io.ErrShortWrite", err)
	}
}
