// Command check-sbom checks CycloneDX build metadata against go version -m -json
// output read from stdin.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/debug"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go version -m -json BINARY | check-sbom SBOM")
		os.Exit(2)
	}
	if err := check(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "check-sbom:", err)
		os.Exit(1)
	}
}

func check(file string) error {
	var info debug.BuildInfo
	if err := json.NewDecoder(os.Stdin).Decode(&info); err != nil {
		return fmt.Errorf("read binary build info: %w", err)
	}
	if info.Main.Version == "" || info.Main.Version == "(devel)" {
		return fmt.Errorf("binary has no embedded release module version")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var bom struct {
		Metadata struct {
			Component struct {
				Name, Version string
			}
			Properties []struct {
				Name, Value string
			}
		}
	}
	if err := json.Unmarshal(data, &bom); err != nil {
		return err
	}
	component := bom.Metadata.Component
	if component.Name != info.Main.Path || component.Version != info.Main.Version {
		return fmt.Errorf("%s: main component %s@%s differs from binary module %s@%s",
			file, component.Name, component.Version, info.Main.Path, info.Main.Version)
	}
	for _, p := range bom.Metadata.Properties {
		if p.Name == "cdx:gomod:build:env:GOVERSION" && p.Value == info.GoVersion && p.Value != "" {
			return nil
		}
	}
	return fmt.Errorf("%s: missing or incorrect Go toolchain version (want %s)", file, info.GoVersion)
}
