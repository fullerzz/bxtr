// Package revision checks portable repository declarations without invoking Git.
package revision

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	sourcePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)
	commitPattern   = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
	metadataPattern = regexp.MustCompile(`(?i)^\.git(?:[ .]*|~[0-9]+)$`)
)

func IsMetadata(name string) bool   { return metadataPattern.MatchString(name) }
func ValidCommit(value string) bool { return commitPattern.MatchString(value) }

func ValidSource(source string) bool {
	_, repo, _ := strings.Cut(source, "/")
	return sourcePattern.MatchString(source) && repo != "." && repo != ".." && !IsMetadata(repo)
}

func Kinds() [3]string { return [3]string{"tag", "branch", "commit"} }

// Validate checks the portable representation. Git checks full ref syntax on resolution.
func Validate(kind, value string) error {
	kinds := Kinds()
	if !slices.Contains(kinds[:], kind) {
		return fmt.Errorf("invalid revision kind %q", kind)
	}
	if kind == "commit" && !ValidCommit(value) {
		return fmt.Errorf("commit must be a full 40-digit hexadecimal Git commit")
	}
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%s must be a nonempty revision string", kind)
	}
	return nil
}
