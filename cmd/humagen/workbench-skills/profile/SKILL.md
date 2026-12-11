---
name: profile
description: Create, edit, validate, and switch versioned harness profiles.
---

Use profiles to configure a harness. Each profile declares its agents, entry
points, delegation links, and execution policy in a `<name>.humagen.yml` file.
Store profiles in the working directory for autocomplete. A profile can also
be selected by its path.

- Create a starter with `/profile init NAME.humagen.yml --agent AGENT@VERSION`.
  Use `--entrypoint NAME` to name the entry point.
- Add agent aliases under `agents`. Set each `ref` to a versioned agent
  definition. Add named entry points under `entrypoints`.
- Allow delegation with `links` entries that specify `from`, `to`, and
  `mode: delegate`. Delegation shares task context only.
- Set `policy.workspace.root` relative to the profile file. Set
  `policy.sandbox` to `subprocess` or `docker`. Allow only the configured MCP
  servers the harness needs under `policy.mcp`.
- Check the result with `/profile validate NAME.humagen.yml`. Pass
  `--agents-dir DIR` if the agent definitions live in a separate directory.
- Type `/profile NAME ` and press Tab to complete an entry point. Use
  `/profile default` to return to the workbench assistant.

When asked to design or modify a profile, show the proposed YAML and the
exact validation command. Use the existing agent references and policy unless
the user asks to change them.
