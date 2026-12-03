package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// semver is one parsed release version, such as v1.2.3-rc.1.
//
// It is written by hand rather than taken from golang.org/x/mod/semver.
// That package is lenient on purpose — it accepts shorthands like "v1" and
// "v1.2" and build metadata, because it must read every version found in the
// wild. A release tool wants the opposite: accept only the one strict form a
// new tag should have. Writing the parser here also keeps a tooling-only
// dependency out of the library's go.mod, which every consumer would inherit.
type semver struct {
	tag                 string   // the original string, for messages
	major, minor, patch uint64   // the three numeric parts
	pre                 []string // prerelease identifiers: "rc.1" → ["rc", "1"]; nil for a release
}

// tagPattern is the semver.org grammar, minus build metadata, with a leading
// "v" because Go module versions require it.
//
//	(0|[1-9]\d*)  a number with no leading zero: 0, 7 and 10, but not 07
//	(?:-(...))?   an optional prerelease: dot-separated identifiers, each
//	              either a number with no leading zero or a run of
//	              [0-9A-Za-z-] that contains at least one non-digit
//
// regexp.MustCompile panics on a bad pattern instead of returning an error.
// That is the right choice for a constant pattern at package level: a typo
// fails the first time the program starts, never later.
var tagPattern = regexp.MustCompile(
	`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(?:-((?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*))?$`)

// parseTag parses a release tag, or explains why it is not one.
func parseTag(tag string) (semver, error) {
	m := tagPattern.FindStringSubmatch(tag)
	if m == nil {
		return semver{}, fmt.Errorf("%q is not a release tag; want vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-PRERELEASE (no build metadata)", tag)
	}
	v := semver{tag: tag}
	// m[0] is the whole match; m[1..3] are the numbers; m[4] the prerelease.
	// The pattern has already checked these are digits, so the only possible
	// error left is a number too large for uint64.
	for i, dst := range []*uint64{&v.major, &v.minor, &v.patch} {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return semver{}, fmt.Errorf("%q: version number %s is too large", tag, m[i+1])
		}
		*dst = n
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, nil
}

// compare returns -1, 0 or +1 as a is below, equal to or above b, using
// semver.org precedence rules (section 11).
func compare(a, b semver) int {
	for _, p := range [][2]uint64{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if c := cmpUint(p[0], p[1]); c != 0 {
			return c
		}
	}
	// Same numbers. A release is above any of its prereleases:
	// v1.0.0-rc.1 < v1.0.0.
	switch {
	case a.pre == nil && b.pre == nil:
		return 0
	case a.pre == nil:
		return 1
	case b.pre == nil:
		return -1
	}
	// Both are prereleases: compare identifier by identifier.
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		if c := cmpIdent(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
	// One list is a prefix of the other: the longer one is higher,
	// so v1.0.0-rc < v1.0.0-rc.1.
	return cmpUint(uint64(len(a.pre)), uint64(len(b.pre)))
}

// cmpIdent compares two prerelease identifiers. Numeric ones compare as
// numbers (so "2" < "10"), text compares byte by byte, and any number is
// below any text.
func cmpIdent(a, b string) int {
	an, aErr := strconv.ParseUint(a, 10, 64)
	bn, bErr := strconv.ParseUint(b, 10, 64)
	switch {
	case aErr == nil && bErr == nil:
		return cmpUint(an, bn)
	case aErr == nil:
		return -1
	case bErr == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func cmpUint(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
