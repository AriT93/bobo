package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const checksums = "SHA256SUMS"

// ReadDir gives a flat inventory in filename order. The signature is added by
// the owner afterwards, so it never appears in either digest list.
func releaseAssets(dir, provenance string, includeProvenance bool) ([]resource, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var assets []resource
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || strings.ContainsAny(name, "\\\r\n") {
			return nil, fmt.Errorf("invalid release asset %q", name)
		}
		if name == checksums || name == checksums+".sig" || (name == provenance && !includeProvenance) {
			continue
		}
		digest, err := digestFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		assets = append(assets, resource{Name: name, Digest: map[string]string{"sha256": digest}})
	}
	return assets, nil
}

func digestFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func verify(dir, provenance string) (string, error) {
	// Always verify the provenance in the asset directory, including its digest.
	wantPath, err := filepath.Abs(filepath.Join(dir, filepath.Base(provenance)))
	if err != nil {
		return "", err
	}
	gotPath, err := filepath.Abs(provenance)
	if err != nil {
		return "", err
	}
	if gotPath != wantPath {
		return "", fmt.Errorf("provenance must be inside the release asset directory")
	}
	assets, err := releaseAssets(dir, filepath.Base(provenance), true)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(provenance)
	if err != nil {
		return "", err
	}
	var s statement
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("read provenance: %w", err)
	}
	if s.Type != statementType || s.PredicateType != provenanceType || s.Predicate.BuildDefinition.BuildType != buildType {
		return "", fmt.Errorf("unexpected provenance statement, predicate, or build type")
	}
	deps := s.Predicate.BuildDefinition.ResolvedDependencies
	if len(deps) != 1 || !isCommit(deps[0].Digest["gitCommit"]) {
		return "", fmt.Errorf("missing or invalid source commit in provenance")
	}

	subjects := make(map[string]string, len(s.Subject))
	for _, subject := range s.Subject {
		if _, exists := subjects[subject.Name]; exists {
			return "", fmt.Errorf("duplicate provenance subject %q", subject.Name)
		}
		subjects[subject.Name] = subject.Digest["sha256"]
	}
	sums, err := readChecksums(filepath.Join(dir, checksums))
	if err != nil {
		return "", err
	}
	for _, asset := range assets {
		name, digest := asset.Name, asset.Digest["sha256"]
		if sums[name] != digest {
			return "", fmt.Errorf("%s: missing or incorrect checksum for %q", checksums, name)
		}
		delete(sums, name)
		if name == filepath.Base(provenance) {
			continue
		}
		if subjects[name] != digest {
			return "", fmt.Errorf("provenance: missing or incorrect sha256 for %q", name)
		}
		delete(subjects, name)
	}
	if len(sums) != 0 || len(subjects) != 0 {
		return "", fmt.Errorf("checksum list or provenance names assets outside its expected set")
	}
	if len(s.Subject) == 0 {
		return "", fmt.Errorf("no subjects in provenance")
	}
	return deps[0].Digest["gitCommit"], nil
}

func readChecksums(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	sums := make(map[string]string)
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		line := lines.Text()
		if len(line) <= 66 || line[64:66] != "  " && line[64:66] != " *" {
			return nil, fmt.Errorf("invalid %s line %q", checksums, line)
		}
		name := strings.TrimPrefix(line[66:], "./")
		if _, exists := sums[name]; exists {
			return nil, fmt.Errorf("duplicate checksum for %q", name)
		}
		sums[name] = line[:64]
	}
	return sums, lines.Err()
}

func isCommit(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil && (len(s) == 40 || len(s) == 64)
}
