# linux-jumphost — Airlock

A container-based replacement for our shared Linux jump hosts. Users connect over SSH or the web and land in a personal, disposable container built from a curated tooling image, with a persistent home directory. They never get a shell on the host itself.

## Design documents

Each design doc has a detailed version (for AI agents) and a short `.summary.md` version (for humans).

| # | Detailed | Short | About |
|---|----------|-------|-------|
| 1 | [Overview](docs/01-overview.md) | [summary](docs/01-overview.summary.md) | Problem, goals, personas, glossary |
| 2 | [UX flows](docs/02-ux-flows.md) | [summary](docs/02-ux-flows.summary.md) | SSH menu, web UI, admin UI, session lifecycle |
| 3 | [Architecture](docs/03-architecture.md) | [summary](docs/03-architecture.summary.md) | Components, modules, image contract, config rules |
| 4 | [Open questions](docs/04-open-questions.md) | [summary](docs/04-open-questions.summary.md) | Decided, open and pinned topics |

## Working with AI agents

This project is built mostly by AI agents.

- [AGENTS.md](AGENTS.md): rules for every agent (read the docs first, work items, two-version docs, git)
- Custom agents in [.github/agents/](.github/agents/):

  | Agent | Does |
  |-------|------|
  | **Web Designer** | HTML mockup variants of the web UI, in feedback rounds |
  | **CLI Designer** | Runnable throwaway TUI prototypes of the SSH interface, in feedback rounds |
  | **Implementer** | Writes the real code, plans first, runs unit tests |
  | **Tester** | Heavy/E2E testing, writes `TEST-REPORT.md` for the Implementer |
  | **Doc Writer** | Installation and user guides, once the product is stable |

- Skills in [.github/skills/](.github/skills/): `work-item`, `dual-docs`, `mockup-rounds`
- Work items in [work/](work/) and mockups in [mockups/](mockups/)