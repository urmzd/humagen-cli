# Humagen CLI

Humagen is a local terminal workbench for agent harnesses. A harness defines its agents, entry points, delegation, and execution policy. The CLI uses the Humagen SDK for the runtime.

[Humagen platform](https://github.com/urmzd/humagen) · [Humagen SDK](https://github.com/urmzd/humagen-sdk)

## Run from source

```sh
go run ./cmd/humagen
go run ./cmd/humagen profile validate examples/agents/review.saige.yml --agents-dir examples/agents
```

Type `/` in the terminal to browse commands and skills. Type `/profile ` to find harness profiles in the working directory. Direct commands also work without the terminal UI. Build `./cmd/humagen-mcp` to expose a harness as an MCP tool.

See the [command guide](cmd/humagen/README.md) for examples. This CLI was extracted from [SDK commit 394c48d](https://github.com/urmzd/humagen-sdk/commit/394c48d6a390f07cb65fe2c809e34f4d98d09200).
