# Design decisions

| Date | Decision | Source |
| --- | --- | --- |
| 2026-12-08 | Preserve the existing terminal layout during the CLI extraction. Use Humagen as the executable and workbench name. | [Wide](../../showcase/cli-split-wide.tape), [narrow](../../showcase/cli-split-narrow.tape) |
| 2026-12-08 | Reuse the prompt bar to complete local profiles and entry points. Keep the active harness in the header. | [Wide](../../showcase/workbench-profiles-wide.tape), [narrow](../../showcase/workbench-profiles-narrow.tape) |
| 2026-12-10 | Bare `humagen` opens a terminal on server sessions, local or hosted ("cli -> server -> sdk"). It replaces the in-process workbench. Coding terminals (Claude Code, Codex) supply the principles: inline scrollback, one input with `/` and `@` completion, a status line, esc to stop, shift+tab for the approval mode. Humagen keeps its own palette and names. | [Terminal](../../internal/sessionui), [wide](../../showcase/terminal-wide.tape), [narrow](../../showcase/terminal-narrow.tape), [approval](../../showcase/terminal-approval.tape) |
| 2026-12-10 | The Humagen mark is drawn in block characters on the welcome panel. Its thinking motion becomes a braille spinner in which the larger square goes round clockwise. Agents use their console hues. | [Style](../../internal/sessionui/style.go) |

Build the CLI. Set `HUMAGEN_CLI_BINARY` to the executable path and run the tapes with VHS from the repository root.

The terminal tapes need a Humagen server with a model provider. Add it as a context in a scratch home, set `HUMAGEN_TAPE_HOME` to that home, and run `showcase/terminal-wide.tape`, `showcase/terminal-narrow.tape` and `showcase/terminal-approval.tape`. The captures in `showcase/terminal/` came from a local `humagenctl serve -auth dev -state memory` with an Anthropic provider and two added agents, `researcher` and `writer`.
