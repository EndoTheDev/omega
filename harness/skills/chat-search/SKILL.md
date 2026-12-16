---
name: chat-search
description: Search the saved chats for a word with the shell tool: the sessions folder, the JSONL line shape and the grep command.
author: endothedev
---

# Chat search

Saved chats are plain text files on disk. Search them for a word by running
one command with the shell tool.

## Where the chats live

One JSONL file per chat: `<omega home>/data/sessions/<chat-id>.jsonl`. The
sessions folder sits beside the index database (`omega.db`). The omega home
is `$OMEGA_HOME` when it is set, else `~/.omega`. A wake agent keeps its own
sessions under `<omega home>/agents/<agent>/data/sessions/`.

## File shape

One JSON object per line:

- `"kind":"session"` is the header line, written once at creation; the
  `session` field and the file's base name are the chat id.
- `"kind":"message"` is one message: `role`, `id`, `at` and the message text
  inside `payload`.
- `"kind":"meta"` is a metadata change (label, title, pin, summary).

## Search

Replace WORD with the word to find, then run this with the shell tool:

```sh
grep -rn --include='*.jsonl' "WORD" "${OMEGA_HOME:-$HOME/.omega}/data/sessions"
```

Each output line is `<chat-id>.jsonl:<line>:<matching jsonl line>`: the file
name names the chat. `-l` prints only the matching chat files, and `-C 1`
adds the lines around each hit:

```sh
grep -rl --include='*.jsonl' "WORD" "${OMEGA_HOME:-$HOME/.omega}/data/sessions"
```

On a Windows cmd shell:

```bat
findstr /s /n /c:"WORD" "%OMEGA_HOME%\data\sessions\*.jsonl"
```

For an agent home, swap `data/sessions` for `agents/<agent>/data/sessions`.
