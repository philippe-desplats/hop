package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/philippe-desplats/hop/internal/action"
	"github.com/philippe-desplats/hop/internal/core"
	"github.com/philippe-desplats/hop/internal/i18n"
	"github.com/philippe-desplats/hop/internal/tui"
)

func cmdScan(_ []string) {
	cfg := core.ScanConfig(core.LoadSettings())
	idx := core.BuildIndex(cfg)
	if err := core.SaveIndex(idx); err != nil {
		fatal(err)
	}
	cats := map[string]bool{}
	for _, p := range idx.Projects {
		if p.Category != "" {
			cats[p.Category] = true
		}
	}
	if jsonOut {
		res := jsonScan{jsonHeader: header(), Projects: len(idx.Projects), Categories: len(cats)}
		pruned, err := pruneDeadPaths()
		res.Pruned = pruned
		if err != nil {
			res.Warning = strings.TrimPrefix(i18n.Tf("cli.prune_failed", err), "hop: ")
		}
		writeJSON(os.Stdout, res)
		return
	}
	fmt.Fprintln(os.Stderr, i18n.Tf("cli.scan_summary", len(idx.Projects), len(cats)))
	// A prune failure is a warning here, not fatal: the scan is what the user
	// asked for and it succeeded. But it is never silent either: a frecency
	// table that can no longer be rewritten keeps ranking dead entries, and the
	// user has to hear about it to go and fix the permissions.
	pruned, err := pruneDeadPaths()
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.prune_failed", err))
	}
	if pruned > 0 {
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.pruned", pruned))
	}
}

// pruneDeadPaths drops the frecency, pin and tracked-folder entries whose
// directory no longer exists, returning how many went in total. It stops at the
// first failure, so the count it returns on an error is what was actually
// removed before it.
//
// `hop scan` and `hop clean` share it because they prune the same three stores;
// running the sequence twice is how the two came to disagree about what a
// failure means in the first place.
func pruneDeadPaths() (int, error) {
	removed, err := core.PruneFrecency()
	if err != nil {
		return removed, err
	}
	pins, err := core.PrunePins()
	if err != nil {
		return removed + pins, err
	}
	extras, err := core.PruneExtras()
	return removed + pins + extras, err
}

// parseJumpBack parses "-", "-2", "-3" into the nth-most-recent index (n >= 1).
// ok is false when arg is not a jump-back token.
func parseJumpBack(arg string) (int, bool) {
	rest := strings.TrimPrefix(arg, "-")
	if rest == "" {
		return 1, true
	}
	if n, err := strconv.Atoi(rest); err == nil && n >= 1 {
		return n, true
	}
	return 0, false
}

// cmdClean prunes frecency, pin and tracked-folder entries whose directory no
// longer exists. Pruning is all it does, so a failure is fatal, and the count is
// printed even at zero: that line is the command's whole answer.
//
// --dry-run turns the command into a preview: it names every path it would
// forget and writes nothing. The listing joins the count on stderr, where every
// line hop prints for a human goes. The paths are ~-collapsed for reading, which
// is not a form a script could cd into anyway, and `hop query --list` is the
// command that reserves stdout for machine use.
//
// The preview counts distinct paths while the committed run counts the store
// entries it removed, so the two numbers differ for a project that was both
// visited and pinned. Each says what it did, which is why they are two separate
// sentences rather than one shared count.
func cmdClean(args []string) {
	dryRun := false
	for _, a := range args {
		// clean has no positional argument, so anything that is not the one flag
		// it knows is a usage error. Discarding it, which is what the command did
		// before the flag existed, would make `hop clean --dry-runn` prune the
		// three stores and exit 0, indistinguishable from the preview asked for.
		if a != "--dry-run" {
			fail(2, codeUsage, i18n.Tf("cli.clean_unknown_arg", a))
		}
		dryRun = true
	}
	if jsonOut {
		res := jsonClean{jsonHeader: header(), DryRun: dryRun, Paths: nonNil(core.DeadPaths())}
		if !dryRun {
			removed, err := pruneDeadPaths()
			if err != nil {
				fatal(err)
			}
			res.Removed = removed
		}
		writeJSON(os.Stdout, res)
		return
	}
	if dryRun {
		dead := core.DeadPaths()
		for _, path := range dead {
			fmt.Fprintln(os.Stderr, core.HomeRelative(path))
		}
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.clean_dry", len(dead)))
		return
	}
	pruned, err := pruneDeadPaths()
	if err != nil {
		fatal(err)
	}
	fmt.Fprintln(os.Stderr, i18n.Tf("cli.pruned", pruned))
}

// cmdTrack adds folders to the search list so they appear even without a git
// repository; cmdUntrack removes them. With no argument both act on the current
// directory.
func cmdTrack(args []string)   { trackOrUntrack(args, true) }
func cmdUntrack(args []string) { trackOrUntrack(args, false) }

func trackOrUntrack(args []string, track bool) {
	if len(args) == 0 {
		cwd, err := os.Getwd()
		if err != nil {
			fatal(err)
		}
		args = []string{cwd}
	}
	changed, failed := false, false
	var results []jsonTrackResult
	// report tells one argument's outcome in the active mode: a line on stderr
	// now, or an entry of the JSON result printed once they are all known.
	report := func(path, status, message string) {
		if jsonOut {
			results = append(results, jsonTrackResult{Path: path, Status: status})
			return
		}
		fmt.Fprintln(os.Stderr, message)
	}
	for _, arg := range args {
		path := core.CanonicalDir(core.ExpandHome(arg))
		if core.HasControlChars(path) {
			report(path, "unsafe_path", i18n.T("cli.unsafe_path"))
			failed = true
			continue
		}
		label := core.HomeRelative(path)
		if track {
			//nolint:gosec // path is the folder the user explicitly asked to track, already canonicalized and control-char checked; we only stat it to confirm it is a directory.
			if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
				report(path, "not_a_directory", i18n.Tf("cli.track_not_dir", arg))
				failed = true
				continue
			}
			added, err := core.AddExtra(path)
			if err != nil {
				fatal(err)
			}
			if added {
				changed = true
				report(path, "tracked", i18n.Tf("cli.tracked", label))
			} else {
				report(path, "already_tracked", i18n.Tf("cli.track_already", label))
			}
			continue
		}
		removed, err := core.RemoveExtra(path)
		if err != nil {
			fatal(err)
		}
		if removed {
			changed = true
			report(path, "untracked", i18n.Tf("cli.untracked", label))
		} else {
			report(path, "not_tracked", i18n.Tf("cli.track_not_found", label))
		}
	}
	// Rebuild so the change is reflected on the next `p` without waiting for a scan.
	if changed {
		core.BuildAndSaveIndex(core.ScanConfig(core.LoadSettings()))
	}
	if jsonOut {
		writeJSON(os.Stdout, jsonTrack{jsonHeader: header(), Results: results})
		if failed {
			fail(1, codeRejected, "at least one path was rejected, see results")
		}
		return
	}
	// Exit code rule, git's: one rejected argument fails the command, even when
	// the others went through. `hop track ~/Dowloads && …` must not print ok on a
	// typo, and a script tracking a list must not report success having tracked
	// none of them. An argument that was simply already (un)tracked is a no-op,
	// not a failure.
	if failed {
		os.Exit(1)
	}
}

// cmdImport seeds hop's ranking from another tool's history. Only zoxide is
// supported today: `hop import --from zoxide [--dry-run]`. It shells out to
// `zoxide query --list --score` (the stable text interface, never the binary db)
// and never fails silently: it always prints the imported/tracked/skipped counts.
func cmdImport(args []string) {
	source := "zoxide"
	dryRun := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dry-run":
			dryRun = true
		// A --from without a value is a usage error, like `hop init --cmd`:
		// swallowing it would run a committed import, writing extras.json and
		// frecency.json, on a `hop import --from zoxide --dry-run` the user lost
		// the tail of, with nothing to tell it apart from the intended one.
		case a == "--from":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, i18n.T("cli.import_from_no_source"))
				os.Exit(2)
			}
			i++
			source = args[i]
		case strings.HasPrefix(a, "--from="):
			source = strings.TrimPrefix(a, "--from=")
			if source == "" {
				fmt.Fprintln(os.Stderr, i18n.T("cli.import_from_no_source"))
				os.Exit(2)
			}
		default:
			fmt.Fprintln(os.Stderr, i18n.Tf("cli.import_unknown_flag", a))
			os.Exit(2)
		}
	}
	if source != "zoxide" {
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.import_unknown_source", source))
		os.Exit(2)
	}
	if _, err := exec.LookPath("zoxide"); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("cli.import_no_zoxide"))
		os.Exit(1)
	}
	out, err := exec.Command("zoxide", "query", "--list", "--score").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.import_failed", err))
		os.Exit(1)
	}
	entries := core.ParseZoxideOutput(string(out))

	cfg := core.ScanConfig(core.LoadSettings())
	idx, _ := core.LoadIndexOrBuild(cfg, true)
	indexed := make(map[string]bool, len(idx.Projects))
	for _, p := range idx.Projects {
		indexed[p.Path] = true
	}

	imported, tracked, skipped, err := core.ImportZoxide(entries, indexed, time.Now(), dryRun)
	if err != nil {
		fatal(err)
	}
	if dryRun {
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.import_dry", imported, tracked, skipped))
		return
	}
	fmt.Fprintln(os.Stderr, i18n.Tf("cli.import_done", imported, tracked, skipped))
	if tracked > 0 {
		core.BuildAndSaveIndex(cfg) // surface newly tracked folders on the next `p`
	}
}

// cmdQuery resolves keywords and prints the best match's path to stdout, as a
// plain string (no sentinel, no frecency write) for scripting and composition
// with other tools, the hop counterpart of `zoxide query`. With no keyword it
// prints the top-frecency path; with --list it prints every match path,
// frecency-descending, ignoring any keyword, and --limit N prints at most the
// first N of them. No match exits 1 with empty stdout.
//
// Every --limit mistake is a usage error rather than a degraded result: on
// stderr, with an empty stdout and exit code 2, so `paths=$(hop query --list
// --limit $N)` either holds paths or holds nothing. For the same reason an
// unknown --flag is refused instead of being absorbed as a keyword, which under
// --list (where keywords are ignored) used to turn a typo into a full listing
// with exit code 0. A single dash stays a keyword, so no existing invocation
// changes meaning.
//
// --json prints every match with its rank and an ambiguous flag instead, see
// printQueryJSON. It lists by itself, so --limit no longer needs --list, and
// keywords next to --list are refused: a caller that reads the answer without a
// human in between must not get the whole index for a search it narrowed.
func cmdQuery(args []string) {
	list := false
	limit, capped := 0, false
	var kws []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--list":
			list = true
		case a == "--limit":
			// A following flag is a missing value, not a malformed one, the same
			// reading cmdInit gives `hop init --cmd --foo`.
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				fail(2, codeUsage, i18n.T("cli.query_limit_no_value"))
			}
			limit, capped = queryLimit(args[i+1]), true
			i++
		case strings.HasPrefix(a, "--limit="):
			limit, capped = queryLimit(strings.TrimPrefix(a, "--limit=")), true
		case strings.HasPrefix(a, "--"):
			fail(2, codeUsage, i18n.Tf("cli.query_unknown_flag", a))
		default:
			kws = append(kws, a)
		}
	}
	// Checked after the loop, once the whole vector is known, so the answer does
	// not depend on where --list sits relative to --limit.
	if capped && !list && !jsonOut {
		fail(2, codeUsage, i18n.T("cli.query_limit_needs_list"))
	}
	if jsonOut && list && len(kws) > 0 {
		fail(2, codeUsage, "--list ignores keywords, drop one or the other")
	}
	if list {
		kws = nil // --list lists everything by frecency, keywords are ignored
	}

	settings := core.LoadSettings()
	cfg := core.ScanConfig(settings)
	idx, _ := core.LoadIndexOrBuild(cfg, false)
	frec := core.LoadFrecency()
	now := time.Now()
	weights := core.RankWeights{Fuzzy: settings.Resolver.WFuzzy, Frecency: settings.Resolver.WFrecency}

	matches := core.Resolve(idx.Projects, frec, kws, now, weights)
	// Opportunistic rescan on a keyword miss, mirroring cmdNav, so a freshly
	// created project resolves.
	if len(matches) == 0 && len(kws) > 0 {
		idx = core.BuildAndSaveIndex(cfg)
		matches = core.Resolve(idx.Projects, frec, kws, now, weights)
	}

	if jsonOut {
		printQueryJSON(kws, matches, settings.Resolver.MinMargin, limit)
		return
	}
	if list {
		paths := safePaths(matches)
		if len(paths) == 0 {
			os.Exit(1)
		}
		// The cap truncates the printable paths, after the control-char filter, so
		// an unprintable path never consumes one of the N slots.
		if capped && limit < len(paths) {
			paths = paths[:limit]
		}
		for _, p := range paths {
			fmt.Println(p)
		}
		return
	}
	if path, ok := firstSafePath(matches); ok {
		fmt.Println(path)
		return
	}
	os.Exit(1)
}

// queryLimit reads a --limit value, or reports it and exits 2. Zero, a negative
// number, a non-number and a value that does not fit an int are all refused:
// an out-of-range value is not clamped, because a clamp would silently answer a
// question the caller did not ask.
func queryLimit(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		fail(2, codeUsage, i18n.Tf("cli.query_limit_invalid", raw))
	}
	return n
}

// firstSafePath returns the best match's path, skipping any path that would be
// unsafe to print (a control char could smuggle a second protocol line into a
// caller that eval's the output). ok is false when no safe match exists.
func firstSafePath(matches []core.Match) (string, bool) {
	for _, m := range matches {
		if !core.HasControlChars(m.Project.Path) {
			return m.Project.Path, true
		}
	}
	return "", false
}

// safePaths returns every match path that is safe to print, preserving order.
func safePaths(matches []core.Match) []string {
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if !core.HasControlChars(m.Project.Path) {
			out = append(out, m.Project.Path)
		}
	}
	return out
}

// cmdPin pins the project matching the keywords so it floats to the top of the
// Hub; cmdUnpin removes it.
func cmdPin(args []string)   { pinOrUnpin(args, true) }
func cmdUnpin(args []string) { pinOrUnpin(args, false) }

func pinOrUnpin(args []string, pin bool) {
	if len(args) == 0 {
		// Separate keys, not one "pin|unpin" message: the user typed exactly one
		// of the two, and naming both leaves them to work out which they got wrong.
		usage := "cli.unpin_usage"
		if pin {
			usage = "cli.pin_usage"
		}
		fail(2, codeUsage, i18n.T(usage))
	}
	settings := core.LoadSettings()
	cfg := core.ScanConfig(settings)
	idx, _ := core.LoadIndexOrBuild(cfg, !jsonOut)
	p, exact := projectAtPath(idx.Projects, args)
	if !exact {
		weights := core.RankWeights{Fuzzy: settings.Resolver.WFuzzy, Frecency: settings.Resolver.WFrecency}
		matches := core.Resolve(idx.Projects, core.LoadFrecency(), args, time.Now(), weights)
		if len(matches) == 0 {
			fail(1, codeNoMatch, i18n.Tf("cli.no_project", strings.Join(args, " ")))
		}
		// A person sees which project got pinned and undoes a wrong pick. A
		// program reads a success, so it gets the candidates and no write.
		if jsonOut && isAmbiguous(matches, settings.Resolver.MinMargin) {
			failJSON(1, jsonError{
				Code:    codeAmbiguous,
				Message: "several projects match, run again with the exact path of one of them",
				Matches: toJSONMatches(printableMatches(matches)),
			})
		}
		p = matches[0].Project
	}
	if jsonOut {
		write := core.RemovePin
		if pin {
			write = core.AddPin
		}
		changed, err := write(p.Path)
		if err != nil {
			fatal(err)
		}
		writeJSON(os.Stdout, jsonPin{jsonHeader: header(), Name: p.Name, Path: p.Path, Pinned: pin, Changed: changed})
		return
	}
	if pin {
		if _, err := core.AddPin(p.Path); err != nil {
			fatal(err)
		}
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.pinned", p.Name))
		return
	}
	if _, err := core.RemovePin(p.Path); err != nil {
		fatal(err)
	}
	fmt.Fprintln(os.Stderr, i18n.Tf("cli.unpinned", p.Name))
}

// projectAtPath returns the indexed project args names by its exact path, the
// only spelling that stays unambiguous when one project's path is a prefix of
// another's. Only an absolute or ~ path counts, so a keyword that happens to
// name a folder of the current directory is still a keyword.
func projectAtPath(projects []core.Project, args []string) (core.Project, bool) {
	if len(args) != 1 {
		return core.Project{}, false
	}
	path := core.ExpandHome(args[0])
	if !filepath.IsAbs(path) {
		return core.Project{}, false
	}
	path = core.CanonicalDir(path)
	for _, p := range projects {
		if p.Path == path {
			return p, true
		}
	}
	return core.Project{}, false
}

func cmdNav(args []string) {
	settings := core.LoadSettings()
	if !core.HasIndex() {
		fmt.Fprintln(os.Stderr, i18n.T("cli.setup_hint")) // first run: point at `hop setup`
	}
	cfg := core.ScanConfig(settings)
	idx, _ := core.LoadIndexOrBuild(cfg, true)
	frec := core.LoadFrecency()
	now := time.Now()
	weights := core.RankWeights{Fuzzy: settings.Resolver.WFuzzy, Frecency: settings.Resolver.WFrecency}
	ai, hasAI := action.ResolveAssistant(settings.AI.Tool)
	opts := action.Options{
		Editor:      settings.Actions.Editor,
		Multiplexer: action.ResolveMultiplexer(settings.Actions.Multiplexer, settings.Actions.ShowTmux),
		AI:          ai,
		HasAI:       hasAI,
		Custom:      settings.Actions.Custom,
	}

	// Jump-list: `p -` (previous), `p -2`, `p -3` (nth most recent, excluding cwd).
	// A leading `-` is a flag namespace, never a keyword: keywords are matched as
	// a substring of the lowercased full path, so handing an unparsed `-h` to the
	// resolver would cd the user into the first project whose path contains "-h".
	if len(args) == 1 && strings.HasPrefix(args[0], "-") {
		n, ok := parseJumpBack(args[0])
		if !ok {
			fmt.Fprintln(os.Stderr, i18n.Tf("cli.nav_unknown_option", args[0]))
			fmt.Fprintln(os.Stderr, i18n.T("cli.nav_jump_usage"))
			os.Exit(2)
		}
		cwd, _ := os.Getwd()
		prev := frec.NthMostRecentExcept(core.CanonicalDir(cwd), n)
		if prev == "" {
			fmt.Fprintln(os.Stderr, i18n.T("cli.no_prev"))
			os.Exit(1)
		}
		emitOutcome(action.Outcome{Cd: prev})
		return
	}

	matches := core.Resolve(idx.Projects, frec, args, now, weights)

	if len(args) == 0 {
		proj, key, err := tui.Run(idx.Projects, frec, cfg.Roots, settings.Hub.ActionAccess, opts, weights, "", settings.UI.Theme)
		if err != nil {
			printFrequent(matches, cfg.Roots) // no tty: plain listing
			return
		}
		if proj == nil {
			return // cancelled
		}
		emitOutcome(actionOutcome(key, *proj, opts))
		return
	}

	// Opportunistic rescan: a freshly created project may not be indexed yet.
	if len(matches) == 0 {
		idx = core.BuildAndSaveIndex(cfg)
		matches = core.Resolve(idx.Projects, frec, args, now, weights)
	}
	if len(matches) == 0 {
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.no_project", strings.Join(args, " ")))
		os.Exit(1)
	}

	// Ambiguous fragment (top two scores too close): open the Hub pre-filtered
	// instead of guessing. Falls back to jumping when there is no terminal.
	if isAmbiguous(matches, settings.Resolver.MinMargin) {
		if proj, key, err := tui.Run(idx.Projects, frec, cfg.Roots, settings.Hub.ActionAccess, opts, weights, strings.Join(args, " "), settings.UI.Theme); err == nil {
			if proj != nil {
				emitOutcome(actionOutcome(key, *proj, opts))
			}
			return
		}
	}

	// Centralized sentinel emission; the p() shell function consumes it.
	emitOutcome(action.Outcome{Cd: matches[0].Project.Path})
}

func actionOutcome(key string, p core.Project, opts action.Options) action.Outcome {
	if spec, ok := action.ByKey(key, p, opts); ok {
		return spec.Do(p)
	}
	return action.Outcome{Cd: p.Path} // default: cd
}

// emitOutcome writes the protocol the `p` shell function parses: a cd target
// and/or a command to run after cd. The shell eval's this output, so a Cd or Run
// holding a newline could smuggle an extra __HOP_RUN__ line; such values are
// refused (exit non-zero, the shell function then aborts without cd/eval).
func emitOutcome(o action.Outcome) {
	if core.HasControlChars(o.Cd) || core.HasControlChars(o.Run) {
		fmt.Fprintln(os.Stderr, i18n.T("cli.unsafe_path"))
		os.Exit(1)
	}
	if o.Cd != "" {
		fmt.Printf("__HOP_CD__ %s\n", o.Cd)
	}
	if o.Run != "" {
		fmt.Printf("__HOP_RUN__ %s\n", o.Run)
	}
}

func printFrequent(matches []core.Match, roots []string) {
	if len(matches) == 0 {
		fmt.Fprintln(os.Stderr, i18n.T("cli.no_index"))
		return
	}
	n := len(matches)
	if n > 12 {
		n = 12
	}
	fmt.Fprintln(os.Stderr, i18n.Tf("cli.frequent_header", len(matches)))
	for i, m := range matches[:n] {
		fmt.Fprintf(os.Stderr, "  %2d  %s\n", i+1, core.DisplayPath(m.Project.Path, roots))
	}
	fmt.Fprintln(os.Stderr, i18n.T("cli.tip"))
}

func cmdAdd(args []string) {
	if len(args) == 0 {
		return
	}
	cfg := core.ScanConfig(core.LoadSettings())
	p := core.CanonicalDir(args[0])
	if core.HasControlChars(p) {
		return // never index a path that could break the shell protocol
	}
	if !core.UnderRoots(p, cfg.Roots) && !isTracked(p) {
		return // only learn paths under a configured root, or tracked folders
	}
	_, _ = core.AddFrecency(p, time.Now(), false) // try-lock, best effort
}

// isTracked reports whether p is one of the folders `hop track` recorded. A
// tracked folder is in the index just like a scanned one, so visiting it has to
// earn frecency, or it would sort last among its matches forever.
//
// It reads extras.json, so cmdAdd only consults it once the roots test has
// already failed: the shell hook calls `hop add` on every cd and the common
// case, a path under a root, must stay the in-memory check it was.
func isTracked(p string) bool {
	for _, x := range core.LoadExtras().Paths {
		if x == p {
			return true
		}
	}
	return false
}

// cmdPrompt prints the name of the project containing the current directory
// (deepest match), or nothing. Meant for a prompt segment, so it is fast and
// never triggers a scan.
func cmdPrompt(_ []string) {
	idx, err := core.LoadIndex()
	if err != nil {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	cwd = core.CanonicalDir(cwd)
	best, name := "", ""
	for _, p := range idx.Projects {
		if cwd == p.Path || strings.HasPrefix(cwd, p.Path+string(os.PathSeparator)) {
			if len(p.Path) > len(best) {
				best, name = p.Path, p.Name
			}
		}
	}
	if name != "" {
		fmt.Print(name)
	}
}

// cmdComplete prints project names matching the fragment, one per line, for shell
// completion. It reads the index only (no scan) so it stays fast on every TAB.
func cmdComplete(args []string) {
	idx, err := core.LoadIndex()
	if err != nil {
		return
	}
	names := make([]string, len(idx.Projects))
	for i, p := range idx.Projects {
		names[i] = p.Name
	}
	for _, n := range completeMatches(names, strings.Join(args, " ")) {
		fmt.Println(n)
	}
}

// completeMatches returns the distinct names containing frag (case-insensitive),
// preserving order. An empty fragment returns all distinct names.
func completeMatches(names []string, frag string) []string {
	frag = strings.ToLower(frag)
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		if seen[n] {
			continue
		}
		if frag == "" || strings.Contains(strings.ToLower(n), frag) {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

func cmdConfig(_ []string) {
	if jsonOut {
		printConfigJSON()
		return
	}
	if _, err := core.EnsureConfig(); err != nil {
		fatal(err)
	}
	s := core.LoadSettings()
	edited, saved, err := tui.RunConfig(s)
	if err != nil {
		fatalUnlessNoTTY(err)
		printSettings(s) // no tty: print the current config instead
		return
	}
	if saved {
		if err := core.SaveSettings(edited); err != nil {
			fatal(err)
		}
		fmt.Fprintln(os.Stderr, i18n.Tf("cli.config_saved", core.ConfigPath()))
	}
}

// printSettings lists every field the config editor exposes, in the order the
// editor shows them, under the path of the file holding them. It is what a user
// without a terminal gets instead of the editor, so printing one field would
// leave them knowing nothing about their editor, their roots or their language.
// The values are printed quoted, close to how the file holds them, but the
// output carries no section headers, so a line is not a config.toml fragment on
// its own: it belongs under the right section, which the reader has to supply.
func printSettings(s core.Settings) {
	fmt.Println(core.ConfigPath())
	fmt.Printf("command = %q\n", s.Shell.Command)
	fmt.Printf("action_access = %q\n", s.Hub.ActionAccess)
	fmt.Printf("editor = %q\n", s.Actions.Editor)
	fmt.Printf("show_tmux = %t\n", s.Actions.ShowTmux)
	fmt.Printf("roots = %s\n", tomlList(s.Scan.Roots))
	fmt.Printf("max_depth = %d\n", s.Scan.MaxDepth)
	fmt.Printf("ignore = %s\n", tomlList(s.Scan.Ignore))
	fmt.Printf("language = %q\n", s.UI.Language)
	fmt.Printf("theme = %q\n", s.UI.Theme)
}

// tomlList renders a string slice as a TOML array of quoted strings.
func tomlList(vals []string) string {
	quoted := make([]string, len(vals))
	for i, v := range vals {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func cmdDoctor(_ []string) {
	if jsonOut {
		printDoctorJSON()
		return
	}
	settings := core.LoadSettings()
	cfg := core.ScanConfig(settings)
	rootLbl, binLbl := i18n.T("cli.doctor.root"), i18n.T("cli.doctor.bin")
	okLbl, noneFound := i18n.T("cli.doctor.ok"), i18n.T("cli.doctor.none_found")
	fmt.Println(i18n.T("cli.doctor.title"))
	// The report is read on a terminal, and the values below come from the
	// settings file or from the filesystem, both of which this same command may be
	// about to flag as writable by another account. Each one is escaped on its way
	// out, so none of them can redraw the lines around it.
	for _, r := range cfg.Roots {
		status := okLbl
		if fi, err := os.Stat(r); err != nil || !fi.IsDir() {
			status = "✗"
		}
		fmt.Printf("  %-8s %-42s %s\n", rootLbl, core.TerminalSafe(r), status)
	}
	for _, bin := range []string{settings.Actions.Editor, "git", "tmux"} {
		status := okLbl
		if _, err := exec.LookPath(bin); err != nil {
			status = "✗"
		}
		fmt.Printf("  %-8s %-42s %s\n", binLbl, core.TerminalSafe(bin), status)
	}
	var editorBins []string
	for _, e := range action.DetectEditors() {
		editorBins = append(editorBins, e.Bin)
	}
	edlist := strings.Join(editorBins, ", ")
	if edlist == "" {
		edlist = noneFound
	}
	// edlist holds the bins of hop's own table of known editors, the active one
	// comes from the settings file.
	fmt.Printf("  %-8s %-42s %s\n", i18n.T("cli.doctor.editor"), edlist,
		i18n.Tf("cli.doctor.active", core.TerminalSafe(settings.Actions.Editor)))
	list := strings.Join(action.DetectAssistants(), ", ")
	if list == "" {
		list = noneFound
	}
	active := i18n.T("cli.doctor.none")
	if ai, ok := action.ResolveAssistant(settings.AI.Tool); ok {
		active = ai.Name
	}
	fmt.Printf("  %-8s %-42s %s\n", i18n.T("cli.doctor.ai"), list, i18n.Tf("cli.doctor.active", active))
	for _, bad := range action.InvalidCustomActions(settings.Actions.Custom) {
		fmt.Printf("  %-8s %-42s %s\n", i18n.T("cli.doctor.action"), core.TerminalSafe(bad), "✗")
	}
	idxLbl := i18n.T("cli.doctor.index")
	if idx, err := core.LoadIndex(); err == nil {
		fmt.Printf("  %-8s %-42s %d\n", idxLbl, core.IndexPath(), len(idx.Projects))
	} else {
		fmt.Printf("  %-8s %-42s %s\n", idxLbl, core.IndexPath(), i18n.T("cli.doctor.index_missing"))
	}
	stateLbl := i18n.T("cli.doctor.state")
	for _, c := range core.CheckStatePerms() {
		// The name of an entry of the state directory was chosen by whoever can
		// write that directory, which is what this very line reports on, so it is
		// escaped before it reaches the terminal, and quoted before it reaches the
		// shell the fix is pasted into.
		rel := core.HomeRelative(c.Path)
		fmt.Printf("  %-8s %-42s %s\n", stateLbl, core.TerminalSafe(rel), stateVerdict(c, rel, okLbl))
	}
}

// stateVerdict renders one permission check for the report, rel being the path
// its line shows, home-relative and unescaped. doctor only reports: the user is
// handed the command to run, hop never chmods anything itself, so an unexpected
// mode stays visible until its owner decides what it was for.
//
// That command is written to be pasted into a shell, and the name inside it was
// chosen by whoever can write the state directory, so it goes in quoted. A name
// with no shell form at all loses the command rather than carrying a payload
// into it: the mark, the mode and the escaped name on the line still say what to
// do, and the entry is the user's to delete by hand.
func stateVerdict(c core.StatePermCheck, rel, okLbl string) string {
	flagged := func(detail string) string {
		return fmt.Sprintf("✗ %04o %s", c.Mode, detail)
	}
	word, pasteable := core.ShellQuote(rel)
	switch c.Status {
	case core.StatePermOK:
		return okLbl
	case core.StatePermAbsent:
		return i18n.T("cli.doctor.state_absent")
	case core.StatePermSymlink:
		if !pasteable {
			return flagged(i18n.T("cli.doctor.state_raw_link"))
		}
		return flagged(i18n.Tf("cli.doctor.state_symlink", word))
	case core.StatePermForeign:
		return flagged(i18n.T("cli.doctor.state_foreign"))
	case core.StatePermUnreadable:
		return "✗ " + i18n.T("cli.doctor.state_unread")
	case core.StatePermWritable:
		mode := "600"
		if c.IsDir {
			mode = "700"
		}
		if !pasteable {
			return flagged(i18n.Tf("cli.doctor.state_raw_fix", mode))
		}
		return flagged(i18n.Tf("cli.doctor.state_fix", mode, word))
	}
	// A status added later lands here rather than borrowing the chmod advice
	// above: the mark and the mode hold for every failure, that advice does not.
	return fmt.Sprintf("✗ %04o", c.Mode)
}
