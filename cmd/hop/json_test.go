package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philippe-desplats/hop/internal/core"
)

// frenchConfig checks that the JSON contract does not follow the language the
// user chose for the text interface.
const frenchConfig = "[ui]\nlanguage = \"fr\"\n"

// newProjectsHome is a home holding one git repository per name under ~/Projects.
// It returns the canonical projects root, the one the index stores paths under.
func newProjectsHome(t *testing.T, config string, names ...string) (hopHome, string) {
	t.Helper()
	h := newHopHome(t, config)
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(h.home, "Projects", n, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.EvalSymlinks(h.home)
	if err != nil {
		t.Fatal(err)
	}
	return h, filepath.Join(root, "Projects")
}

// decodeOne decodes raw as exactly one JSON object on one line.
func decodeOne[T any](t *testing.T, raw string) T {
	t.Helper()
	var v T
	if strings.Count(raw, "\n") != 1 || !strings.HasSuffix(raw, "\n") {
		t.Fatalf("want one line of JSON, got %q", raw)
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("not JSON: %v\n%q", err, raw)
	}
	return v
}

// wantFailure checks the failure half of the contract on one run.
func wantFailure(t *testing.T, got hopResult, exit int, code string) jsonError {
	t.Helper()
	if got.code != exit {
		t.Errorf("exit = %d, want %d\nstdout: %s\nstderr: %s", got.code, exit, got.stdout, got.stderr)
	}
	f := decodeOne[jsonFailure](t, got.stderr)
	if f.Schema != jsonSchema || f.Error.Code != code || f.Error.Message == "" {
		t.Errorf("failure = %+v, want schema %d, code %q and a message", f, jsonSchema, code)
	}
	if strings.HasPrefix(f.Error.Message, "hop") {
		t.Errorf("message must not carry the program prefix: %q", f.Error.Message)
	}
	return f.Error
}

func wantSuccess[T any](t *testing.T, got hopResult) T {
	t.Helper()
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("exit = %d, want 0 with an empty stderr\nstderr: %s", got.code, got.stderr)
	}
	return decodeOne[T](t, got.stdout)
}

func TestQueryJSON(t *testing.T) {
	t.Parallel()
	h, root := newProjectsHome(t, "", "acme-api", "globex-api", "website")

	t.Run("two equal matches are ambiguous, even capped to one", func(t *testing.T) {
		res := wantSuccess[jsonQuery](t, runHopCLI(t, h, "query", "api", "--limit", "1", "--json"))
		if !res.Ambiguous || res.Total != 2 || len(res.Matches) != 1 {
			t.Errorf("got %+v, want ambiguous, total 2, one match", res)
		}
	})
	t.Run("a single match is not ambiguous", func(t *testing.T) {
		res := wantSuccess[jsonQuery](t, runHopCLI(t, h, "query", "--json", "website"))
		if res.Schema != jsonSchema || res.Ambiguous || len(res.Matches) != 1 || res.Matches[0].Path != filepath.Join(root, "website") {
			t.Errorf("got %+v, want website alone", res)
		}
	})
	t.Run("no keyword lists everything", func(t *testing.T) {
		res := wantSuccess[jsonQuery](t, runHopCLI(t, h, "query", "--json"))
		if res.Ambiguous || res.Query == nil || len(res.Matches) != 3 {
			t.Errorf("got %+v, want 3 matches, not ambiguous, query []", res)
		}
	})
	t.Run("no match", func(t *testing.T) {
		got := runHopCLI(t, h, "query", "zzz", "--json")
		wantFailure(t, got, 1, codeNoMatch)
		if got.stdout != "" {
			t.Errorf("a failed query must leave stdout empty, got %q", got.stdout)
		}
	})
	t.Run("keywords next to --list are refused", func(t *testing.T) {
		wantFailure(t, runHopCLI(t, h, "query", "api", "--list", "--json"), 2, codeUsage)
	})
	t.Run("bad limit", func(t *testing.T) {
		wantFailure(t, runHopCLI(t, h, "query", "--json", "--limit", "0"), 2, codeUsage)
	})
}

func TestJSONErrorsStayEnglish(t *testing.T) {
	t.Parallel()
	h, _ := newProjectsHome(t, frenchConfig, "website")
	e := wantFailure(t, runHopCLI(t, h, "query", "zzz", "--json"), 1, codeNoMatch)
	if !strings.HasPrefix(e.Message, "no project for") {
		t.Errorf("message = %q, want the English one under a French config", e.Message)
	}
	if got := runHopCLI(t, h, "pin", "zzz"); !strings.Contains(got.stderr, "aucun projet") {
		t.Errorf("the text mode must keep the configured language, got %q", got.stderr)
	}
}

// TestJSONRefusedBeforeRunning holds the refusal ahead of the handler: setup
// ignores its arguments, so an unchecked --json would write a config.
func TestJSONRefusedBeforeRunning(t *testing.T) {
	t.Parallel()
	for _, sub := range []string{"setup", "import", "init", "add", "prompt"} {
		h := newHopHome(t, "")
		wantFailure(t, runHopCLI(t, h, sub, "--json"), 2, codeJSONUnsupported)
		if _, err := os.Stat(h.configFile()); !os.IsNotExist(err) {
			t.Errorf("%s --json must not write the config (stat err = %v)", sub, err)
		}
	}
	wantFailure(t, runHopCLI(t, newHopHome(t, ""), "nope", "--json"), 2, codeUnknownCommand)
}

func TestPinJSON(t *testing.T) {
	t.Parallel()
	// "web" is a prefix of "web-docs", so even its full path matches both as a
	// keyword: only the exact path rule can pin it.
	h, root := newProjectsHome(t, "", "web", "web-docs", "acme-api", "globex-api")
	if got := runHopCLI(t, h, "scan", "--json"); got.code != 0 {
		t.Fatalf("scan: %+v", got)
	}

	e := wantFailure(t, runHopCLI(t, h, "pin", "api", "--json"), 1, codeAmbiguous)
	if len(e.Matches) != 2 {
		t.Errorf("an ambiguous pin must return its candidates, got %+v", e.Matches)
	}
	q := wantSuccess[jsonQuery](t, runHopCLI(t, h, "query", "--json"))
	for _, m := range q.Matches {
		if m.Pinned {
			t.Errorf("an ambiguous pin must pin nothing, got %s", m.Path)
		}
	}

	for _, name := range []string{"web", "web-docs"} {
		path := filepath.Join(root, name)
		pin := wantSuccess[jsonPin](t, runHopCLI(t, h, "pin", path, "--json"))
		if pin.Path != path || !pin.Pinned || !pin.Changed {
			t.Errorf("pin = %+v, want %s pinned and changed", pin, path)
		}
	}
	path := filepath.Join(root, "web")
	if again := wantSuccess[jsonPin](t, runHopCLI(t, h, "pin", path, "--json")); again.Changed {
		t.Error("pinning twice must report changed = false")
	}
	if un := wantSuccess[jsonPin](t, runHopCLI(t, h, "unpin", path, "--json")); un.Pinned || !un.Changed {
		t.Errorf("unpin = %+v", un)
	}
	wantFailure(t, runHopCLI(t, h, "pin", "--json"), 2, codeUsage)
}

func TestTrackJSON(t *testing.T) {
	t.Parallel()
	h, root := newProjectsHome(t, "", "website")
	notes := filepath.Join(filepath.Dir(root), "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}

	got := runHopCLI(t, h, "track", notes, filepath.Join(root, "missing"), "--json")
	wantFailure(t, got, 1, codeRejected)
	res := decodeOne[jsonTrack](t, got.stdout)
	if len(res.Results) != 2 || res.Results[0] != (jsonTrackResult{notes, "tracked"}) || res.Results[1].Status != "not_a_directory" {
		t.Errorf("results = %+v", res.Results)
	}
	q := wantSuccess[jsonQuery](t, runHopCLI(t, h, "query", "notes", "--json"))
	if len(q.Matches) != 1 || !q.Matches[0].Tracked {
		t.Errorf("a tracked folder must be found and marked, got %+v", q.Matches)
	}
	un := wantSuccess[jsonTrack](t, runHopCLI(t, h, "untrack", notes, "--json"))
	if un.Results[0].Status != "untracked" {
		t.Errorf("results = %+v", un.Results)
	}
}

func TestCleanAndScanJSON(t *testing.T) {
	t.Parallel()
	h, root := newProjectsHome(t, "", "website", "gone")
	gone := filepath.Join(root, "gone")
	if scan := wantSuccess[jsonScan](t, runHopCLI(t, h, "scan", "--json")); scan.Projects != 2 {
		t.Errorf("scan = %+v, want 2 projects", scan)
	}
	wantSuccess[jsonPin](t, runHopCLI(t, h, "pin", gone, "--json"))
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		argv    []string
		removed int
	}{
		{[]string{"clean", "--dry-run", "--json"}, 0},
		{[]string{"clean", "--json"}, 1}, // finds the path again: the preview wrote nothing
	} {
		res := wantSuccess[jsonClean](t, runHopCLI(t, h, c.argv...))
		if len(res.Paths) != 1 || res.Paths[0] != gone || res.Removed != c.removed {
			t.Errorf("%v = %+v, want %s and %d removed", c.argv, res, gone, c.removed)
		}
	}
	if res := wantSuccess[jsonClean](t, runHopCLI(t, h, "clean", "--json")); res.Paths == nil || len(res.Paths) != 0 {
		t.Errorf("nothing left to clean must be an empty list, got %+v", res)
	}
	wantFailure(t, runHopCLI(t, h, "clean", "--dry-runn", "--json"), 2, codeUsage)
}

func TestConfigJSONIsReadOnly(t *testing.T) {
	t.Parallel()
	h := newHopHome(t, "")
	res := wantSuccess[jsonConfig](t, runHopCLI(t, h, "config", "--json"))
	if res.Exists || res.Error != "" || res.Settings.Scan.MaxDepth != 7 || res.Settings.Actions.Custom == nil {
		t.Errorf("config = %+v, want the defaults and exists = false", res)
	}
	if _, err := os.Stat(h.configFile()); !os.IsNotExist(err) {
		t.Errorf("config --json must not create the file (stat err = %v)", err)
	}

	broken := runHopCLI(t, newHopHome(t, "[scan\n"), "config", "--json")
	if res := wantSuccess[jsonConfig](t, broken); !res.Exists || res.Error == "" {
		t.Errorf("an unreadable config must say its settings are the defaults, got %+v", res)
	}
}

func TestDoctorJSON(t *testing.T) {
	t.Parallel()
	h, root := newProjectsHome(t, "", "website")
	wantSuccess[jsonScan](t, runHopCLI(t, h, "scan", "--json"))
	if err := os.Chmod(h.indexFile(), 0o666); err != nil {
		t.Fatal(err)
	}
	// U+009B is the one-character form of ESC [, which encoding/json lets through.
	planted := h.stateFile("x\u009b2Jy")
	if err := os.WriteFile(planted, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	got := runHopCLI(t, h, "doctor", "--json")
	res := wantSuccess[jsonDoctor](t, got)
	if len(res.Roots) != 1 || !res.Roots[0].OK || !res.Index.Usable || res.Index.Projects != 1 {
		t.Errorf("doctor = %+v, want the root %s and 1 indexed project", res, root)
	}
	status := map[string]jsonDoctorState{}
	for _, s := range res.State {
		status[s.Path] = s
	}
	if s := status[h.indexFile()]; s.Status != "writable_by_others" || s.Mode != "0666" {
		t.Errorf("index state = %+v", s)
	}
	if status[planted].Status != "ok" {
		t.Errorf("the escaped name must decode back to itself, got %+v", res.State)
	}
	if strings.ContainsRune(got.stdout, '\u009b') {
		t.Error("a control character must not reach stdout raw")
	}
}

func TestInitAgents(t *testing.T) {
	t.Parallel()
	h := newHopHome(t, frenchConfig)
	got := runHopCLI(t, h, "init", "agents")
	if got.code != 0 || got.stderr != "" || got.stdout != agentsGuide {
		t.Errorf("got %+v, want the guide alone", got)
	}
	// Every command the guide recommends with --json has to accept it.
	for name, cmd := range commands {
		if cmd.json && !strings.Contains(agentsGuide, "hop "+name) {
			t.Errorf("the guide does not mention `hop %s`, which answers --json", name)
		}
	}
	if got := runHopCLI(t, h, "init", "agents", "--cmd", "j"); got.code != 2 {
		t.Errorf("--cmd has no meaning for agents, exit = %d, want 2", got.code)
	}
}

func TestPrintableMatchesDropsWhatJSONCannotCarry(t *testing.T) {
	got := printableMatches([]core.Match{
		{Project: core.Project{Path: "/p/a\nb"}},
		{Project: core.Project{Path: "/p/\xff"}},
		{Project: core.Project{Path: "/p/été"}},
	})
	if len(got) != 1 || got[0].Project.Path != "/p/été" {
		t.Errorf("printableMatches = %v, want only /p/été", got)
	}
}
