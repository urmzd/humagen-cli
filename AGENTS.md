# Humagen CLI

This repository owns the Humagen terminal and its command adapters. Layering is CLI → server → SDK: the terminal talks only to the Humagen server's API through its client package (`github.com/urmzd/humagen/pkg/client`). The [Humagen server](https://github.com/urmzd/humagen) runs agents and stores sessions. The [Humagen SDK](https://github.com/urmzd/humagen-sdk) owns the agent runtime, profile format, provider adapters, and reusable tool contracts.

- A bare `humagen` opens the terminal (`internal/sessionui`) on the selected server's sessions. Put new terminal features on server sessions, not on agents run in this process.
- A profile (`<name>.humagen.yml`) is a versioned set of agents, entry points, delegation, and execution policy. Use the SDK profile implementation.
- Keep direct commands usable with pipes and scripts.
- Use the [server vocabulary](https://github.com/urmzd/humagen/blob/main/docs/architecture/vocabulary.md): session, run, child session, question.
- Keep existing definition, profile, session, and wire formats readable.
- Run `make check` before opening a pull request.
- Capture before and after terminal views for visible changes. Include narrow and wide terminal widths.
