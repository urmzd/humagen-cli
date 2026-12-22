# humagen-mcp

The MCP server exposes Humagen SDK tool packs and can expose a Humagen agent. It uses the [Model Context Protocol](https://modelcontextprotocol.io/) over stdio or streamable HTTP with bearer authentication.

From the Humagen CLI checkout, install the MCP server with Go:

```bash
go install ./cmd/humagen-mcp
```

To install the checksum-verified release binary from the checkout, run the installer. It uses an authenticated GitHub CLI when available and otherwise downloads public assets with `curl`.

```bash
BIN=humagen-mcp bash install.sh
```

## Usage

```bash
# Expose research tools (web search + file ops + KG)
humagen-mcp --tools research --searxng-url http://localhost:8888 --db "$HUMAGEN_DB"

# Expose only KG tools
humagen-mcp --tools kg --db "$HUMAGEN_DB"

# Expose the eval scorers, and health checks of the servers in an MCP config file
humagen-mcp --tools eval,mcp --mcp-config ~/.config/humagen/mcp.json

# Expose everything
humagen-mcp --tools all --db "$HUMAGEN_DB" --searxng-url http://localhost:8888

# Expose a humagen agent as one tool, and nothing else
humagen-mcp --tools none --agent anthropic/claude-haiku-5-5 --agent-system "You are a careful researcher."
```

### Streamable HTTP

```bash
export HUMAGEN_MCP_TOKEN="$(openssl rand -hex 32)"

# Loopback only, plain HTTP
humagen-mcp --transport http --tools research,eval --addr 127.0.0.1:8765

# Any interface, with TLS and tokens from a file
humagen-mcp --transport http --addr :8443 --tls-cert cert.pem --tls-key key.pem --token-file /etc/humagen-mcp/tokens

# Behind a TLS-terminating proxy
humagen-mcp --transport http --addr :8765 --allow-insecure-bind
```

The endpoint is `http://<addr>/mcp`; `--path` changes the path. Every request needs `Authorization: Bearer <token>`, and anything else gets 401.

- **Tokens**: `$HUMAGEN_MCP_TOKEN` holds one or more tokens, comma-separated; `--token-env` names another variable. `--token-file` adds one token per line, skipping blank lines and `#` comments. Each token must be at least 16 characters, and the server does not start without one.
- **Rate limit**: each token has its own bucket of `--rate-burst` requests (default 20), refilled at `--rate-limit` requests per second (default 5). A request over the limit gets 429 with `Retry-After`.
- **Bind**: plain HTTP is refused on any address other than loopback. Serve TLS with `--tls-cert` and `--tls-key`, or pass `--allow-insecure-bind` when a TLS-terminating proxy is in front.
- **Sessions**: a session is bound to the token that opened it and closes after 30 minutes idle. A request body over 4 MiB is rejected, and the SDK's DNS rebinding and cross-origin protections stay on.

Approval works over HTTP as over stdio: the elicitation request reaches the client within the session.
The server negotiates MCP protocol `2025-11-25` or older. Protocol `2026-07-28` forbids the server from eliciting while a call runs, which approval needs.

## Flags

| Flag | Env | Description |
|------|-----|-------------|
| `--tools` | | Comma-separated tool packs: `research`, `kg`, `eval`, `mcp`, `all`, `none` (default: `all`) |
| `--db` | `HUMAGEN_DB` | PostgreSQL DSN for KG tools |
| `--searxng-url` | `SEARXNG_URL` | SearXNG base URL for web search |
| `--root` | | Root directory for file search/read (default: `.`) |
| `--read-only` | | Omit mutating pack tools and reject or deny mutating tools in agent definitions |
| `--approval` | | How marked tools run: `elicit` (default), `host`, or `deny` |
| `--mcp-config` | | MCP configuration file (`mcpServers`) for the `mcp` pack |
| `--agent` | | Agent definition in `--agents-dir` (`NAME` or `NAME@RANGE`), or a catalog preset or `provider/model`, to expose as the agent tool |
| `--agents-dir` | | Directory of agent definitions `--agent` may name |
| `--agent-catalog` | | Catalog file for `--agent` (default: the embedded catalog) |
| `--agent-tool` | | Name of the agent tool (default: `humagen_agent`) |
| `--agent-description` | | Description of the agent tool |
| `--agent-system` | | System prompt of the agent |
| `--agent-schema` | | JSON object schema file; the agent then returns a structured result |
| `--agent-max-iter` | | Most model turns per agent call (default: 10) |
| `--agent-timeout` | | Time limit of one agent call (default: `5m`) |
| `--approvals-dir` | `HUMAGEN_APPROVALS_DIR` | Where held approvals wait for `humagen approvals` (default: `~/.local/state/humagen-cli/approvals`) |
| `--approval-timeout` | | How long a held approval waits for a decision before its run ends (default: `15m`) |
| `--approval-wait` | | How long one resume call waits for a decision (default: `30s`) |
| `--transport` | | `stdio` (default) or `http` |
| `--addr` | | HTTP listen address (default: `127.0.0.1:8765`) |
| `--path` | | HTTP endpoint path (default: `/mcp`) |
| `--token-env` | | Variable holding the bearer tokens (default: `HUMAGEN_MCP_TOKEN`) |
| `--token-file` | | File of bearer tokens, one per line |
| `--tls-cert`, `--tls-key` | | Serve HTTPS with this certificate and key |
| `--allow-insecure-bind` | | Allow plain HTTP on a non-loopback address |
| `--rate-limit`, `--rate-burst` | | Per-token request rate and burst (default: 5 per second, 20) |

An unknown pack name is an error. A selected pack whose dependency is missing is skipped: `kg` without `--db`, `mcp` without `--mcp-config`.

## Approval and annotations

`store_knowledge` and `kg_ingest` write to the knowledge graph, so the SDK marks them for human approval.
Inside a humagen agent the loop pauses for that approval. Over MCP the server enforces it, according to `--approval`.
The server treats a marker of any kind, such as `audit` or `rate_limit`, as needing approval, because it has no agent loop to resolve the marker otherwise.

| Mode | Behavior |
|------|----------|
| `elicit` | Asks the user through MCP elicitation and runs the tool only on an explicit yes. A direct call from a client without elicitation gets a refusal that names the other modes; a call the agent tool makes is held for `humagen approvals` (see below). |
| `host` | Runs the tool and relies on the client's own per-tool permission prompt. |
| `deny` | Refuses every marked tool. |

Every tool is published with MCP annotations. Read-only tools such as `read_file` carry `readOnlyHint`, and marked tools carry `destructiveHint`, so a client can decide which calls to confirm.
Use `--read-only` to omit direct mutating pack tools, reject definitions that request write or exec harness groups, and deny non-read calls from definition-backed agents.

## Tool Packs

| Pack | Tools | Needs |
|------|-------|-------|
| `research` | `web_search`, `file_search`, `read_file`, `search_knowledge`, `store_knowledge`, `get_knowledge_graph` | `--searxng-url` for `web_search`, `--db` for the knowledge tools |
| `kg` | `kg_search`, `kg_ingest` | `--db` |
| `eval` | `eval_run`, `eval_compare` | nothing |
| `mcp` | `mcp_probe`, `mcp_catalog` | `--mcp-config` |

See [`tools/research`](https://github.com/urmzd/humagen-sdk/blob/main/tools/research/README.md) for the research tools.

`eval_run` scores outputs you pass in with the SDK's deterministic scorers (`exact_match`, `token_f1`, `contains`, `regex_count`, `json_schema` and the others in `eval.DefaultRegistry`) and returns per-case scores and the aggregate. `eval_compare` scores a baseline and a candidate set with the same scorers and returns the paired comparison: per-metric deltas with intervals and the cases that improved or regressed. Neither calls a model or writes anything.

```json
{
  "cases": [{"id": "fr", "output": "Paris", "ground_truth": "Paris"}],
  "scorers": [{"kind": "exact_match"}, {"kind": "contains", "params": {"substrings": ["Paris"]}}]
}
```

`mcp_probe` connects to configured servers, lists their tools and reports `ok`, `unreachable`, `auth_rejected`, `blocked`, `timeout` or `protocol` for each. `mcp_catalog` returns one server's tools exactly as advertised, with a fingerprint per tool. Both accept only server names from `--mcp-config`, never a URL or command from the caller.

## Agent tool

`--agent` publishes a humagen agent as one MCP tool (`humagen_agent` unless `--agent-tool` renames it). Its input is `{"task": "..."}`; each call runs a fresh agent on the task with the selected packs as its tools and returns the agent's final answer.

```bash
humagen-mcp --transport http --tools research --root ~/notes \
  --agent anthropic/claude-haiku-5-5 \
  --agent-system "Answer from the notes. Cite file paths." \
  --agent-schema answer.schema.json
```

With `--agents-dir`, `--agent` may name an [agent definition](https://github.com/urmzd/humagen-sdk/blob/main/docs/guides/agent-definitions.md). The tool is then named after the definition (unless `--agent-tool` is set) and described by it, the definition's harness tools work under `--root`, and its `registry` tools are the packs this server exposes. `--agent-system` cannot be combined with a definition, which carries its own prompt. Each call binds the definition afresh, so calls share no scratch workspace or budget.

```bash
humagen-mcp --tools kg --db "$HUMAGEN_DB" --agents-dir ./agents --agent researcher@^1
```

With `--agent-schema`, the agent answers with a JSON object matching the schema, and the tool returns it as structured content (and publishes the schema as its output schema):

```json
{"type": "object", "required": ["answer", "sources"], "properties": {
  "answer": {"type": "string"},
  "sources": {"type": "array", "items": {"type": "string"}}
}}
```

The agent's provider credentials come from the environment, as for the `humagen` CLI (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, and so on).

A marked tool the agent calls is decided as a direct call would be: `elicit` asks the client, and `deny` refuses. `host` cannot apply, because the client's permission prompt covered the agent tool and not the calls the agent makes, so those calls are refused with a message naming `--approval=elicit`. The model sees each refusal and can answer without the tool. The agent tool carries `destructiveHint` when any of its tools needs approval.

With `elicit` and a client that has no elicitation (opencode, Zed), the call is held instead of refused: the agent tool returns an approval-required result with a token, you decide with `humagen approvals approve TOKEN` or `humagen approvals deny TOKEN`, and the model continues the run with the `NAME_resume` tool, published when the agent may need approval.

`humagen export` writes this server's entry, the definition's skills and a native agent file for Claude Code, Codex, Gemini CLI, opencode and Cursor; `humagen launch` starts those harnesses with it. See [harnesses](../humagen/README.md#harnesses-and-acp).

## Client Setup

### Claude Code

```bash
claude mcp add humagen -- humagen-mcp --tools research --searxng-url http://localhost:8888
```

Over HTTP:

```bash
claude mcp add --transport http humagen http://127.0.0.1:8765/mcp --header "Authorization: Bearer $HUMAGEN_MCP_TOKEN"
```

Or add to your project's `.mcp.json`:

```json
{
  "mcpServers": {
    "humagen": {
      "command": "humagen-mcp",
      "args": ["--tools", "research", "--searxng-url", "http://localhost:8888"]
    }
  }
}
```

### Codex

Add to `~/.codex/config.toml`:

```toml
[mcp_servers.humagen]
command = "humagen-mcp"
args = ["--tools", "research", "--searxng-url", "http://localhost:8888"]
```

### Gemini CLI

Add to `~/.gemini/settings.json`:

```json
{
  "mcpServers": {
    "humagen": {
      "command": "humagen-mcp",
      "args": ["--tools", "research", "--searxng-url", "http://localhost:8888"]
    }
  }
}
```

## Related

- [MCP client](https://github.com/urmzd/humagen-sdk/blob/main/docs/guides/mcp-client.md): connecting a humagen agent to other MCP servers
- [`humagen` CLI](../humagen/README.md): interactive chat and standalone RAG/KG operations
- [Root README](../../README.md): project overview and installation
