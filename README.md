# Humagen CLI

Run, inspect, and evaluate agent harnesses from your terminal. A harness defines its agents, entry points, delegation, and execution policy.

[Command guide](cmd/humagen/README.md) · [Releases](https://github.com/urmzd/humagen-cli/releases) · [CI](https://github.com/urmzd/humagen-cli/actions/workflows/ci.yml) · [License](LICENSE)

## Install from source

```sh
make install
humagen
```

`make install` installs `humagen` and `humagen-mcp` into your Go binary directory. Run `bash install.sh` to install a published binary with checksum verification. For a private repository, sign in with `gh auth login` first.

## Use the workbench

- Type `/` to browse commands and skills.
- Type `/profile ` to find harness profiles in the current directory.
- Run `humagen --help` to use direct commands from scripts or pipes.
- Run `humagen-mcp` to expose a harness as an MCP tool. See the [MCP guide](cmd/humagen-mcp/README.md).

![The Humagen workbench lists harness profiles and profile commands](showcase/workbench-profiles/after-wide.png)

## Develop

Run `make check` to check formatting, run `go vet`, test with the race detector, and build both binaries. The [Humagen SDK](https://github.com/urmzd/humagen-sdk) supplies the runtime. The [Humagen platform](https://github.com/urmzd/humagen) supplies the shared workspace.
