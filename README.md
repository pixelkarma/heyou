# heyou

`heyou` is a Go CLI agent that works inside the terminal you launch it from.

It keeps temporary context per terminal session, stores saved agent definitions in
your user config directory, and can either print proposed shell actions or run
them with approval rules.

## Build

From the repo root:

```sh
go build -o heyou ./cmd/heyou
```

Compile-check the whole project:

```sh
go build ./...
```

## Quick Start

If no agents exist yet:

```sh
./heyou agent new
```

That opens a Bubble Tea form asking for:

- agent name
- provider
- model
- API key
- optional system prompt
- optional helper model
- optional base URL

After that:

```sh
./heyou "find all go files in this repo"
```

Or open interactive mode:

```sh
./heyou
```

## Modes

`heyou` supports three execution modes:

- `print`: show proposed shell commands only
- `auto`: run safe actions, ask before risky ones
- `full`: run everything without gating

Examples:

```sh
./heyou mode
./heyou mode auto
./heyou mode full "make a folder named test"
./heyou --mode print "look for apache errors"
```

## Agent Commands

List agents:

```sh
./heyou agents
```

Create a new agent:

```sh
./heyou agent new
./heyou agent new -provider=openai -model=gpt-4.1-mini myagent
```

Edit an agent:

```sh
./heyou agent edit
./heyou agent edit myagent
```

Switch the current terminal session to an agent:

```sh
./heyou agent use
./heyou agent use myagent
```

Show the current terminal session agent:

```sh
./heyou agent current
```

Show or set the default agent for new terminal sessions:

```sh
./heyou agent default
./heyou agent default myagent
```

Delete an agent:

```sh
./heyou agent delete
./heyou agent delete myagent
```

## Interactive Mode

Run `./heyou` with no prompt to open the Bubble Tea interface.

Current controls:

- `Enter`: insert newline
- `Ctrl-D`: send prompt
- `Esc`: clear input
- `Page Up` / `Page Down`: scroll transcript
- mouse wheel: scroll transcript
- `Ctrl-C`: exit

## Providers

Agent definitions currently support:

- OpenAI
- Claude
- Ollama

OpenAI is the most directly tested path in this repo. Claude and Ollama are
wired into the provider layer and can be selected per agent.

## Storage

Persistent config is stored in the OS config directory:

- macOS: `~/Library/Application Support/heyou/config.json`
- Linux: `~/.config/heyou/config.json`

Temporary terminal-session state is stored under the system temp directory in a
`heyou-sessions` folder.

## Behavior Notes

- Context is terminal-scoped, not globally shared across all terminals.
- The first `heyou` run in a terminal session snapshots the current default
  agent into that session.
- `heyou agent use <name>` changes only the current terminal session.
- If no agents exist, agent-run commands exit early and tell you to run
  `heyou agent new`.

## Development

Run tests:

```sh
go test ./...
```
