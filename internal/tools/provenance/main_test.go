package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

func TestGenerate(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "bobo-1.2.3.intoto.jsonl")
	for _, name := range []string{"z.tar.gz", "a.cdx.json", "bobo-engine-1.2.3.pkg", checksums, checksums + ".sig", filepath.Base(out)} {
		writeFile(t, filepath.Join(dir, name), "abc")
	}
	b := testBuild()
	if err := generate(dir, out, b); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") || strings.Count(string(data), "\n") != 1 {
		t.Fatalf("expected one JSON line, got %s", data)
	}

	// Decode using the wire field names independently of the generator structs.
	var got struct {
		Type          string `json:"_type"`
		PredicateType string
		Subject       []struct {
			Name   string
			Digest map[string]string
		}
		Predicate struct {
			BuildDefinition struct {
				BuildType          string
				ExternalParameters struct {
					Workflow map[string]string
				}
				InternalParameters   map[string]string
				ResolvedDependencies []struct {
					URI    string
					Digest map[string]string
				}
			}
			RunDetails struct {
				Builder  map[string]string
				Metadata map[string]string
			}
		}
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "https://in-toto.io/Statement/v1" || got.PredicateType != "https://slsa.dev/provenance/v1" {
		t.Fatalf("unexpected statement: %s", data)
	}
	if len(got.Subject) != 3 || got.Subject[0].Name != "a.cdx.json" || got.Subject[1].Name != "bobo-engine-1.2.3.pkg" || got.Subject[2].Name != "z.tar.gz" {
		t.Fatalf("unexpected subject inventory or ordering: %+v", got.Subject)
	}
	for _, subject := range got.Subject {
		if subject.Digest["sha256"] != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
			t.Errorf("incorrect digest for %s: %v", subject.Name, subject.Digest)
		}
	}
	def := got.Predicate.BuildDefinition
	workflow := def.ExternalParameters.Workflow
	if def.BuildType != buildType || workflow["ref"] != b.tag || workflow["repository"] != b.repo ||
		workflow["path"] != ".forgejo/workflows/release.yml" ||
		def.InternalParameters["goVersion"] != b.parameters.GoVersion ||
		def.InternalParameters["GOFLAGS"] != b.parameters.GOFLAGS ||
		def.InternalParameters["ldflags"] != b.parameters.LDFlags ||
		def.InternalParameters["CGO_ENABLED"] != b.parameters.CGOEnabled ||
		len(def.ResolvedDependencies) != 1 || def.ResolvedDependencies[0].URI != "git+"+b.repo+"@refs/tags/"+b.tag ||
		def.ResolvedDependencies[0].Digest["gitCommit"] != b.commit {
		t.Fatalf("unexpected build definition: %+v", def)
	}
	run := got.Predicate.RunDetails
	if run.Builder["id"] != b.builder || run.Metadata["invocationId"] != b.invocation ||
		run.Metadata["startedOn"] != b.started.Format(time.RFC3339) ||
		run.Metadata["finishedOn"] != b.finished.Format(time.RFC3339) {
		t.Fatalf("unexpected run details: %+v", run)
	}
}

func TestVerify(t *testing.T) {
	for _, tc := range []struct {
		name, wantError string
		change          func(*testing.T, string, string)
	}{
		{name: "complete"},
		{name: "owner signature", change: func(t *testing.T, dir, _ string) {
			writeFile(t, filepath.Join(dir, checksums+".sig"), "verified by caller")
		}},
		{name: "missing subject", wantError: "provenance: missing", change: func(t *testing.T, dir, _ string) {
			writeFile(t, filepath.Join(dir, "extra.zip"), "extra")
			writeChecksums(t, dir, "bobo.tar.gz", "bobo.intoto.jsonl", "extra.zip")
		}},
		{name: "missing asset checksum", wantError: "incorrect checksum for \"bobo.tar.gz\"", change: func(t *testing.T, dir, _ string) {
			writeChecksums(t, dir, "bobo.intoto.jsonl")
		}},
		{name: "missing provenance checksum", wantError: "incorrect checksum for \"bobo.intoto.jsonl\"", change: func(t *testing.T, dir, _ string) {
			writeChecksums(t, dir, "bobo.tar.gz")
		}},
		{name: "tampered asset", wantError: "incorrect checksum", change: func(t *testing.T, dir, _ string) {
			writeFile(t, filepath.Join(dir, "bobo.tar.gz"), "tampered")
		}},
		{name: "tampered asset and checksum", wantError: "provenance: missing or incorrect sha256", change: func(t *testing.T, dir, _ string) {
			writeFile(t, filepath.Join(dir, "bobo.tar.gz"), "tampered")
			writeChecksums(t, dir, "bobo.tar.gz", "bobo.intoto.jsonl")
		}},
		{name: "removed asset", wantError: "outside its expected set", change: func(t *testing.T, dir, _ string) {
			if err := os.Remove(filepath.Join(dir, "bobo.tar.gz")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "duplicate checksum", wantError: "duplicate checksum", change: func(t *testing.T, dir, _ string) {
			writeChecksums(t, dir, "bobo.tar.gz", "bobo.tar.gz", "bobo.intoto.jsonl")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "bobo.intoto.jsonl")
			writeFile(t, filepath.Join(dir, "bobo.tar.gz"), "release")
			if err := generate(dir, out, testBuild()); err != nil {
				t.Fatal(err)
			}
			writeChecksums(t, dir, "bobo.tar.gz", "bobo.intoto.jsonl")
			if tc.change != nil {
				tc.change(t, dir, out)
			}
			commit, err := verify(dir, out)
			if tc.wantError == "" {
				if err != nil || commit != testCommit {
					t.Fatalf("verify: commit %q, error %v", commit, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("verify: error %v, want %q", err, tc.wantError)
			}
		})
	}
}

func testBuild() build {
	start := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	return build{
		tag: "v1.2.3", commit: testCommit,
		repo:       "https://git.turetzky.org/bobo/bobo",
		builder:    "https://git.turetzky.org/bobo/bobo/actions#linux-amd64",
		invocation: "https://git.turetzky.org/bobo/bobo/actions/runs/42",
		started:    start, finished: start.Add(time.Minute),
		parameters: buildParameters{"go1.26.12", "-trimpath", "-s -w -X main.version=1.2.3", "0"},
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

func writeChecksums(t *testing.T, dir string, assets ...string) {
	t.Helper()
	var out strings.Builder
	for _, name := range assets {
		digest, err := digestFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s  ./%s\n", digest, name)
	}
	writeFile(t, filepath.Join(dir, checksums), out.String())
}
