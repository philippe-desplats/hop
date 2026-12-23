package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/philippe-desplats/hop/internal/action"
	"github.com/philippe-desplats/hop/internal/core"
	"github.com/philippe-desplats/hop/internal/i18n"
)

// jsonSchema numbers the shape of everything --json prints. Adding a field keeps
// the number. Renaming or removing one, or changing what it means, bumps it.
const jsonSchema = 1

// jsonOut is set once by main, before the handler runs, when the command line
// carries --json. The contract it switches on: one JSON object on stdout for a
// result, one on stderr for a failure, English messages whatever the configured
// language, and the exit codes of the text mode.
var jsonOut bool

// Error codes are part of the contract: a caller branches on them, never on the
// message, which is free to be reworded.
const (
	codeUsage           = "usage"
	codeUnknownCommand  = "unknown_command"
	codeJSONUnsupported = "json_unsupported"
	codeNoMatch         = "no_match"
	codeAmbiguous       = "ambiguous"
	codeRejected        = "rejected_argument"
	codeInternal        = "internal"
)

type jsonHeader struct {
	Schema int `json:"schema"`
}

type jsonError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Matches holds the candidates of an ambiguous error, so the caller can
	// choose without a second call.
	Matches []jsonMatch `json:"matches,omitempty"`
}

type jsonFailure struct {
	jsonHeader
	Error jsonError `json:"error"`
}

// jsonMatch is one ranked project. Score is the blended rank the resolver sorts
// on, not the raw frecency.
type jsonMatch struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Category string  `json:"category"`
	Score    float64 `json:"score"`
	Pinned   bool    `json:"pinned"`
	Tracked  bool    `json:"tracked"`
}

type jsonQuery struct {
	jsonHeader
	Query     []string    `json:"query"`
	Ambiguous bool        `json:"ambiguous"`
	Total     int         `json:"total"` // matches found, before --limit
	Matches   []jsonMatch `json:"matches"`
}

type jsonScan struct {
	jsonHeader
	Projects   int    `json:"projects"`
	Categories int    `json:"categories"`
	Pruned     int    `json:"pruned"`
	Warning    string `json:"warning,omitempty"`
}

type jsonClean struct {
	jsonHeader
	DryRun bool `json:"dry_run"`
	// Paths are the distinct dead folders. Removed counts the store entries that
	// went, so it exceeds len(Paths) for a folder both visited and pinned.
	Paths   []string `json:"paths"`
	Removed int      `json:"removed"`
}

type jsonPin struct {
	jsonHeader
	Name    string `json:"name"`
	Path    string `json:"path"`
	Pinned  bool   `json:"pinned"`
	Changed bool   `json:"changed"`
}

type jsonTrackResult struct {
	Path string `json:"path"`
	// Status is tracked, already_tracked, untracked, not_tracked,
	// not_a_directory or unsafe_path. The last two are failures.
	Status string `json:"status"`
}

type jsonTrack struct {
	jsonHeader
	Results []jsonTrackResult `json:"results"`
}

type jsonConfig struct {
	jsonHeader
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	// Error is set when the file cannot be parsed. hop then runs on its
	// defaults, which is what Settings holds in that case.
	Error    string        `json:"error,omitempty"`
	Settings core.Settings `json:"settings"`
}

type jsonDoctorCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

type jsonDoctorTool struct {
	Active   string   `json:"active"` // empty when none is available
	Detected []string `json:"detected"`
}

type jsonDoctorIndex struct {
	Path     string `json:"path"`
	Usable   bool   `json:"usable"`
	Projects int    `json:"projects"`
}

type jsonDoctorState struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Mode   string `json:"mode,omitempty"` // octal, absent when it could not be read
}

type jsonDoctor struct {
	jsonHeader
	Version        string            `json:"version"`
	Roots          []jsonDoctorCheck `json:"roots"`
	Binaries       []jsonDoctorCheck `json:"binaries"`
	Editor         jsonDoctorTool    `json:"editor"`
	Assistant      jsonDoctorTool    `json:"assistant"`
	InvalidActions []string          `json:"invalid_actions"`
	Index          jsonDoctorIndex   `json:"index"`
	State          []jsonDoctorState `json:"state"`
}

// takeJSONFlag returns args without --json, and whether it was there.
func takeJSONFlag(args []string) ([]string, bool) {
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a != "--json" {
			rest = append(rest, a)
		}
	}
	return rest, len(rest) != len(args)
}

// enableJSON switches the process to the JSON contract. The catalog is pinned to
// English, so an error message reads the same on every machine.
func enableJSON() {
	jsonOut = true
	i18n.SetLanguage(string(i18n.EN))
}

func header() jsonHeader { return jsonHeader{Schema: jsonSchema} }

// writeJSON prints v on one line. Every character a terminal would not print is
// written as a \u escape: encoding/json only escapes the C0 range, and the names
// hop prints can be chosen by someone else (see core.TerminalSafe), so a C1 or
// bidirectional control would otherwise reach the terminal of whoever reads the
// output. Such a character can only sit inside a string, where the escape means
// the same thing.
func writeJSON(w io.Writer, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "hop: %v\n", err)
		os.Exit(1)
	}
	var out strings.Builder
	for _, r := range strings.TrimSuffix(buf.String(), "\n") {
		switch {
		case strconv.IsPrint(r):
			out.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&out, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&out, `\u%04x`, r)
		}
	}
	_, _ = fmt.Fprintln(w, out.String())
}

// fail reports a failure in the active mode and exits. message is a catalog
// string: the text mode prints it as it is, the JSON mode drops the "hop: "
// prefix that only means something next to other programs' output.
func fail(exit int, code, message string) {
	if !jsonOut {
		fmt.Fprintln(os.Stderr, message)
		os.Exit(exit)
	}
	failJSON(exit, jsonError{Code: code, Message: message})
}

func failJSON(exit int, e jsonError) {
	e.Message = strings.TrimPrefix(e.Message, "hop: ")
	writeJSON(os.Stderr, jsonFailure{jsonHeader: header(), Error: e})
	os.Exit(exit)
}

// isAmbiguous reports whether the two best matches are too close to pick one
// without asking. It is the test that makes `hop nav` open the Hub.
func isAmbiguous(matches []core.Match, margin float64) bool {
	return len(matches) >= 2 && matches[0].Final-matches[1].Final < margin
}

// printableMatches drops the matches whose path JSON output could not carry: a
// control character is refused like everywhere else in hop, and bytes that are
// not UTF-8 would come out as a different path, one that does not exist.
func printableMatches(matches []core.Match) []core.Match {
	out := make([]core.Match, 0, len(matches))
	for _, m := range matches {
		if !core.HasControlChars(m.Project.Path) && utf8.ValidString(m.Project.Path) {
			out = append(out, m)
		}
	}
	return out
}

func toJSONMatches(matches []core.Match) []jsonMatch {
	pins := core.LoadPins().Set()
	tracked := map[string]bool{}
	for _, p := range core.LoadExtras().Paths {
		tracked[p] = true
	}
	out := make([]jsonMatch, len(matches))
	for i, m := range matches {
		out[i] = jsonMatch{
			Name:     m.Project.Name,
			Path:     m.Project.Path,
			Category: m.Project.Category,
			Score:    math.Round(m.Final*1e4) / 1e4,
			Pinned:   pins[m.Project.Path],
			Tracked:  tracked[m.Project.Path],
		}
	}
	return out
}

// printQueryJSON answers `hop query --json`: every match, best first, capped to
// limit when it is above zero. Ambiguity is judged before the cap, so --limit 1
// cannot hide the runner-up that made the answer uncertain. Without a keyword
// the output is a listing, which has nothing to be ambiguous about.
func printQueryJSON(kws []string, matches []core.Match, margin float64, limit int) {
	matches = printableMatches(matches)
	query := make([]string, 0, len(kws))
	for _, k := range kws {
		if strings.TrimSpace(k) != "" {
			query = append(query, k)
		}
	}
	if len(matches) == 0 {
		fail(1, codeNoMatch, i18n.Tf("cli.no_project", strings.Join(query, " ")))
	}
	res := jsonQuery{
		jsonHeader: header(),
		Query:      query,
		Ambiguous:  len(query) > 0 && isAmbiguous(matches, margin),
		Total:      len(matches),
	}
	if limit > 0 && limit < len(matches) {
		matches = matches[:limit]
	}
	res.Matches = toJSONMatches(matches)
	writeJSON(os.Stdout, res)
}

// printConfigJSON is the read-only half of `hop config`: unlike the editor, it
// never creates the file.
func printConfigJSON() {
	s := core.LoadSettings()
	s.Scan.Roots = nonNil(s.Scan.Roots)
	s.Scan.Ignore = nonNil(s.Scan.Ignore)
	if s.Actions.Custom == nil {
		s.Actions.Custom = []core.CustomAction{}
	}
	res := jsonConfig{jsonHeader: header(), Path: core.ConfigPath(), Settings: s}
	_, err := os.Stat(res.Path)
	res.Exists = err == nil
	if err := core.CheckConfig(); err != nil {
		res.Error = err.Error()
	}
	writeJSON(os.Stdout, res)
}

// printDoctorJSON carries the same checks as the text report, as facts: it names
// a status and leaves the fix to the caller.
func printDoctorJSON() {
	settings := core.LoadSettings()
	res := jsonDoctor{
		jsonHeader:     header(),
		Version:        version,
		Roots:          []jsonDoctorCheck{},
		Editor:         jsonDoctorTool{Active: settings.Actions.Editor, Detected: []string{}},
		Assistant:      jsonDoctorTool{Detected: nonNil(action.DetectAssistants())},
		InvalidActions: nonNil(action.InvalidCustomActions(settings.Actions.Custom)),
		Index:          jsonDoctorIndex{Path: core.IndexPath()},
	}
	for _, r := range core.ScanConfig(settings).Roots {
		fi, err := os.Stat(r)
		res.Roots = append(res.Roots, jsonDoctorCheck{Name: r, OK: err == nil && fi.IsDir()})
	}
	for _, bin := range []string{settings.Actions.Editor, "git", "tmux"} {
		_, err := exec.LookPath(bin)
		res.Binaries = append(res.Binaries, jsonDoctorCheck{Name: bin, OK: err == nil})
	}
	for _, e := range action.DetectEditors() {
		res.Editor.Detected = append(res.Editor.Detected, e.Bin)
	}
	if ai, ok := action.ResolveAssistant(settings.AI.Tool); ok {
		res.Assistant.Active = ai.Name
	}
	if idx, err := core.LoadIndex(); err == nil {
		res.Index.Usable, res.Index.Projects = true, len(idx.Projects)
	}
	for _, c := range core.CheckStatePerms() {
		st := jsonDoctorState{Path: c.Path, Status: c.Status.String()}
		if c.Status != core.StatePermAbsent && c.Status != core.StatePermUnreadable {
			st.Mode = octal(c.Mode)
		}
		res.State = append(res.State, st)
	}
	writeJSON(os.Stdout, res)
}

func octal(m fs.FileMode) string { return fmt.Sprintf("%04o", m) }

// nonNil keeps an empty list a [] in the output: a null would make every caller
// guard a field that is always a list.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
