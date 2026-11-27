---
name: work-item
description: Create and maintain a work item directory (work/NN-slug/) with PLAN.md, STATUS.md, HANDOVER.md and SUMMARY.md. Use whenever starting, continuing or finishing an implementation task in the Airlock repository.
---

# Work item workflow

Every implementation task in Airlock lives in its own directory under `work/`. These directories are the project's memory: the next agent, possibly with zero context, continues from them.

## Starting a new work item

1. Look at the existing directories in `work/` and pick the **next free two-digit number** (`01`, `02`, …). The numbers increase globally and are never reused.
2. Choose a short kebab-case slug for the task, for example `ssh-gateway-skeleton`.
3. Create `work/<NN>-<slug>/` and copy the templates from [templates/](templates/):
   - `PLAN.md`: fill it in **before writing any code**
   - `STATUS.md`
   - `HANDOVER.md`
   - `SUMMARY.md`
4. Fill in `PLAN.md`: goal, the design docs and mockups you read, scope, out of scope, steps, test strategy, risks and open questions.
5. If the plan contains a design decision or touches an open question, show the plan to the human before you start coding.
6. Commit: `[<NN>-<slug>] plan`.

## Continuing an existing work item

1. Read `HANDOVER.md` first, then `STATUS.md`, then `PLAN.md`.
2. Read `TEST-REPORT.md` if it exists. Handle failures in the order they're listed.
3. Continue from the next unchecked item in `STATUS.md`.

## While working

- Update `STATUS.md` after each meaningful step: tick checklist items, set the overall state and record blockers.
- If the plan changes, update `PLAN.md` and record the reason in the "Plan changes" section of `HANDOVER.md`.
- Commit regularly with the `[<NN>-<slug>]` prefix.

## Finishing (or pausing) a work item

Before you end a session, **always**:

1. Bring `STATUS.md` up to date. The state is one of `planned`, `in-progress`, `blocked`, `testing` or `done`.
2. Write or refresh `HANDOVER.md` so that an agent with no context can continue. See the template for what is required.
3. Write or refresh `SUMMARY.md` for the human, following the `dual-docs` skill (short, bullets, mermaid where useful, light-hearted).
4. Commit everything.

## Rules

- One work item = one coherent goal. If the scope grows, finish or pause this item and start a new one.
- Never delete old work items. They are history.
- Raw logs go into `work/<NN>-<slug>/test-logs/`, which is git-ignored.
