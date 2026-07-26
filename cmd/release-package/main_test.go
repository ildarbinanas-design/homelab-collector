package main

import (
	"bytes"
	"testing"
)

func TestMissingRequiredArgumentsFailClosed(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
	if stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatal("invalid invocation must keep stdout empty and explain usage")
	}
}

func TestUnexpectedArgumentFailsClosed(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	args := []string{"--source-commit", "0123456789abcdef0123456789abcdef01234567", "--output-dir", "out", "extra"}
	if code := run(args, &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
	if stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatal("unexpected argument must fail closed")
	}
}
