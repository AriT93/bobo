package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	statementType  = "https://in-toto.io/Statement/v1"
	provenanceType = "https://slsa.dev/provenance/v1"
	buildType      = "https://git.turetzky.org/bobo/bobo/src/branch/main/docs/release.md#build-type-v1"
	workflowPath   = ".forgejo/workflows/release.yml"
)

type resource struct {
	Name   string            `json:"name,omitempty"`
	URI    string            `json:"uri,omitempty"`
	Digest map[string]string `json:"digest"`
}

type statement struct {
	Type          string     `json:"_type"`
	Subject       []resource `json:"subject"`
	PredicateType string     `json:"predicateType"`
	Predicate     struct {
		BuildDefinition struct {
			BuildType          string `json:"buildType"`
			ExternalParameters struct {
				Workflow struct {
					Ref        string `json:"ref"`
					Repository string `json:"repository"`
					Path       string `json:"path"`
				} `json:"workflow"`
			} `json:"externalParameters"`
			InternalParameters   buildParameters `json:"internalParameters"`
			ResolvedDependencies []resource      `json:"resolvedDependencies"`
		} `json:"buildDefinition"`
		RunDetails struct {
			Builder struct {
				ID string `json:"id"`
			} `json:"builder"`
			Metadata struct {
				InvocationID string    `json:"invocationId"`
				StartedOn    time.Time `json:"startedOn"`
				FinishedOn   time.Time `json:"finishedOn"`
			} `json:"metadata"`
		} `json:"runDetails"`
	} `json:"predicate"`
}

type buildParameters struct {
	GoVersion  string `json:"goVersion"`
	GOFLAGS    string `json:"GOFLAGS"`
	LDFlags    string `json:"ldflags"`
	CGOEnabled string `json:"CGO_ENABLED"`
}

type build struct {
	tag, commit, repo, builder, invocation string
	started, finished                      time.Time
	parameters                             buildParameters
}

func generate(dir, out string, b build) error {
	if b.tag == "" || !isCommit(b.commit) || b.repo == "" || b.builder == "" || b.invocation == "" ||
		b.parameters.GoVersion == "" || b.parameters.GOFLAGS == "" ||
		b.parameters.LDFlags == "" || b.parameters.CGOEnabled == "" ||
		b.started.IsZero() || b.finished.IsZero() || b.finished.Before(b.started) {
		return fmt.Errorf("release build metadata is missing or invalid")
	}
	subjects, err := releaseAssets(dir, filepath.Base(out), false)
	if err != nil {
		return err
	}
	if len(subjects) == 0 {
		return fmt.Errorf("no release assets in %s", dir)
	}

	s := statement{Type: statementType, PredicateType: provenanceType, Subject: subjects}
	def := &s.Predicate.BuildDefinition
	def.BuildType = buildType
	def.ExternalParameters.Workflow.Ref = b.tag
	def.ExternalParameters.Workflow.Repository = b.repo
	def.ExternalParameters.Workflow.Path = workflowPath
	def.InternalParameters = b.parameters
	def.ResolvedDependencies = []resource{{
		URI:    "git+" + b.repo + "@refs/tags/" + b.tag,
		Digest: map[string]string{"gitCommit": b.commit},
	}}
	run := &s.Predicate.RunDetails
	run.Builder.ID = b.builder
	run.Metadata.InvocationID = b.invocation
	run.Metadata.StartedOn = b.started.UTC()
	run.Metadata.FinishedOn = b.finished.UTC()

	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0644)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "provenance:", err)
		os.Exit(1)
	}
}

func run() error {
	var b build
	dir := flag.String("dir", "", "directory of release assets")
	out := flag.String("out", "", "path to the provenance file to write or verify")
	check := flag.Bool("verify", false, "verify subjects and SHA256SUMS against all release assets")
	flag.StringVar(&b.tag, "tag", "", "source tag")
	flag.StringVar(&b.commit, "commit", "", "source commit hash")
	flag.StringVar(&b.repo, "repo", "", "source repository URL")
	flag.StringVar(&b.builder, "builder", "", "builder ID")
	flag.StringVar(&b.invocation, "invocation", "", "workflow run URL")
	flag.StringVar(&b.parameters.GoVersion, "go-version", "", "Go toolchain version")
	flag.StringVar(&b.parameters.GOFLAGS, "goflags", "", "Go build flags")
	flag.StringVar(&b.parameters.LDFlags, "ldflags", "", "Go linker flags")
	flag.StringVar(&b.parameters.CGOEnabled, "cgo-enabled", "", "CGO_ENABLED used to build binaries")
	start := flag.String("started", "", "build start time (RFC3339)")
	finish := flag.String("finished", "", "build finish time (RFC3339)")
	flag.Parse()
	if flag.NArg() != 0 || *dir == "" || !strings.HasSuffix(*out, ".intoto.jsonl") {
		return fmt.Errorf("provide -dir and -out (a path ending in .intoto.jsonl)")
	}
	if *check {
		commit, err := verify(*dir, *out)
		if err != nil {
			return err
		}
		fmt.Printf("Source commit: %s\n", commit)
		return nil
	}
	var err error
	b.started, err = time.Parse(time.RFC3339, *start)
	if err != nil {
		return fmt.Errorf("-started: %w", err)
	}
	b.finished, err = time.Parse(time.RFC3339, *finish)
	if err != nil {
		return fmt.Errorf("-finished: %w", err)
	}
	return generate(*dir, *out, b)
}
