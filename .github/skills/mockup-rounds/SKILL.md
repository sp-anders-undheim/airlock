---
name: mockup-rounds
description: Run iterative design rounds that produce several mockup variants of the same screen, collect the human's feedback and iterate until one is approved. Used by the web designer and CLI designer agents in the Airlock repository.
---

# Mockup rounds

Mockups are **non-functional references** for later implementation. Iteration speed matters more than polish.

## Directory layout

```
mockups/
  <web|cli>/
    <screen>/                    e.g. dashboard, ssh-main-menu, new-session-flow
      APPROVED.md                created when a variant is approved (points to it)
      round-01/
        README.md                brief, what each variant explores (from template)
        FEEDBACK.md              the human's feedback for this round (from template)
        variant-a.html | variant-a/ …
        variant-b…
        index.html               (web only) gallery to compare variants
        screenshots/             (web only) PNGs from the self-check
      round-02/
        …
```

## Starting a round

1. **Read the context:**
   - the relevant sections of `docs/02-ux-flows.md` and `docs/01-overview.md` (glossary)
   - every earlier round's `README.md` and `FEEDBACK.md` for this screen
   - `APPROVED.md` from *related* screens, so styles stay consistent
2. **Ask the human how many variants** they want this round. Never assume a number. Also ask anything that's unclear about the brief.
3. Create `round-NN/` (next number) and fill in `README.md` from [templates/ROUND-README.md](templates/ROUND-README.md):
   - the brief
   - what changed since the last round, and which feedback each change addresses
   - for each variant: its idea in one line and the trade-off it explores
4. Make the variants **genuinely different**: layout, density, navigation model or visual style. Not three shades of the same blue. In later rounds, explore *within* the direction the human liked.
5. Use **realistic fake data** from the docs: images such as `ansible:latest`, `db-clients:2.3` and `k8s-tools`, users, session numbers, quota usage. Avoid lorem ipsum.
6. Copy [templates/FEEDBACK.md](templates/FEEDBACK.md) into the round, with one section per variant left empty for the human.
7. Commit: `[mockups/<web|cli>/<screen>] round NN`.

## Presenting a round

Tell the human in chat, briefly:

- where the round is and how to open or run it
- one line per variant
- a reminder that feedback goes into `FEEDBACK.md`, or can be given in chat (you then write it into `FEEDBACK.md` for them)

## Processing feedback

1. Make sure the feedback is recorded in `round-NN/FEEDBACK.md`.
2. Summarise what you understood: keep, drop, change. Confirm with the human if anything is ambiguous.
3. Start the next round. You may mix elements from several variants.

## Approval

When the human approves a variant:

1. Create `<screen>/APPROVED.md` with:
   - the approved round and variant
   - the remaining tweaks that were agreed but not yet mocked up
   - notes for the implementer: interaction details, states shown and not shown, open questions
2. If the approval changes the UX described in `docs/02-ux-flows.md`, update that doc and its `.summary.md` (follow the `dual-docs` skill) and log the change in `APPROVED.md`.
3. Commit.

## Rules

- Mockups are throwaway. Never import mockup code into the real implementation.
- Don't overwrite earlier rounds. They're the design history.
- Stay inside the design docs. If a variant deliberately breaks the documented UX, label it clearly as an *exploration*.
