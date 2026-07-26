package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"personalos.local/homelab-collector/internal/manifest"
)

func TestDoctorEmitsOnlyOneManifestToStdout(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"doctor", "--format", "json"}, &stdout, &stderr); code != exitOK {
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
		if code := run([]string{"doctor", "--format", "json"}, &stdout, &stderr); code != exitOK {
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
	if code := run([]string{"doctor"}, &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
	if stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatal("invalid invocation must keep stdout empty and explain usage on stderr")
	}
}

func TestVersion(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"version"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if got, want := stdout.String(), "homelab-collector 0.1.0-poc.1\n"; got != want {
		t.Fatalf("version = %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}
