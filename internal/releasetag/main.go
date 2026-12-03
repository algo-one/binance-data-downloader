// Command releasetag creates and pushes a release tag, after checking that it
// is safe to. Run it through mise:
//
//	mise run release:tag v0.1.3             # check, ask, tag, push
//	mise run release:tag v0.1.3 --dry-run   # check only
//	mise run release:tag v0.1.3 --yes       # check, tag, push without asking
//
// # Why this exists
//
// Pushing a v* tag starts .github/workflows/release.yml, which builds the bmd
// binaries and uploads them to a draft GitHub release. The tag is therefore the
// one command in this repository with a consequence outside it. A tag on the
// wrong commit, or with a mistyped version, is easy to make by hand and
// awkward to take back once other people (and the Go module proxy, which
// caches a version forever the first time anyone asks for it) have seen it.
//
// So this program refuses to tag unless every one of these holds:
//
//  1. The version is strict semver: vMAJOR.MINOR.PATCH or
//     vMAJOR.MINOR.PATCH-PRERELEASE. No build metadata (+foo), because Go
//     module versions do not allow it.
//  2. The checkout is on main, the working tree is clean, and main is exactly
//     origin/main — so the tag lands on a commit everybody can see.
//  3. The tag does not exist locally or on origin (origin's tags are fetched
//     first), and the version is above every existing v* tag.
//  4. `goreleaser check` passes, so the release job will not die on a broken
//     .goreleaser.yaml.
//
// It runs no tests. The release workflow runs `mise run ci` on the tagged
// commit before it builds anything, so a red commit still cannot ship.
//
// # Where it lives
//
// The directory is under internal/ to follow the project rule that only the
// public API sits outside it. A `package main` cannot be imported anyway, so
// internal/ here is about tidiness, not enforcement.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
)

// The remote and branch a release is cut from. Constants rather than flags:
// releasing from anywhere else is not a supported workflow, and a flag would
// invite it.
const (
	remote = "origin"
	branch = "main"
)

// runner runs one external command and returns its trimmed combined output.
//
// Every git and goreleaser call goes through a value of this function type
// instead of calling os/exec directly. That is the Go way to make an external
// dependency replaceable in tests (the same trick as versionFrom in
// version.go): production passes execRunner, and the tests pass a fake that
// returns canned answers. No real repository and no real push is needed to
// test every refusal below.
type runner func(ctx context.Context, name string, args ...string) (string, error)

// options are the parsed command-line flags.
type options struct {
	yes    bool // push without asking
	dryRun bool // run every check, then stop
}

// main only turns mainExit's result into the process exit code.
//
// os.Exit ends the process at once and skips every deferred call. Keeping it
// here, in a function with no defers of its own, means the defers inside
// mainExit always run first. This is the usual Go shape for a main that needs
// both cleanup and a non-zero exit code.
func main() {
	os.Exit(mainExit())
}

func mainExit() int {
	// signal.NotifyContext returns a context that is cancelled on Ctrl-C.
	// Passing it to every git call means an interrupt stops a hanging fetch
	// instead of being swallowed by the child process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	tag, opts, err := parseArgs(os.Args[1:], os.Stderr)
	if err != nil {
		// flag has already printed the usage text; 2 is the conventional exit
		// code for "you called me wrong", as opposed to 1 for "I failed".
		return 2
	}
	if err := run(ctx, tag, opts, execRunner, os.Stdin, os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "release-tag:", err)
		return 1
	}
	return 0
}

// parseArgs reads the flags and the one version argument.
//
// The standard flag package stops at the first non-flag argument, so
// `v0.1.3 --dry-run` would leave --dry-run unparsed. The loop below parses,
// takes one positional argument off the front, and parses the rest again, so
// flags work on either side of the version.
func parseArgs(args []string, usageOut io.Writer) (string, options, error) {
	var opts options
	fs := flag.NewFlagSet("release-tag", flag.ContinueOnError)
	fs.SetOutput(usageOut)
	fs.BoolVar(&opts.yes, "yes", false, "push without asking")
	fs.BoolVar(&opts.dryRun, "dry-run", false, "run every check, then stop without tagging")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(fs.Output(), "usage: mise run release:tag vMAJOR.MINOR.PATCH[-PRERELEASE] [--dry-run] [--yes]")
		fs.PrintDefaults()
	}

	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return "", opts, err
		}
		args = fs.Args()
		if len(args) > 0 {
			positional = append(positional, args[0])
			args = args[1:]
		}
	}
	if len(positional) != 1 {
		fs.Usage()
		return "", opts, errors.New("want exactly one version argument")
	}
	return positional[0], opts, nil
}

// run performs every check in order and, if all pass, tags and pushes.
//
// The checks run cheapest and most local first. A typo in the version is
// reported before anything touches the network.
func run(ctx context.Context, tag string, opts options, cmd runner, stdin io.Reader, out io.Writer) error {
	// git is a small closure over cmd. A closure is a function value that
	// captures variables from the scope it was written in — here, ctx and cmd —
	// so the calls below read as git("status") rather than
	// cmd(ctx, "git", "status").
	git := func(args ...string) (string, error) { return cmd(ctx, "git", args...) }

	// 1. The version string itself.
	version, err := parseTag(tag)
	if err != nil {
		return err
	}

	// 2. Branch, clean tree, in sync with origin.
	//
	// symbolic-ref fails on a detached HEAD, which is the state after
	// `git checkout <sha>` — exactly the "tagging some random commit" case.
	if b, err := git("symbolic-ref", "--quiet", "--short", "HEAD"); err != nil || b != branch {
		return fmt.Errorf("check out %s first (current: %s)", branch, orDetached(b, err))
	}
	// --porcelain prints one line per changed or untracked file, and nothing
	// at all for a clean tree. It is the stable, script-friendly format.
	if s, err := git("status", "--porcelain"); err != nil {
		return err
	} else if s != "" {
		return fmt.Errorf("working tree has uncommitted or untracked changes:\n%s", s)
	}
	// Fetch both main and every tag. The tag list matters for step 3: a tag
	// someone pushed from another machine is only visible after this.
	if _, err := git("fetch", "--quiet", "--tags", remote, branch); err != nil {
		return err
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	upstream, err := git("rev-parse", remote+"/"+branch)
	if err != nil {
		return err
	}
	if head != upstream {
		// The counts are only for the message, so their errors are
		// deliberately ignored: a blank count still explains the problem.
		ahead, _ := git("rev-list", "--count", upstream+"..HEAD")
		behind, _ := git("rev-list", "--count", "HEAD.."+upstream)
		return fmt.Errorf("%s is %s ahead and %s behind %s/%s; push or pull first so the tag is on the published commit",
			branch, ahead, behind, remote, branch)
	}

	// 3. The tag is new and goes forward.
	if _, err := git("rev-parse", "--quiet", "--verify", "refs/tags/"+tag); err == nil {
		return fmt.Errorf("tag %s already exists", tag)
	}
	tags, err := git("tag", "--list", "v*")
	if err != nil {
		return err
	}
	previous, err := highestBelow(version, strings.Fields(tags))
	if err != nil {
		return err
	}

	// 4. The release config parses. This is the same command as
	// `mise run release:check`; it is called directly so that the program
	// does not depend on being started by mise to be safe.
	if s, err := cmd(ctx, "goreleaser", "check"); err != nil {
		return fmt.Errorf("goreleaser check failed (run through mise, which provides goreleaser): %w\n%s", err, s)
	}

	// Every check passed. Show what is about to happen.
	subject, _ := git("log", "-1", "--format=%h %s")
	if previous == "" {
		previous = "none"
	}
	_, _ = fmt.Fprintf(out, "Tag:      %s\nCommit:   %s\nPrevious: %s\n"+
		"Pushing the tag starts the release workflow, which runs CI and then makes a draft release.\n",
		tag, subject, previous)

	if opts.dryRun {
		_, _ = fmt.Fprintln(out, "Dry run: all checks passed. Nothing was tagged or pushed.")
		return nil
	}
	if !opts.yes {
		_, _ = fmt.Fprintf(out, "Create and push %s to %s? [y/N] ", tag, remote)
		// A read error (for example, no terminal attached) leaves answer
		// empty, which is treated as "no". Failing closed is the point.
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return errors.New("cancelled; nothing was tagged (pass --yes to push without asking)")
		}
	}

	// An annotated tag (--annotate) is a real git object with its own author,
	// date and message. The earlier v0.1.x tags are "lightweight" — a bare
	// name pointing at a commit — which records none of that. goreleaser and
	// the Go toolchain accept either.
	if _, err := git("tag", "--annotate", "--message", "bmd "+tag, tag); err != nil {
		return err
	}
	// Push only this one tag, by its full ref name. `git push --tags` would
	// push every local tag, including any experiment lying around.
	if _, err := git("push", remote, "refs/tags/"+tag); err != nil {
		return fmt.Errorf("%w\nthe local tag remains; retry with `git push %s refs/tags/%s` or delete it with `git tag -d %s`",
			err, remote, tag, tag)
	}
	_, _ = fmt.Fprintf(out, "Pushed %s. When the release workflow finishes, review and publish the draft release on GitHub.\n", tag)
	return nil
}

// highestBelow returns the highest existing tag, provided every existing
// release tag is strictly below version. It returns "" when there are none.
//
// Tags that are not valid semver (say, a stray "very-old" tag) are ignored
// rather than fatal: they cannot be confused with a release, and refusing to
// release because of one would be unhelpful.
func highestBelow(version semver, tags []string) (string, error) {
	previous := ""
	var prevVersion semver
	for _, t := range tags {
		v, err := parseTag(t)
		if err != nil {
			continue
		}
		if compare(version, v) <= 0 {
			return "", fmt.Errorf("%s is not above existing release tag %s", version.tag, t)
		}
		if previous == "" || compare(v, prevVersion) > 0 {
			previous, prevVersion = t, v
		}
	}
	return previous, nil
}

// execRunner is the production runner: it really runs the command.
func execRunner(ctx context.Context, name string, args ...string) (string, error) {
	// exec.CommandContext kills the child process if ctx is cancelled.
	// gosec flags any exec call with non-constant arguments (rules G204 and
	// G702). Here the program name is always the literal "git" or
	// "goreleaser", and the arguments are either literals or a tag that
	// parseTag has already restricted to [0-9A-Za-z.-], so there is nothing
	// to inject. exec also never goes through a shell, so characters like ;
	// or $ would be passed to git as plain text in any case.
	b, err := exec.CommandContext(ctx, name, args...).CombinedOutput() // #nosec G204 G702 -- see comment above
	s := strings.TrimSpace(string(b))
	if err != nil {
		return s, fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, s)
	}
	return s, nil
}

// orDetached names the current branch for an error message.
func orDetached(b string, err error) string {
	if err != nil || b == "" {
		return "detached HEAD"
	}
	return b
}
