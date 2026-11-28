# AGENTS.md — Rules for every AI agent in this repository

Airlock is built almost entirely by AI agents, and a human steers. These rules apply to **every** agent and role. Role-specific instructions live in [.github/agents/](.github/agents/), and reusable workflows live in [.github/skills/](.github/skills/).

## 1. Read before you write

Before designing, implementing, testing or documenting anything:

1. Read the design docs in [docs/](docs/). The full versions (`NN-*.md`, not `*.summary.md`) are the source of truth:
   - [01-overview.md](docs/01-overview.md): goals, non-goals, glossary
   - [02-ux-flows.md](docs/02-ux-flows.md): what users see
   - [03-architecture.md](docs/03-architecture.md): components, modules, image contract, config rules
   - [04-open-questions.md](docs/04-open-questions.md): what is decided, open or pinned
   - [roadmap/](docs/roadmap/README.md): planned stages (letters) and which version implements them; read the stage file for your task
2. Read approved mockups in [mockups/](mockups/) that are relevant to the task (look for `APPROVED.md`).
3. Read the `HANDOVER.md` of the most recent related work item in [work/](work/).
4. If the task touches an **open** question in `04-open-questions.md`, ask the human instead of silently deciding. If you must decide to make progress, record the decision as described in §4.

## 2. Work items

Every implementation task gets its own directory. Use the `work-item` skill.

```
work/<NN>-<short-slug>/      NN = next free two-digit iteration number (01, 02, …)
  PLAN.md       written BEFORE coding
  STATUS.md     kept up to date while working
  HANDOVER.md   detailed, for the next AI
  SUMMARY.md    short and fun, for the human
  TEST-REPORT.md  (written by the Tester, when used)
```

## 3. Documentation: always two versions

Use the `dual-docs` skill. Anything we document exists in two flavours:

| | AI version (detailed) | Human version (short) |
|-|-----------------------|-----------------------|
| Audience | The next AI agent picking this up cold | The human |
| Goal | Complete handover: context, decisions, file paths, gotchas, next steps | "What happened, what does it mean, what do I need to decide?" |
| Naming | `foo.md` / `HANDOVER.md` | `foo.summary.md` / `SUMMARY.md` |
| Style | Precise, exhaustive, no jokes needed | ≤ ~100 lines (soft limit), bullet points, mermaid diagrams for flows and architecture, **light-hearted** |

**Human-facing tone:** English. Dry humour and meme references are welcome, and gently making fun of the human is explicitly allowed (they asked for it). Never let a joke hide important information: decisions and warnings must still be obvious. AI-facing docs, code, commit messages and test reports stay professional.

If you change a full doc, update its `.summary.md` in the same commit.

## 4. Changing the design

- Agents **may** update design docs when reality requires it (for example the Implementer finds the design doesn't work).
- Every such change must be:
  1. reflected in both the full doc and its `.summary.md`,
  2. logged in the work item's `HANDOVER.md` under "Design changes" (what, why, which docs), and
  3. if it resolves an open question, moved to the "Decided" table in `04-open-questions.md`.
- Bump the `Status: Draft vX.Y` line of any design doc you change.

## 5. Git

- Commit directly to `main`. Make small, logical commits with a descriptive message prefixed with the work item, e.g. `[03-ssh-gateway] add session takeover`.
- Include the trailer `Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>`.
- Never commit secrets, real credentials or large binaries. Test logs belong in `work/*/test-logs/` (git-ignored).

## 6. General behaviour

- Ask the human when requirements are ambiguous. Don't guess on design decisions.
- Keep the chat output short. Detail belongs in the work item files.
- Clean up temporary files, and leave the repository in a working state at the end of every session.

### 6.1 Commands: always bounded, never huge

A hung command blocks the whole session with no visible progress. To avoid that:

- **Never write files through huge shell commands.** Don't use `cat > file <<'EOF'` heredocs, long `echo`/`printf` chains or inline `python -c` scripts to produce more than about 50 lines. Use the file create/edit tools instead, and split big files into several smaller create/edit steps.
- **Always put a timeout on commands that could hang or run long**, e.g. `timeout 60 python3 main.py --snapshot main`. This covers tests, builds, servers, curses or TUI programs, network calls, and anything that might wait for input. Pick a limit that fits the job, usually 30 to 300 s.
- **Never start interactive programs without a timeout and a non-interactive mode.** For example, use `--snapshot`, `--help` or `-y`, close stdin with `</dev/null`, and use `git --no-pager`.
- **Keep the output small.** Pipe noisy output to a log file and show only `tail -n 50`, or grep it.
- If a command hits its timeout, don't just rerun it unchanged. Find out why it hung, or use a smaller step.

## 7. Role agents

The role files in [.github/agents/](.github/agents/) describe five roles: Web Designer, CLI Designer, Implementer, Tester and Doc Writer. The human may not be able to pick one from a dropdown, so roles are used like this:

- **Adopt the role yourself.** When the human says something like "act as the CLI Designer" or "follow `cli-designer.agent.md`", read that file and follow it for the rest of the session, together with this file. This applies to the Web Designer, CLI Designer, Implementer and Doc Writer, because their work involves back-and-forth with the human.
- **Delegate only the Tester.** If you can start subagents, hand heavy, slow or E2E test runs to the **Tester** instead of running them in your own context. Give it the work item path, what to test, and what "done" looks like, since it does not see this chat. It writes `TEST-REPORT.md` and returns a short summary. If you can't start subagents, follow `tester.agent.md` yourself and keep noisy output in `work/*/test-logs/`.
- Don't delegate anything that needs the human's input. Subagents can't easily ask the human questions.
