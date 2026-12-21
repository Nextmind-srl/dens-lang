package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestContextBudgetCLIFlags(t *testing.T) {
	binName := "dens_test_cli"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	s3Dir := filepath.Join("..", "..", "examples", "s3_server")

	cases := []struct {
		name              string
		extraArgs         []string
		wantStdoutSubstr  string
		wantStderrSubstrs []string
		banStderrSubstr   string
		wantEmptyStderr   bool
	}{
		{
			name:              "budget zero routes to quantized with warning",
			extraArgs:         []string{"--budget", "0"},
			wantStdoutSubstr:  "QUANTIZED CONTEXT",
			wantStderrSubstrs: []string{"is not positive"},
		},
		{
			name:              "budget negative routes to quantized with warning",
			extraArgs:         []string{"--budget=-5"},
			wantStdoutSubstr:  "QUANTIZED CONTEXT",
			wantStderrSubstrs: []string{"is not positive"},
		},
		{
			name:              "budget non-numeric routes to quantized with single warning",
			extraArgs:         []string{"--budget", "abc"},
			wantStdoutSubstr:  "QUANTIZED CONTEXT",
			wantStderrSubstrs: []string{"not a valid integer"},
			banStderrSubstr:   "is not positive",
		},
		{
			name:              "budget missing value routes to quantized with warning",
			extraArgs:         []string{"--budget"},
			wantStdoutSubstr:  "QUANTIZED CONTEXT",
			wantStderrSubstrs: []string{"requires an integer value"},
			banStderrSubstr:   "is not positive",
		},
		{
			name:             "valid budget uses quantized silently",
			extraArgs:        []string{"--budget", "1200"},
			wantStdoutSubstr: "QUANTIZED CONTEXT",
			wantEmptyStderr:  true,
		},
		{
			name:             "no budget or edit-sig preserves full surgical dump",
			extraArgs:        nil,
			wantStdoutSubstr: "DENS SURGICAL CONTEXT [FULL]",
			wantEmptyStderr:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"context", s3Dir, "cannedAcl"}, tc.extraArgs...)
			cmd := exec.Command(binPath, args...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("dens %v failed: %v\nstderr:\n%s", args, err, stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.wantStdoutSubstr) {
				t.Fatalf("stdout missing %q\ngot:\n%s", tc.wantStdoutSubstr, stdout.String())
			}
			errStr := stderr.String()
			if tc.wantEmptyStderr && strings.TrimSpace(errStr) != "" {
				t.Fatalf("expected empty stderr, got %q", errStr)
			}
			for _, sub := range tc.wantStderrSubstrs {
				if !strings.Contains(errStr, sub) {
					t.Fatalf("stderr missing %q, got %q", sub, errStr)
				}
			}
			if tc.banStderrSubstr != "" && strings.Contains(errStr, tc.banStderrSubstr) {
				t.Fatalf("stderr unexpectedly contained %q: %q", tc.banStderrSubstr, errStr)
			}
		})
	}
}
