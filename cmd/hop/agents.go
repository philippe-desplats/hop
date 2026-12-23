package main

// agentsGuide is what `hop init agents` prints: a block to paste into whichever
// instruction file an AI agent reads. It names no vendor, since every agent that
// can run a command can use it, and it stays in English like the JSON contract
// it documents. hop only prints it: those files belong to the user.
const agentsGuide = `## Finding local projects with hop

` + "`hop`" + ` indexes the project folders of this machine. Use it to turn a project name into a path instead of searching the disk.

- Find a project: ` + "`hop query <keyword>... --json`" + `. Keywords are ordered and each must appear in the path.
- List projects, most used first: ` + "`hop query --json --limit 20`" + `.
- Use ` + "`matches[0].path`" + ` only when ` + "`ambiguous`" + ` is false. When it is true, choose from ` + "`matches`" + ` with the context you have, add a keyword, or ask the user. Never edit files in a guessed project.
- Exit codes: 0 success, 1 failure or no match, 2 wrong usage. With ` + "`--json`" + `, a failure prints ` + "`{\"schema\":1,\"error\":{\"code\":\"...\",\"message\":\"...\"}}`" + ` on stderr. Branch on ` + "`code`" + `, not on ` + "`message`" + `.
- Read-only: ` + "`hop config --json`" + ` (settings) and ` + "`hop doctor --json`" + ` (diagnostics).
- Refresh the index when a project is missing: ` + "`hop scan --json`" + `.
- Only when the user asks for it: ` + "`hop pin`" + `, ` + "`hop unpin`" + `, ` + "`hop track`" + `, ` + "`hop untrack`" + ` and ` + "`hop clean`" + `, all with ` + "`--json`" + `. Preview a clean with ` + "`hop clean --dry-run --json`" + `. An exact path is accepted by pin and unpin.
- Do not run ` + "`hop setup`" + `, ` + "`hop import`" + ` or ` + "`hop nav`" + `, nor ` + "`hop config`" + ` without ` + "`--json`" + `: they are for a person at a terminal, and setup overwrites the configuration.
`
