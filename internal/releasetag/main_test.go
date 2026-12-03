package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseTag(t *testing.T) {
	tests := []struct {
		tag string
		ok  bool
	}{
		{"v0.1.3", true},
		{"v1.0.0", true},
		{"v10.20.30", true},
		{"v1.0.0-rc.1", true},
		{"v1.0.0-alpha", true},
		{"v1.0.0-0.3.7", true},
		{"v1.0.0-x-y.7z", true},

		{"0.1.3", false},                     // no v
		{"v1.2", false},                      // shorthand
		{"v1", false},                        // shorthand
		{"v01.2.3", false},                   // leading zero
		{"v1.2.3-01", false},                 // leading zero in a numeric identifier
		{"v1.2.3+build", false},              // build metadata
		{"v1.2.3-", false},                   // empty prerelease
		{"v1.2.3-rc..1", false},              // empty identifier
		{"v1.2.3-rc_1", false},               // bad character
		{"v1.2.3 ", false},                   // trailing space
		{"v99999999999999999999.0.0", false}, // overflows uint64
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			_, err := parseTag(tt.tag)
			if (err == nil) != tt.ok {
				t.Errorf("parseTag(%q) error = %v, want ok=%v", tt.tag, err, tt.ok)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	// Each row must be strictly below the next. This is the example ordering
	// from semver.org section 11, plus number and release cases.
	ordered := []string{
		"v0.1.2",
		"v0.1.10",
		"v0.2.0",
		"v1.0.0-alpha",
		"v1.0.0-alpha.1",
		"v1.0.0-alpha.beta",
		"v1.0.0-beta",
		"v1.0.0-beta.2",
		"v1.0.0-beta.11",
		"v1.0.0-rc.1",
		"v1.0.0",
		"v2.0.0",
	}
	for i := range ordered {
		for j := range ordered {
			a, b := mustParse(t, ordered[i]), mustParse(t, ordered[j])
			want := cmpUint(uint64(i), uint64(j))
			if got := compare(a, b); got != want {
				t.Errorf("compare(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
}

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		tag     string
		opts    options
		wantErr bool
	}{
		{"version only", []string{"v0.1.3"}, "v0.1.3", options{}, false},
		{"flag after", []string{"v0.1.3", "--dry-run"}, "v0.1.3", options{dryRun: true}, false},
		{"flag before", []string{"--yes", "v0.1.3"}, "v0.1.3", options{yes: true}, false},
		{"no version", []string{"--yes"}, "", options{}, true},
		{"two versions", []string{"v0.1.3", "v0.1.4"}, "", options{}, true},
		{"unknown flag", []string{"--force", "v0.1.3"}, "", options{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tag, opts, err := parseArgs(tt.args, &bytes.Buffer{})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && (tag != tt.tag || opts != tt.opts) {
				t.Errorf("got %q %+v, want %q %+v", tag, opts, tt.tag, tt.opts)
			}
		})
	}
}

// fakeRepo is a scripted stand-in for git and goreleaser. Each field is the
// answer to one question run asks; the zero value of each is a healthy repo.
// Tests change one field to break exactly one check.
type fakeRepo struct {
	branch       string // empty means "main"
	dirty        string // `git status --porcelain` output
	behind       bool   // HEAD differs from origin/main
	tags         string // `git tag --list` output
	goreleaserKO bool
	pushKO       bool

	calls []string // every command run, in order
}

func (f *fakeRepo) run(_ context.Context, name string, args ...string) (string, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, call)
	fail := errors.New("exit status 1")
	switch {
	case name == "goreleaser":
		if f.goreleaserKO {
			return "bad config", fail
		}
		return "", nil
	case strings.HasPrefix(call, "git symbolic-ref"):
		if f.branch == "" {
			return "main", nil
		}
		return f.branch, nil
	case strings.HasPrefix(call, "git status"):
		return f.dirty, nil
	case call == "git rev-parse HEAD":
		return "aaa", nil
	case call == "git rev-parse origin/main":
		if f.behind {
			return "bbb", nil
		}
		return "aaa", nil
	case strings.HasPrefix(call, "git rev-parse --quiet --verify refs/tags/"):
		tag := strings.TrimPrefix(call, "git rev-parse --quiet --verify refs/tags/")
		for _, t := range strings.Fields(f.tags) {
			if t == tag {
				return "ccc", nil
			}
		}
		return "", fail
	case strings.HasPrefix(call, "git tag --list"):
		return f.tags, nil
	case strings.HasPrefix(call, "git push"):
		if f.pushKO {
			return "rejected", fail
		}
		return "", nil
	default: // fetch, rev-list, log, tag --annotate
		return "", nil
	}
}

func TestRun(t *testing.T) {
	const existing = "v0.1.0 v0.1.1 v0.1.2"
	tests := []struct {
		name    string
		tag     string
		repo    fakeRepo
		opts    options
		stdin   string
		wantErr string // substring; empty means success
		pushed  bool
	}{
		{name: "happy path with --yes", tag: "v0.1.3", repo: fakeRepo{tags: existing}, opts: options{yes: true}, pushed: true},
		{name: "answers yes", tag: "v0.1.3", repo: fakeRepo{tags: existing}, stdin: "y\n", pushed: true},
		{name: "answers no", tag: "v0.1.3", repo: fakeRepo{tags: existing}, stdin: "n\n", wantErr: "cancelled"},
		{name: "no answer", tag: "v0.1.3", repo: fakeRepo{tags: existing}, wantErr: "cancelled"},
		{name: "dry run", tag: "v0.1.3", repo: fakeRepo{tags: existing}, opts: options{dryRun: true}},
		{name: "first release", tag: "v0.1.0", opts: options{yes: true}, pushed: true},

		{name: "bad version", tag: "v0.1", wantErr: "not a release tag"},
		{name: "wrong branch", tag: "v0.1.3", repo: fakeRepo{branch: "feature"}, wantErr: "check out main"},
		{name: "dirty tree", tag: "v0.1.3", repo: fakeRepo{dirty: "?? x.go"}, wantErr: "uncommitted"},
		{name: "not in sync", tag: "v0.1.3", repo: fakeRepo{behind: true}, wantErr: "push or pull"},
		{name: "tag exists", tag: "v0.1.2", repo: fakeRepo{tags: existing}, wantErr: "already exists"},
		{name: "goes backwards", tag: "v0.0.9", repo: fakeRepo{tags: existing}, wantErr: "not above"},
		{name: "prerelease of a shipped version", tag: "v0.1.2-rc.1", repo: fakeRepo{tags: existing}, wantErr: "not above"},
		{name: "goreleaser check fails", tag: "v0.1.3", repo: fakeRepo{tags: existing, goreleaserKO: true}, wantErr: "goreleaser check"},
		{name: "push fails", tag: "v0.1.3", repo: fakeRepo{tags: existing, pushKO: true}, opts: options{yes: true}, wantErr: "local tag remains", pushed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := run(t.Context(), tt.tag, tt.opts, tt.repo.run, strings.NewReader(tt.stdin), &out)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
			if got := tt.repo.ran("git push"); got != tt.pushed {
				t.Errorf("pushed = %v, want %v; calls:\n%s", got, tt.pushed, strings.Join(tt.repo.calls, "\n"))
			}
			// The tag must never be created unless it is also about to be
			// pushed: a refused run leaves the repository untouched.
			if tt.repo.ran("git tag --annotate") && !tt.repo.ran("git push") {
				t.Errorf("created a tag without pushing it")
			}
		})
	}
}

func (f *fakeRepo) ran(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func mustParse(t *testing.T, tag string) semver {
	t.Helper()
	v, err := parseTag(tag)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
