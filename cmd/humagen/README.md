# Humagen CLI

Agent execution, persistent sessions, knowledge operations, and live evals from the terminal.

```bash
go install ./cmd/humagen
```

For public release assets, use the [install script](../../install.sh). Update `humagen` and `humagenctl` in place with `humagen update`, or check without installing via `humagen update --check`. Updates are verified against each release's `SHA256SUMS`.

## Workspace

```sh
humagen                           # Open the terminal on the selected server
humagen --web                     # Open the workspace console in the browser
humagen configure                 # Open workspace settings
humagen server status             # Inspect the selected server
humagen server stop               # Stop the local server humagen started
humagen context add team https://humagen.example.com --token-env TEAM_TOKEN
humagen context use team
humagen evals run smoke           # Submit the saved suite to the selected server
```

At a terminal, `humagen` installs `humagenctl`, the local server, when it is missing. A script gets the install command instead. Remote contexts need only the client.
The local server's log is `server-PORT.log` in the user cache directory, under `humagen-cli` (`%LocalAppData%\humagen-cli` on Windows). A log over 4 MiB is moved to `server-PORT.log.1` before the next start.
When another service holds the local port, `humagen` says so. Set `HUMAGEN_LOCAL_URL` to another loopback port, such as `http://127.0.0.1:8090`.

`humagen evals run SUITE` checks that the server is ready, then submits the suite and prints a short summary. Use `--format json` to print the run record as JSON. The suite name and `--format` are the only arguments it accepts. Other flags make it exit with status 2, and it names them.

A context saved with `--token-env NAME` sends the token in `NAME`. When `NAME` is unset or empty, commands that make authenticated calls warn that no token is sent. These are `server status`, `configure --show`, `configure --file` and `evals run SUITE`. A sign-in refusal then names the variable.

A bare `humagen` works on the server, so it exits with status 2 when given a flag that only local agent runs read, such as `--agents-dir`. Pass those flags to `humagen agent run` or `humagen profile run`.

## Settings

`humagen` keeps its files in `~/.config/humagen`. The local server keeps its `humagen.yaml` in the same folder. When `XDG_CONFIG_HOME` is an absolute path, the folder is `$XDG_CONFIG_HOME/humagen`. Set `HUMAGEN_HOME` to use another folder.

| File | What it holds |
| --- | --- |
| `settings.json` | Your defaults for every command. You write it, and `/config` writes its `harness` key. |
| `contexts.json` | Saved servers. `humagen context` writes it. |
| `catalog.json` | Your layer of the model catalog. |
| `agents/` | Your agent definitions. |
| `sessions/` | Sessions saved by `humagen agent run --session`. |
| `humagen.yaml` | The local server's configuration, if you want one. `humagenctl setup` writes it, and `/config` writes its sandbox. |

```json
{
  "provider": "anthropic",
  "model": "claude-sonnet-5-5",
  "embed_provider": "openai",
  "local_url": "http://127.0.0.1:9000"
}
```

| Key | Flag | Environment variable |
| --- | --- | --- |
| `provider` | `--provider` | `HUMAGEN_PROVIDER` |
| `model` | `--model` | |
| `preset` | `--preset` | `HUMAGEN_PRESET` |
| `ollama_host` | `--ollama-host` | `OLLAMA_HOST` |
| `embed_provider` | `--embed-provider` | `HUMAGEN_EMBED_PROVIDER` |
| `embed_model` | `--embed-model` | |
| `rag_db` | `--rag-db` | `HUMAGEN_RAG_DB` |
| `kg_db` | `--kg-db` | `HUMAGEN_KG_DB` |
| `local_url` | | `HUMAGEN_LOCAL_URL` |
| `harness` | `--agent`, for `harness.agent` | |

A flag wins over its environment variable, and the variable wins over `settings.json`. `preset`, `model` and `provider` are one choice: when a flag or a variable sets any of them, the file sets none of them. `embed_provider` and `embed_model` work the same way. For example, `--model claude-sonnet-5-5` ignores a saved `preset`. Set either `preset` or `model` in the file, not both, because a preset wins over a model.

Each command prints a warning for a key it does not know, and ignores that key. It ignores a file that is not valid JSON, with a warning. `humagen update` therefore still runs with a broken file. `humagen evals run` takes its provider and model only from its manifest and its own flags. Other commands use the file, including the judge of `humagen evals online`. A database URL with a password is a secret, so keep `settings.json` readable only by you (`chmod 600`).

Earlier releases kept these files in two other folders. On its first run, `humagen` moves them into `~/.config/humagen` and prints each move. Contexts and sessions come from the operating system's config folder (`~/Library/Application Support/humagen-cli` on macOS). The catalog and agent definitions come from `~/.config/humagen-cli`. A file that is already in `~/.config/humagen` stays, and its older copy is not touched. If a file or its containing folder is a symbolic link, `humagen` leaves it in place and prints the new path. When recreating a link there, use an absolute target or adjust the relative target for the new folder.

Setting `HUMAGEN_HOME` selects a separate home and disables automatic migration. To reuse earlier files in that home, copy or link them at the paths printed by the CLI. If you also set `HUMAGEN_CLI_HOME`, it still takes precedence for `contexts.json` alone.

## Terminal

Run `humagen` in a terminal to open a session on the selected server. Without a terminal, or with `--web`, it opens or prints the workspace console instead.

```sh
humagen                          # a new session; the first message starts it
humagen "triage the open issues" # start with a first message
humagen --agent researcher       # who answers a new session
humagen -c                       # continue your latest session
humagen -r th-123                # open a session by ID
humagen --context team           # use the team server for this run only
```

### First run

`humagen` asks no setup questions. When the local server is missing, `humagen` installs `humagenctl`, checks it against the release's checksums, and starts it. The server takes its defaults from your environment:

| Found | Used for |
| --- | --- |
| `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GOOGLE_API_KEY` | The model. |
| `HUMAGEN_POSTGRES_URL` | Storage. Without it, sessions end when the server stops. |
| Docker | The sandbox agents' tools run in. Without it, agents answer but their tools are off, unless `/config` has them run on this machine. |

The welcome panel says what is missing and how to add it. A `humagen.yaml` in the settings folder, which `humagenctl setup` writes, still wins. Scripts never install: they get the install command.

A new workspace has no agents, and `/agents` offers the built-in coordinator with the agents recommended with it. In a workspace whose main agent has no subagents, `/agents` offers the built-in agents for writing, analysis, code and reviews.

### One main agent

You talk to one main agent, the workspace's coordinator. It answers as plain text and brings in subagents when the work needs them. All of the work is one item above the input: the main agent on top, its subagents in a tree under it, and one line for each. A subagent's question or approval opens in the same place, so you never leave the session to answer it.

When the work is done, the item goes to your terminal's scrollback as one line for the main agent's steps, one for each subagent, and the answer. Work the main agent handed over in the background stays above the input until it ends. The server stores the session, so the console shows the same one.

### /config

`/config` shows the harness, which is how the terminal runs agents. The defaults suit every machine. A change is saved in `settings.json` under `harness`:

| Row | Key | Values |
| --- | --- | --- |
| Main agent | `agent` | An agent's name. Left out, the workspace's coordinator leads. |
| Approvals | `approvals` | `ask`, or `auto` for the workspace's approval agent. |
| Folder | `folder` | `share`, or `none` to keep your current directory from agents. |
| Agents' work | `work` | `line`, or `open` to show every step. |

**Tools run** is the local server's own setting, kept in `humagen.yaml`. By default tools run in a Docker sandbox. The other choice runs them as processes of this machine with your privileges, unprotected, so choose it for your own code only. It holds after `humagen server stop` and `humagen`, and sessions kept in memory end with that restart. A sandbox you set up in more detail in `humagen.yaml` is left alone.

The other rows open the subagents, the model's page in the console, `/context` and the workspace's settings. Approvals, folder and main agent apply from the next session. `--agent` wins over `harness.agent`, and a server that lacks that agent uses its coordinator.

### Folder

When the local server runs tools on this machine (`/config`, **Tools run**), agents work in your current directory: they read and change its files, and their tool approvals still apply. The welcome panel and the status line name the directory. With any other sandbox, and on a hosted server, agents work in the server's sandbox and never see your files. From the root or your home directory, `humagen` hands no directory to the agents.

### Keys

| Key | Does |
| --- | --- |
| `enter` | Send. `alt+enter` adds a line. |
| `@` | Complete a subagent's name. The main agent brings it in. |
| `/` | Complete a command or a skill. The commands: `/new`, `/sessions`, `/agents`, `/config`, `/approvals`, `/compact`, `/context`, `/stop`, `/web`, `/help`, `/quit`. `/context` switches this terminal to another saved server. `/compact` has a long session's older messages summarized for the agents, and you keep every message. `/sessions` lists those that need you first. After the commands come the skills of the session's project, with what each does. |
| `/name` | Start a message with a skill of the workspace, as in `/draft-plan the launch`. The agent gets the skill's instructions. `enter` or `tab` on a skill in the menu puts its name in the input and says what it takes; a name typed in full is sent. A name the server does not know is refused, and your words stay in the input. The terminal's own commands win over a skill of the same name; `$name` still reaches it. |
| `tab`, `enter` | Pick the main agent or a subagent and open or close its work. `ctrl+o` opens or closes all work. |
| `x` | Stop the picked subagent alone. The others go on, and the main agent hears what it had said. |
| `shift+tab` | Switch who decides tool calls: you, or the workspace's approval agent. |
| `esc` | Stop the session's work, or close a menu. |
| `y` / `n` | Approve or decline a tool call that waits for you, the main agent's or a subagent's. A choice takes `1`-`9`; a question takes a typed reply. |
| `ctrl+c` twice | Leave. Work on the server continues. |

The status line names the server, its storage, the approval mode and the session's tokens and cost. Memory storage is marked: its sessions end when the server stops.

Local profiles (`<name>.humagen.yml`) run on this machine with `humagen profile run`:

```bash
humagen profile init review.humagen.yml --agent repo-steward@1.2.0 --entrypoint review
humagen profile validate review.humagen.yml --agents-dir examples/agents
humagen profile run review.humagen.yml review "Review the last commit" --agents-dir examples/agents
```

## Agent runs and sessions

Each `humagen agent run` invocation streams one turn and exits. Pass a definition name, or `-` to use the configured model directly:

```bash
humagen agent run - "What is retrieval-augmented generation?"
humagen agent run - --provider ollama "Explain transformers"
echo "Explain transformers" | humagen agent run -
humagen agent run assistant --agents-dir examples/agents "What does go.mod declare?"
humagen agent run repo-steward@^1 --session review --trace "Review this repository"
humagen agent run repo-steward@^1 --session review --trace "Explain your first finding"
humagen agent run - --rag-db "$HUMAGEN_RAG_DB" "What does the paper say about attention?"
```

Without `--session`, conversation state is ephemeral. With `--session ID`, a missing session is created and an existing one is restored. IDs contain 1-128 letters, digits, hyphens or underscores and start with a letter or digit. Files live in `~/.config/humagen/sessions` (see [Settings](#settings)); `--sessions-dir` overrides it. Session files have mode 0600 and are replaced atomically. A lock prevents concurrent turns on the same session. After a process is killed, remove its `.json.lock` file only after confirming no process is still using that session.

Definition sessions require the same resolved definition digest on subsequent turns, including its resolved sub-agents. Use a new ID after changing the definition. Ad hoc sessions can be continued with different model and tool flags. A failed turn saves any conversation state the SDK committed, so partial history is preserved.

`--trace` writes JSON lines to stderr: the loaded definition and digest, tool names, whether a session was restored and its message count, provider routes, tool execution and citation events, and session saves. It does not dump tool arguments, results or conversation text. Answers stay on stdout. The default `--template minimal` omits progress; `--template detailed` explicitly includes reasoning and tool details in the rendered output.

### JSON output

`--format json` writes wire version 2 event envelopes to stdout; trace events remain on stderr. Stdin is read as one complete prompt per invocation.

```bash
humagen agent run - --format json "Summarize RFC 9110" | jq -j 'select(.kind=="part.delta") | .data.text // empty'
```

### Built-in tools

`--tools` picks the [harness toolset](https://github.com/urmzd/humagen-sdk/blob/main/docs/guides/harness-tools.md), confined to `--workspace` (default `.`):

| Value | Tools |
|---|---|
| `none` | None. The default for ad hoc `agent run`. |
| `readonly` | `read_file`, `list_dir`, `glob`, `grep`, scratch tools. |
| `harness` | Adds `write_file`, `edit_file`, `execute_code`, and `fetch_url` |
| a group list | Any of `read`, `write`, `exec`, `web`, such as `read,exec` |

`execute_code` runs in a `--sandbox subprocess` (default) or `docker` sandbox with `--exec-network deny` (default) or `allow`.

### Tool approval

Tools that change data (`write_file`, `edit_file`, `execute_code`, `rag_update`, `rag_delete`, `kg_ingest`) require approval before they run.

| Command | How approval works |
|---|---|
| `humagen agent run -` | Cannot prompt. `--approve=deny` (default) rejects the call and tells the model why; `--approve=allow` runs it. |

## Serve

`humagen serve` runs the agent behind a small HTTP API. Each session owns a conversation tree; each turn streams Server-Sent Events whose `id` is the envelope `seq`, whose `event` is its `kind`, and whose `data` is the same versioned envelope `--format json` prints. Sub-agent events are flattened: the envelope `path` lists the tool call IDs that lead to the run that emitted them.

```bash
humagen serve --tools fs,fetch --workspace .            # listens on 127.0.0.1:8787

sid=$(curl -s -XPOST -H 'Content-Type: application/json' -d '{}' localhost:8787/v1/sessions | jq -r .session_id)
tid=$(curl -s -XPOST -H 'Content-Type: application/json' -d '{"parts":[{"type":"text","text":"List the Go files"}]}' \
  localhost:8787/v1/sessions/$sid/turns | jq -r .turn_id)
curl -N localhost:8787/v1/sessions/$sid/turns/$tid/events

# Media: upload it, then send its ref.
ref=$(curl -s -XPOST -H 'Content-Type: image/png' --data-binary @chart.png \
  "localhost:8787/v1/sessions/$sid/artifacts?filename=chart.png" | jq -r .ref)
curl -s -XPOST -H 'Content-Type: application/json' localhost:8787/v1/sessions/$sid/turns -d '{"parts":[
  {"type":"text","text":"What does this chart show?"},
  {"type":"image","source":{"media_type":"image/png","ref":"'$ref'"}}]}'
```

| Method | Path | Purpose |
|---|---|---|
| POST | `/v1/sessions` | Create a session: `{session_id}`. `429` at the session limit. |
| DELETE | `/v1/sessions/{sid}` | Cancel the running turn and drop the session |
| POST | `/v1/sessions/{sid}/artifacts` | Upload media; the body is the bytes and `Content-Type` their media type (`?media_type=` overrides it, `?filename=` names it): `201 {ref, sha256, size, media_type, filename, url}`. `413` over `--max-upload` (32 MiB), `507` over `--artifact-budget` (256 MiB per session) or `--artifact-total-budget` (512 MiB server-wide). |
| GET | `/v1/sessions/{sid}/artifacts/{sha256}` | The bytes, served as an attachment |
| POST | `/v1/sessions/{sid}/turns` | `{parts}` starts a turn: `202 {turn_id}`. `409` while another turn in the session runs; `429` after `--max-turns` or when retained history is full. `{message}` (text only) is deprecated and still accepted. |
| GET | `/v1/sessions/{sid}/turns/{tid}/events` | SSE stream. `Last-Event-ID` (or `?after=`) resumes after that seq. Ends after the turn's last event. `410 {oldest_seq}` when the next event is no longer kept (see below). `?wire=1` or `Accept: application/vnd.humagen.events+json;v=1` selects wire version 1; `?format=agui` selects AG-UI events. |
| POST | `/v1/sessions/{sid}/turns/{tid}/interrupts/{tool_call_id}` | `{approved, message, modified_args, grant}` answers a `marker` event. An optional `grant` (`scope`: `once`, `tool`, `args` or `session`; `match`; `expires_at`) approves later calls it covers for the rest of the session. An invalid, expired, or refused grant is a `400`. A sub-agent's call id contains `/` (`<delegation id>/<child id>`); send it as-is or percent-encoded. `404` when nothing is pending for that call. |
| POST | `/v1/sessions/{sid}/turns/{tid}/cancel` | Cancel the turn |
| GET | `/v1/sessions/{sid}/turns/{tid}` | `{done, last_seq, error}` |
| GET | `/v1/sessions/{sid}/tree` | The conversation tree as JSON |

A turn's `parts` use the shared part codec: `{"type":"text","text":...}` and media parts (`image`, `audio`, `video`, `document`, `file`) whose `source` holds `media_type` and one of `data` (base64, at most 256 KiB per part), an `https` `uri`, or the `ref` of an upload to the same session. A refused body is a `400` (`413` for inline data over the limit) with a `code`:

| Code | Cause |
|---|---|
| `vendor_file_refused` | The source names a vendor file ID (`files`). Those belong to the server's provider accounts, so clients never send them. |
| `uri_scheme_refused` | A `uri` that is not `https`, such as `file://` or `gs://`. |
| `artifact_not_found` | A `ref` this session does not hold. |
| `part_kind_refused` | A part other than text or media, such as a `tool_result`. |
| `inline_too_large` | Inline `data` over 256 KiB, or a body over 1 MiB. Upload it instead. |
| `bad_body` | Malformed JSON, an unknown part type, or no content. |

Events use wire version 2 (`part.start`, `part.delta`, `part.end`), and the `Humagen-Wire-Version` response header names the version. A version 1 client gets `text.*`, `reasoning.*` and `tool.call.*` events; output with no version 1 form, such as produced images and refusals, arrives as an `error` event with code `wire_unrepresentable`. Media over 256 KiB in a run's output (a tool's image, a produced image) is stored in the session's artifacts and sent as its `ref` (in version 1, as its `uri`); download it from `/v1/sessions/{sid}/artifacts/{sha256}`. In the AG-UI stream, media and refusals are `CUSTOM` events named `humagen.media` (with a `url`) and `humagen.refusal`.

Retained conversation and replay state is bounded independently of artifacts. By default, one session may retain 32 MiB of cumulative request/event history, 16 MiB of replay events, and 128 successful turns; all sessions share a 256 MiB history-and-replay budget. Old replay events are evicted first and produce the same `410` or `gap` recovery flow described above. Delete the session or wait for its idle expiry to release all of its reservations.

Each turn keeps its most recent 10000 events for replay. When a client asks for events older than that, the request fails with `410 Gone` and `oldest_seq`, and a stream that falls that far behind ends with a `gap` event carrying `oldest_seq`. Refetch the turn and the tree, then resume with `Last-Event-ID: <oldest_seq - 1>`.

A session with no running turn is dropped after `--idle-ttl` (default 1h). A running turn keeps its session alive.

Safety rules:

- **Localhost by default.** Binding to a non-loopback address requires `--token` or `HUMAGEN_SERVE_TOKEN`, sent as `Authorization: Bearer <token>`. Without a token, requests whose `Host` is not a loopback name are refused.
- **JSON-only POSTs.** Every POST must send `Content-Type: application/json`, which a cross-site form cannot do without a CORS preflight the server never grants. An upload sends its media type instead, which may not be one a form can send (`text/plain`, `multipart/form-data`, `application/x-www-form-urlencoded`).
- **Client media is checked.** Vendor file IDs and non-`https` URIs are refused, and a `ref` resolves only within its session. Downloads are attachments with `nosniff` and a sandbox CSP, never rendered in the server's origin.
- **Grants are explicit.** Only a client's approval creates a grant, it never covers a destructive tool, and `--deny-after N` stops asking about a tool after N denials in a session. See [approval policy and grants](https://github.com/urmzd/humagen-sdk/blob/main/docs/guides/approval-policy.md).
- **No silent approvals.** `approved` must be present. A pending approval that gets no decision within `--approval-timeout` (default 10m) is denied, including when the client disconnected.

### Tool packs

`--tools` adds opt-in packs to `serve`:

| Pack | Tools | Notes |
|---|---|---|
| `fs` | `read`, `list`, `glob`, `grep` | Needs `--workspace` |
| `fs-write` | `fs` plus `write`, `edit` | Both require approval |
| `fetch` | `fetch` | Private and metadata addresses refused |
| `bash` | `bash` | Requires approval. `--bash-network deny` (default) needs `sandbox-exec` or `unshare`; `--bash-network allow` runs without network isolation |

## Knowledge: documents

`knowledge` defaults to `--backend rag`. Search and ingest also support `--backend kg`; show, sync and delete are RAG-only. Graph inspection always uses KG. Unsupported backend/flag combinations fail before opening the database. Existing `HUMAGEN_RAG_DB` and `HUMAGEN_KG_DB` variables select each backend’s database.

Results are printed as indented JSON. Pass `--format json` for the plain JSON renderer (no header or styling), suitable for scripting.

Ingest and search use the same embedding provider (`--embed-provider`, defaulting to the LLM provider) and retrieve by vector similarity, so a search finds documents ingested by an earlier run. Use the same embedding settings for both.

```bash
humagen knowledge ingest --db "$HUMAGEN_RAG_DB" --file paper.pdf --mime application/pdf
humagen knowledge sync --db "$HUMAGEN_RAG_DB" --dir docs --include '**/*.md' --exclude 'drafts/**' --prune
humagen knowledge search --db "$HUMAGEN_RAG_DB" --query "attention mechanism"
humagen knowledge show --db "$HUMAGEN_RAG_DB" --uuid <variant-uuid>
humagen knowledge delete --db "$HUMAGEN_RAG_DB" --uuid <doc-uuid>
```

`knowledge sync` walks `--dir` and ingests new files, replaces changed ones in place, and with `--prune` deletes documents of files that no longer exist. It skips `.git`, `.hg`, `.svn`, `node_modules`, dot paths, secret file names (`.env*`, `*.pem`, `*.key`, `id_rsa*` and similar), and paths in `.gitignore` or `.humagenignore`. `--include-hidden`, `--include-tool-dirs`, `--allow-secret-names` and `--no-ignore-files` turn those off; `--include` and `--exclude` add doublestar globs relative to `--dir`. The output lists skipped paths with a count per reason, and skipped paths are never pruned.

## Knowledge: graph

`knowledge ingest --backend kg` extracts entities and relations with the LLM selected by `--provider`/`--model` and embeds them with the embedding provider. Search uses the embedding provider; graph export and neighbors need only the database.

```bash
humagen knowledge ingest --backend kg --db "$HUMAGEN_KG_DB" --name "meeting" --text "Alice presented the roadmap."
humagen knowledge search --backend kg --db "$HUMAGEN_KG_DB" --query "Who presented?"
humagen knowledge graph export  --db "$HUMAGEN_KG_DB" --limit 50
humagen knowledge graph neighbors   --db "$HUMAGEN_KG_DB" --id <entity-uuid> --depth 2
```

## Live Evals

Run a multi-turn eval corpus against any OpenAI-compatible API or an SDK provider (see [eval/harness](https://github.com/urmzd/humagen-sdk/blob/main/eval/harness/README.md)):

```bash
humagen evals init evals                          # scaffold a sample corpus and humagen.eval.json
humagen evals validate evals                      # check the manifest and corpus offline
humagen evals run --manifest evals/humagen.eval.json --dry-run   # preflight and print the plan
humagen evals run --manifest evals/humagen.eval.json             # --experiments-dir is optional with a manifest
humagen evals run --experiments-dir evals --model gpt-6-luna --flows base --force
humagen evals run --experiments-dir evals --store eval-results --suite docs   # also record the run for humagen evals list/show
humagen evals run --manifest evals/humagen.eval.json --store eval-results --resume <run-id>
humagen evals run --manifest evals/humagen.eval.json --concurrency 4 --assert 'aggregate:latency_ms<=2000'
humagen evals list --store eval-results [--suite S] [--limit N]
humagen evals show <run-id> --store eval-results
humagen evals compare <run-id> --store eval-results            # regression gate against the previous succeeded run
humagen evals compare --suite pr-42 --baseline-suite main --store eval-results --format markdown --output compare.md
humagen evals list --store postgres://user:pass@host/db --tenant acme   # a PostgreSQL results store
humagen evals online --store postgres://user:pass@host/db --since 24h --rate 0.1 --scorer tool_success_rate
humagen evals online --store postgres://user:pass@host/db --watch --scorer tool_success_rate
humagen evals scorers
```

`runs`, `show` and `scorers` accept `--format json`. `compare` accepts `--format human|markdown|junit|json`.

The API key is chosen by the host the request goes to, never by the first variable that happens to be set: `--api-key`, then the variable the manifest names with `api_key_env` (only the host's own variable or a `HUMAGEN_EVAL_*` variable), then `HUMAGEN_EVAL_API_KEY`, then the host's own key (`OPENAI_API_KEY` for api.openai.com, `GEMINI_API_KEY` or `GOOGLE_API_KEY` for Gemini, `GROQ_API_KEY`, `OPENROUTER_API_KEY`, `MISTRAL_API_KEY`, `GITHUB_TOKEN` for GitHub Models). The base URL comes from `--api-base`, the manifest, `HUMAGEN_EVAL_API_BASE`, or `OPENAI_BASE_URL`. A base URL from the manifest receives only `--api-key` or the host's own variable; confirm it with `--api-base` to send it `HUMAGEN_EVAL_API_KEY` or a `HUMAGEN_EVAL_*` variable.

Each script gets an `outputs/` directory and a `metrics.json`. `--continue-on-error` (default true) keeps running after a failed experiment, writes `<experiment>/error.json`, and exits non-zero with all failures joined. A script or edit turn whose request fails on infrastructure (a rate limit, an outage, a timeout, bad credentials, an unreachable endpoint, or cancellation) is inconclusive rather than failed, since the model never answered.

| Exit status | `humagen evals run` (local corpus) | `humagen evals run SUITE` (server suite) | `humagen evals compare` | `humagen evals trace run` |
| --- | --- | --- | --- | --- |
| 0 | every script ran and every assertion held, with at most `--max-inconclusive` of the scripts inconclusive | the server accepted the run; the suite's result is on the server | no metric regressed | every check passed |
| 1 | a script failed for another reason, or a measured result violated an assertion | the server is not running, cannot be reached, is not ready, asks for sign-in, or refused the run | a metric regressed, or the candidate failed its `--assert` gate | a check failed, or the run failed for another reason, such as a tool call with no recorded result |
| 2 | the manifest, corpus or flags are invalid (`humagen evals validate` uses the same code) | a flag other than `--format` is set, or `--format` is neither `human` nor `json` | invalid flags, or the baseline is the candidate | the case, its checks or its retrieval context are invalid, or the case has no checks |
| 3 | nothing failed for real, but more than `--max-inconclusive` (default 0) of the scripts were inconclusive or the gate was; rerun it, for example with `--resume` | not used | inconclusive: a metric had fewer than `--min-cases` paired cases, only one run measured it, or the candidate's gate was inconclusive | inconclusive: the model did not answer because of infrastructure; rerun it |

A bare `humagen` uses status 2 for a harness flag it does not read, as for invalid flags above.

Errors are printed once, as `error: <msg>`. `humagen evals compare` pairs the cases both runs measured, checks each metric's pass rate (gated metrics) or mean, and fails when a drop beyond `--max-regression` (or a per-metric `--threshold`) is significant at `--significance`. Its flags, report formats and a GitHub Actions recipe are in [Regression Gate in CI](https://github.com/urmzd/humagen-sdk/blob/main/eval/README.md#regression-gate-in-ci).

## Presets and the Catalog

Model capabilities and named presets come from the model catalog: the embedded default, then `~/.config/humagen/catalog.json`, then `.humagen/catalog.json` in the project, then `HUMAGEN_CATALOG`, then each `--catalog` (a path, `file://` or `https://` URL).

| Flag | Env | Effect |
| --- | --- | --- |
| `--preset` | `HUMAGEN_PRESET` | Run a catalog preset: an ordered chain whose entries each carry their own options. |
| `--model` | | A one-entry chain from the catalog's model defaults; the provider comes from `--provider` or is inferred from the model. |
| `--provider` | `HUMAGEN_PROVIDER` | The adapter to use: `anthropic`, `openai`, `google`, `vertex` (Google models through Vertex AI) or `ollama` (open-weight models on a local Ollama runtime). Without `--model`, run the preset of that name. |
| `--catalog` | `HUMAGEN_CATALOG` | Add a catalog layer (repeatable). |

```bash
humagen catalog show                    # the preset that would run, with option origins and hashes
humagen catalog explain default --dials '{"reasoning":{"depth":"high"}}'  # each entry's dial decisions and raw options
humagen catalog validate --strict       # exit 1 on errors, or warnings with --strict
humagen catalog layers                  # which files were merged, and whether each is trusted
humagen catalog export                  # the merged catalog as canonical JSON
humagen catalog schema                  # the JSON Schema of the file format
humagen catalog migrate my-catalog.json --write   # convert a version 1 layer to version 2 in place
```

A project catalog is checked against an allowlist: it may not set `base_url`, `api_key_env`, a server tool's `mcp_server`, `routing.failover_on_content_filter`, `routing.failover_on_auth`, `inherit_default` or `dials` unless `HUMAGEN_TRUST_PROJECT_CATALOG=1` is set or the file is also named with `--catalog` (then it is loaded once, as that flag's layer). See [model catalog and presets](https://github.com/urmzd/humagen-sdk/blob/main/docs/reference/catalog.md).

## Stored Trees

Node messages written by earlier releases are read on the fly. `humagen tree migrate` counts them and, with `--write`, rewrites them in the current format. The target is a PostgreSQL URL (every conversation), a tree JSON document or a file WAL. Nothing writes the older format and there is no way back, so take a snapshot first, and stop writers of a WAL while it is rewritten.

```bash
humagen tree migrate "$DATABASE_URL"            # count older messages
humagen tree migrate "$DATABASE_URL" --write    # rewrite them
```

## Agent Definitions

An agent definition is a Markdown file with YAML frontmatter: `*.agent.md`, or any `.md` file in a directory named `agents`. Directories are searched lowest precedence first: `~/.config/humagen/agents`, the project's `.humagen/agents`, then each `--agents-dir`.

```bash
humagen agent list                        # every definition, highest version first
humagen agent show repo-steward@^1        # source, digests, sub-agents, skill hashes, the file
humagen agent validate [PATH...]          # offline checks; exit 2 when anything is invalid
humagen agent schema                      # JSON Schema of the frontmatter
humagen agent run --agent assistant "question"  # also serve (one pinned agent per session)
```

| Flag | Effect |
| --- | --- |
| `--agent` | On `agent run` and `serve`: run a definition, `NAME` or `NAME@RANGE`. `--preset`, `--model` and `--provider` override its model; `--tools` and `--system` cannot be combined with it. |
| `--agents-dir` | Add a directory of definitions (repeatable). |
| `--mcp-config` | MCP configuration file whose servers a definition's `tools.mcp` may name. |
| `--agents-reload` | On `serve --agent`: reload the definitions this often, so new sessions see edits. |

A project's `.humagen/agents` is untrusted unless `HUMAGEN_TRUST_PROJECT_AGENTS=1` or it is named with `--agents-dir`: it may not connect to MCP servers, use memory, loosen approvals, or use the `exec` and `web` harness groups. See [agent definitions](https://github.com/urmzd/humagen-sdk/blob/main/docs/guides/agent-definitions.md).

## Harnesses and ACP

Run a definition inside another harness or editor. See [MCP server setup](../humagen-mcp/README.md).

```bash
humagen export claude --agent reviewer --dry-run   # also codex, gemini, opencode, cursor, skills; --user for user-level files
humagen import --dry-run                           # Claude Code and Codex skills and Cursor rules into .agents/skills
humagen launch codex --agent reviewer -- exec "review the last commit"
humagen acp --agent reviewer --sessions-dir ~/.local/state/humagen-cli/acp   # ACP agent over stdio for Zed, JetBrains, Neovim, Emacs
humagen approvals list                             # approvals held for MCP clients without elicitation
humagen approvals approve TOKEN --grant tool
```

## Provider Auto-Detection

`--provider` names a SDK adapter, not always a model vendor: `ollama` is a local runtime that serves open-weight models such as qwen3.5:4b. See [vendors, runtimes and adapters](https://github.com/urmzd/humagen-sdk/blob/main/docs/architecture/concepts.md#vendors-runtimes-and-adapters).

Without `--preset`, `--model` or `--provider`, the CLI runs one vendor: the first entry of the catalog's `default_preset` that can serve. The shipped order is Anthropic, OpenAI, Google (whichever key is set first), then a local Ollama server: it runs `qwen3.5:4b` when that is pulled, else another pulled chat model. With none available, it tells you to set `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` (or a Google key), to start Ollama, or, when Ollama runs with no chat model, to run `ollama pull qwen3.5:4b`. `--provider ollama` uses the same rule; `--model` names the model exactly. Cross-vendor failover is opt-in: pass `--preset default`. Each vendor's preset runs its cheapest current model (claude-haiku-5-5, gpt-6-luna, gemini-3.1-flash-lite); `--preset anthropic-quality`, `openai-quality` or `google-quality` runs the mid tier. For Vertex AI, set `GOOGLE_GENAI_USE_VERTEXAI=true` and `GOOGLE_CLOUD_PROJECT` (and optionally `GOOGLE_CLOUD_LOCATION`, default `global`), or pass `--provider vertex`; it authenticates with Application Default Credentials. `--base-url` applies to the selected adapter's entries; on a multi-vendor preset add `--provider`.

> **Note:** Anthropic has no embedding API. With `--provider anthropic` plus RAG/KG
> features, also pass `--embed-provider` (openai, google, or ollama) and that
> provider's key.

## Related

- [`humagen-mcp`](../humagen-mcp/README.md): expose SDK tools to Claude Code, Codex, and other MCP clients
- [`agent`](https://github.com/urmzd/humagen-sdk/blob/main/agent/README.md): the agent runtime
- [Root README](../../README.md): project overview and installation

### Recorded eval cases

Import one run's journal as a JSON array of event envelopes. `import` and `fork` write the case file to standard output as JSON whatever `--format` says. `history` and `run` write a summary, or JSON with `--format json`.

```sh
humagen evals trace import journal.json --run run-1 --case lookup --input 'Find the ticket' --check contains=T-1 > case.json
humagen evals trace history case.json 2
humagen evals trace fork case.json 2 --result 'Ticket closed' --check not_contains=open > branch.json
humagen --provider ollama evals trace run branch.json
```

Call numbers start at one. History at zero shows the initial observation. State contains only keys with recorded effects.
A fork presents the edited tool history to the selected model. The calls recorded after the edited call are discarded. A tool call the model makes after the edit has no recorded result, so the run fails with "no matching recorded tool result".
`--check KIND=VALUE` adds a check on the answer, and you can give it more than once. On `fork`, it adds to the checks the case already has. The kinds are `contains` and `not_contains` (case is ignored), `matches` (a regular expression), `equals` (surrounding space is ignored) and `within_ms` (a time limit in milliseconds). A case has at most 10 checks, as on the hosted platform.
`import` refuses a run that used retrieval, shown by a citation or loaded-context event. A journal does not hold the exact context, so the case cannot replay it. `run` refuses a case that needs retrieval context it does not carry.
`run` applies the case's checks to the answer and reports each check. It refuses a case with no checks, because that case could never fail. Its exit status is in the table under [Live Evals](#live-evals).
