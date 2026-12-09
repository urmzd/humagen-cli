<h1 align="center">Humagen CLI</h1>
<p align="center">
  Run and evaluate local agent harnesses from your terminal.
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

Run from the checkout:

```sh
humagen profile validate examples/agents/review.saige.yml --agents-dir examples/agents
humagen --agents-dir examples/agents
```

Type `/profile review` and press Enter to switch to the review harness. Type `/` to browse commands and skills.

## Examples

- [Review harness](examples/agents/review.saige.yml) defines the entry point and delegates to a repository steward.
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
