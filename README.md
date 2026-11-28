# Repo Reader

Paste a public GitHub repository URL. The app downloads it, reads the code, writes
Markdown notes about every part of it into `./memory`, and then opens a chat where you
can ask questions. Answers come from those notes plus the source itself, with
`file:line` references you can click to open.

```
frontend/   Next.js 16 (App Router, TypeScript): the UI, proxies /api/* to the backend
backend/    Go: cloning, scanning, note writing, and the chat agent (Anthropic Go SDK)
memory/     the notes, one folder per repository (created as you read repos)
repos/      shallow clones the chat agent searches (safe to delete; re-cloned on demand)
```

## Setup

1. Put your Anthropic API key in `backend/.env`:

   ```
   ANTHROPIC_API_KEY=sk-ant-...
   ```

   Other settings (model, GitHub token, limits) are listed in `backend/.env.example`.

2. Install and run (needs Go 1.25+, Node 20+, and `git`):

   ```
   make install
   make dev
   ```

   or in two terminals: `cd backend && go run .` and `cd frontend && npm run dev`.

3. Open http://localhost:3000.

## What gets written to `memory/<owner>__<repo>/`

| File | What it is |
|---|---|
| `OVERVIEW.md` | What the project is, stack, architecture, directory guide, key flows, how to run it, where to start reading |
| `INDEX.md` | Every note with what it covers and a one-line summary |
| `FILE_TREE.md` | Every file, marking which were read in full |
| `modules/*.md` | One note per directory group: purpose, key files and exports, how it connects, gotchas |
| `meta.json` | Status, stats, and token usage for the read |
| `chats/*.json` | Saved conversations |

## How it works

**Reading.** The backend shallow-clones the repo, skips binaries, lockfiles, vendored and
generated code, and files over 256 KB, then groups the remaining files by directory into
chunks of about 120 KB. Each chunk gets its own note, written in parallel by Claude. A final pass
combines the notes, README, and manifests into `OVERVIEW.md`. Very large repos are capped
at 4 MB of source (`MAX_ANALYZE_BYTES`), prioritising entry points and source over tests and
fixtures; anything left out can still be opened by the chat agent.

**Chatting.** Each question runs a tool-using agent with four read-only tools:
`read_note`, `list_files`, `read_file`, and `search_code` (git grep), confined to that
repository's notes and checkout. The overview and index are in the system prompt; the agent
opens module notes and source as needed and streams its work to the UI.

Requests use `claude-haiku-5-5` by default (set `ANTHROPIC_MODEL` in `backend/.env` to change
it) with adaptive thinking, streaming, and prompt caching. On Opus and Sonnet models the backend
also enables server-side refusal fallback (`fallbacks: "default"`); Haiku doesn't offer it.
