# Humagen CLI

This repository owns the Humagen terminal and its command adapters. The [Humagen SDK](https://github.com/urmzd/humagen-sdk) owns the agent runtime, profile format, provider adapters, and reusable tool contracts.

- A profile is a versioned harness with agents, entry points, delegation, and execution policy. Use the SDK profile implementation.
- Keep direct commands usable with pipes and scripts. Run the terminal UI through `humagen workbench`. A bare `humagen` opens the selected workspace.
- Keep existing definition, profile, session, and wire formats readable.
- Run `make check` before opening a pull request.
- Capture before and after terminal views for visible changes. Include narrow and wide terminal widths.
