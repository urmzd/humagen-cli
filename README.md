<h1 align="center">Humagen CLI</h1>
<p align="center">
  Connect to a local or remote Humagen workspace from your terminal.
  <br><br>
  <a href="#installation">Install</a>
  &middot;
  <a href="https://github.com/urmzd/humagen-cli/issues">Report Bug</a>
  &middot;
  <a href="cmd/humagen/README.md">Command Guide</a>
</p>

<p align="center">
  <a href="https://github.com/urmzd/humagen-cli/actions/workflows/ci.yml"><img src="https://img.shields.io/badge/CI-GitHub_Actions-2088FF" alt="CI on GitHub Actions"></a>
  &nbsp;
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="Apache 2.0 license"></a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="showcase/workbench-profiles/after-wide.png">
    <img src="showcase/workbench-profiles/after-narrow.png" alt="The workbench lists harness profiles and commands when you type /profile" width="80%">
  </picture>
</p>
<p align="center"><em>Recorded locally with the included review profile.</em></p>

## Features

- Switch harness profiles and entry points from the terminal workbench.
- Run agents in scripts with saved sessions and JSON output.
- Evaluate agent runs from the command line.
- Expose a harness to MCP clients with `humagen-mcp`.

## Installation

### From source

Use [Go 1.26.11 or later](https://go.dev/dl/), Make, and an authenticated [GitHub CLI](https://cli.github.com/).

```sh
gh repo clone urmzd/humagen-cli
cd humagen-cli
make install
```

Add your Go binary directory to `PATH` if needed. Use `go env GOBIN`, or `$(go env GOPATH)/bin` if `GOBIN` is empty.

### Release installer for macOS and Linux

Use this command once a release is available. The installer verifies the binary checksum.

```bash
gh api -H 'Accept: application/vnd.github.raw+json' repos/urmzd/humagen-cli/contents/install.sh | bash
```

## Quick Start

Install the server executable `humagenctl` on your PATH for local use.
Run `humagen` to start or reconnect to the local server and open its workspace.
First interactive startup runs the server setup wizard. The server stays running after the CLI exits.
Run `humagen server stop` to stop the local server that `humagen` started.

```sh
humagen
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
Context files store token environment variable names. When that variable is unset, commands that need the token warn that none is sent. Use `--no-browser` to print the workspace link.
The default local address is `http://127.0.0.1:8080`. Set `HUMAGEN_LOCAL_URL` to use another port, with a loopback IP and an explicit port, such as `http://127.0.0.1:9000`. A host name such as `localhost` is refused. If another service already uses port 8080, `humagen` reports it and asks you to choose another port.
Memory storage lasts until the server stops. Configure PostgreSQL on the server to keep runs and settings across restarts.
Use `humagen workbench` for the existing local harness interface.

## Examples

- [Review harness](examples/agents/review.humagen.yml) defines the entry point and delegates to a repository steward.
- [Assistant definition](examples/agents/assistant.agent.md) shows an agent that can run on its own.

## Usage

Run `humagen --help` for direct commands. See the [MCP guide](cmd/humagen-mcp/README.md) to connect `humagen-mcp` to a client.

## Development

Run `make check` to format-check, vet, race-test, and build both binaries.

## Documentation

- [Command guide](cmd/humagen/README.md)
- [Contributing](CONTRIBUTING.md)

## License

[Apache 2.0](LICENSE).
