# Design decisions

| Date | Decision | Source |
| --- | --- | --- |
| 2026-12-08 | Preserve the existing terminal layout during the CLI extraction. Use Humagen as the executable and workbench name. | [Wide](../../showcase/cli-split-wide.tape), [narrow](../../showcase/cli-split-narrow.tape) |
| 2026-12-08 | Reuse the prompt bar to complete local profiles and entry points. Keep the active harness in the header. | [Wide](../../showcase/workbench-profiles-wide.tape), [narrow](../../showcase/workbench-profiles-narrow.tape) |

Build the CLI. Set `HUMAGEN_CLI_BINARY` to the executable path and run the tapes with VHS from the repository root.
