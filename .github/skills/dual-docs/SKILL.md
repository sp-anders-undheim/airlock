---
name: dual-docs
description: Write documentation in two versions, a detailed one for AI handover and a short, light-hearted one for the human. Use whenever creating or updating any documentation, design doc, handover or summary in the Airlock repository.
---

# Dual documentation

Everything in Airlock is built by AI and steered by a human, so every piece of documentation serves two readers with very different needs.

## Naming

| Kind | AI version (detailed) | Human version (short) |
|------|-----------------------|-----------------------|
| Design docs | `docs/NN-topic.md` | `docs/NN-topic.summary.md` (side by side) |
| Work items | `work/NN-slug/HANDOVER.md` | `work/NN-slug/SUMMARY.md` |
| Other docs | `path/foo.md` | `path/foo.summary.md` |

Exception: end-user guides written by the Doc-writer (installation and user guides) are already for humans and don't need an AI twin.

## AI version: "the handover"

Write as if the reader is a capable engineer with **zero context** and no access to the chat history.

- Complete: context, decisions *and why*, alternatives that were rejected, file paths, exact commands, gotchas, next steps.
- Precise: repo-relative paths, IDs from `docs/04-open-questions.md` (for example `Q7a`) and exact names.
- Structured: headings and tables, so it's easy to skim and find things.
- Tone: neutral and professional. No jokes needed.
- No length limit, but no filler either.

## Human version: "the summary"

Write for a busy human who wants the gist and the decisions.

- **Soft limit of ~100 lines.**
- **Bullet points** over prose.
- **Mermaid diagrams** whenever you discuss a flow, lifecycle, architecture or sequence. A diagram beats three paragraphs.
- Always end with **"Things you need to decide / look at"** if anything is waiting on the human.
- Link to the AI version for details instead of repeating it.
- Language: English.
- **Tone: light-hearted.** Dry humour and meme references are welcome, and gentle teasing of the human is explicitly allowed (they asked for it). Rules for the humour:
  - At most one or two jokes per section. Seasoning, not the main course.
  - Never joke inside a warning, a decision or a breaking change. Those must be crystal clear.
  - Punch at the situation or at the human (lovingly), never at third parties.

### Mermaid quick reference

```mermaid
flowchart LR
  user([User]) -->|ssh| gw[SSH Gateway] --> core[Core] --> rt[(Runtime)]
```

Useful types: `flowchart` (architecture), `sequenceDiagram` (login and attach flows), `stateDiagram-v2` (session lifecycle).

## Keeping them in sync

- When you change the AI version, update the human version **in the same commit**.
- The AI version is the source of truth. If they disagree, fix the summary.
- Bump the `Status: Draft vX.Y` line in both versions together.
