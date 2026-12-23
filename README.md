<h1 align="center">Humagen CLI</h1>
<p align="center">
  Work with a Humagen workspace's agents from your terminal, on a local or hosted server.
</p>
<table align="center">
  <tr>
    <td align="center"><a href="#installation"><b>Install</b></a><br><sub>One command</sub></td>
    <td align="center"><a href="#quick-start"><b>Quick Start</b></a><br><sub>Your first session</sub></td>
    <td align="center"><a href="cmd/humagen/README.md"><b>Command guide</b></a><br><sub>Every command</sub></td>
  </tr>
  <tr>
    <td align="center"><a href="cmd/humagen-mcp/README.md"><b>MCP guide</b></a><br><sub>Connect a client</sub></td>
    <td align="center"><a href="#examples"><b>Examples</b></a><br><sub>Sample agents</sub></td>
    <td align="center"><a href="https://github.com/urmzd/humagen-cli/issues"><b>Report a bug</b></a><br><sub>Open an issue</sub></td>
  </tr>
</table>

<p align="center">
  <a href="https://github.com/urmzd/humagen-cli/actions/workflows/ci.yml"><img src="https://img.shields.io/badge/CI-GitHub_Actions-2088FF" alt="CI on GitHub Actions"></a>
  &nbsp;
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="Apache 2.0 license"></a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="showcase/main-agent/working-wide.png">
    <img src="showcase/main-agent/working-narrow.png" alt="Humagen works in the terminal with two subagents under it" width="80%">
  </picture>
</p>
<p align="center"><em>Recorded against a local server with a scripted model.</em></p>

## Features

- Talk to one main agent in a terminal. It brings in subagents, and their work, questions and approvals stay in one place.
- Use a server that `humagen` installs and starts with no setup, or a hosted server with `--context` or `/context`.
- Choose the main agent, approvals and more with `/config`.
- Run agents in scripts with saved sessions and JSON output.
- Evaluate agent runs from the command line.
- Expose a harness to MCP clients with `humagen-mcp`.

## Installation

```bash
curl -fsSL https://raw.githubusercontent.com/urmzd/humagen-cli/main/install.sh | bash
```

The script installs `humagen` and the local server, `humagenctl`. It verifies each download against the release checksums. It also adds the install directory to your `PATH`. Set `HUMAGEN_NO_MODIFY_PATH=1` to skip the `PATH` change. Set `HUMAGEN_SERVER=0` to skip the server.

Then open a new terminal, or run the command the installer prints, and run `humagen`.

Run `humagen update` to update `humagen` and `humagenctl` together.

## Quick Start

Run `humagen` in a terminal. It starts or reconnects to the local server and opens a session.
If `humagenctl` is missing, `humagen` installs it. There is no setup: the server takes its model from `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` or `GOOGLE_API_KEY`. The terminal says what is missing, and `/config` changes the rest.
The server stays running after the CLI exits, so sessions continue. Run `humagen server stop` to stop it.

```sh
humagen                       # open the terminal on the selected server
humagen "summarize open PRs"  # start a session with a first message
humagen -c                    # continue your latest session
humagen --web                 # open the workspace console in the browser
humagen server status
humagen configure
humagen server stop
humagen context add team https://humagen.example.com --token-env TEAM_HUMAGEN_TOKEN
humagen context use team
humagen configure --show > workspace.json
# Edit the complete settings document, then apply it to the selected workspace.
humagen configure --file workspace.json
humagen context use local
```

Remote contexts connect only to the saved address. Browser settings use that server's sign-in.
Context files store token environment variable names. When that variable is unset, commands that need the token warn that none is sent. Without a terminal, `humagen` prints the workspace link.
The default local address is `http://127.0.0.1:8080`. Set `HUMAGEN_LOCAL_URL` to use another port, with a loopback IP and an explicit port, such as `http://127.0.0.1:9000`. A host name such as `localhost` is refused. If another service already uses port 8080, `humagen` reports it and asks you to choose another port.
Sessions live in the server's storage. The terminal shows it on the status line. Memory storage lasts until the server stops; configure PostgreSQL on the server to keep sessions across restarts.

### Server version

`humagen` needs Humagen server **v0.293.0** or newer. That release serves the API under `/api/v1`. `humagen` refuses an older server and names its address.

- For the local server, run `humagen update`, then `humagen server stop`. The next start uses the new server.
- For a local server that you run yourself, for example in Docker, upgrade and restart it.
- For a hosted server, ask its admin to upgrade it.

## Examples

- [Review harness](examples/agents/review.humagen.yml) defines the entry point and delegates to a repository steward.
- [Assistant definition](examples/agents/assistant.agent.md) shows an agent that can run on its own.

## Usage

Run `humagen --help` for direct commands. See the [MCP guide](cmd/humagen-mcp/README.md) to connect `humagen-mcp` to a client.

## Development

Run `make check` to format-check, vet, race-test, and build both binaries.

### From source

Use [Go 1.27.4 or later](https://go.dev/dl/), Make, and an authenticated [GitHub CLI](https://cli.github.com/).

```sh
gh repo clone urmzd/humagen-cli
cd humagen-cli
make install
```

Add your Go binary directory to `PATH` if needed. Use `go env GOBIN`, or `$(go env GOPATH)/bin` if `GOBIN` is empty.

## Documentation

- [Command guide](cmd/humagen/README.md)
- [Contributing](CONTRIBUTING.md)

## License

[Apache 2.0](LICENSE).
