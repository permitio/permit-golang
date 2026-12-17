package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// versionFile is the file of the module's root that holds its constant Version.
const versionFile = "version.go"

// versionLine is the line of versionFile that declares the constant Version.
var versionLine = regexp.MustCompile(`(?m)^const Version = "([^"\n]*)"$`)

// versionIn returns the value of the constant Version of the module at dir, or "" when
// versionFile or its line is missing.
func versionIn(dir string) (string, error) {
	content, err := os.ReadFile(filepath.Join(dir, versionFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if match := versionLine.FindSubmatch(content); match != nil {
		return string(match[1]), nil
	}
	return "", nil
}

// setVersion gives the constant Version of the module at dir the value version. Each release
// changes that value, which apidiff and gorelease report as an incompatible change, so a
// comparison gives both sides the same one. It changes nothing when version is "", or when
// versionFile or its line is missing: the comparison then finds that the constant was removed or
// is another thing.
func setVersion(dir, version string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // Nothing is left to write.
	content, err := root.ReadFile(versionFile)
	if errors.Is(err, fs.ErrNotExist) || version == "" {
		return nil
	}
	if err != nil {
		return err
	}
	line := []byte(`const Version = "` + version + `"`)
	return root.WriteFile(versionFile, versionLine.ReplaceAllLiteral(content, line), 0o600)
}
