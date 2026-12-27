![specFlow hero](./assets/hero1_min.png)

![SpecFlow title block](./assets/specflow-title-block.svg)

<p>
  <img alt="spec-driven" src="https://img.shields.io/badge/spec-driven-111111?style=for-the-badge&labelColor=111111&color=2F855A">
  <img alt="unit-governed" src="https://img.shields.io/badge/unit-governed-111111?style=for-the-badge&labelColor=111111&color=1F6FEB">
  <img alt="agent-runtime-ready" src="https://img.shields.io/badge/agent-runtime%20ready-111111?style=for-the-badge&labelColor=111111&color=C2410C">
  <img alt="human-and-ai" src="https://img.shields.io/badge/human%20%2B%20AI-collaboration-111111?style=for-the-badge&labelColor=111111&color=7C3AED">
</p>

**English** · [简体中文](./README.zh-CN.md)

---

> ⚠️ **Experimental** — specFlow is still evolving. Fork it and adapt it to how **you** work. Don't treat it as a template — expect things to change.

> In this document, "agent" refers to your AI coding assistant (e.g. OpenCode, Claude Code, Codex).

## What Problem It Solves

specFlow turns AI-assisted development from chat-driven improvisation into engineered delivery. A normal unit follows **validate → verify → promote**; rules use **validate → promote**. Each path keeps design, implementation, and verification aligned without inventing irrelevant gates.

- **AI sessions have no memory** → spec files are persistent truth across sessions
- **Design gaps are hard to spot** → validate catches contradictions and missing current-scope decisions before they land
- **Multiple agents can't coordinate** → a unified spec layer gives everyone the same source of truth
- **Implementation drifts from design** → verify checks implementation against spec deterministically

## Install

Copy the following instruction to your agent:

> Read https://raw.githubusercontent.com/Bingordinary/SpecFlow/main/INSTALL.md and follow its instructions to install specFlow in this project.

## Platform Support

specFlow currently supports these agent runtimes:

- **OpenCode** — recommended
- **Claude Code**
- **Google Antigravity**
- **Codex** — Codex CLI and the Local environment in the ChatGPT desktop app

Codex support uses the repository-local `.codex/hooks.json` file. On first use, Codex asks you to review and trust the project hook before it runs. Codex Worktree and Cloud environments are not currently supported.

## Quick Start

After install, start your agent in the project root and tell it what you want in plain language:

```
You: Add a rate limiter to the auth module.
Agent: I don't see a candidate spec yet. Let me understand the design...
```

The agent reads the specFlow rules automatically, discovers existing truth, and guides you through the flow — validating specs, verifying implementation, and asking for confirmation before promoting. You don't need to memorize commands; the agent suggests the right step at the right time.

## Concepts

| Term | Meaning |
|------|---------|
| **spec** | A written agreement on how something should behave |
| **candidate** | Spec being edited (`docs/specs/units/candidate/`) |
| **stable** | Accepted truth (`docs/specs/units/stable/`) — never edited directly |
| **unit** | One independently governable engineering responsibility |
| **promise** | The stable contract a unit offers to consumers; consumers depend on promises, not files. See `framework/core/promise_model.md` |
| **rule** | Formally reusable truth shared across units. Global (`g_`) applies repo-wide; bound (`b_`) applies only to units that reference it via `rule_refs` |
| **promote** | The user-confirmed stable transition after the target's applicable gates pass |

**File existence is state.** A candidate spec exists = being edited. No candidate = not being edited.

A unit spec has three sections: **Design Narrative → Promises → Acceptance Items**. A unit is *done* when its promise state is recorded, its promises are covered and pinned, and its validate/verify evidence is fresh; `fresh --scope stable` reports the global done state.

## Commands & Workflow

You rarely need to type these triggers yourself — the agent suggests them at the right time. Use a trigger directly when you know what step you want.

### Agent Triggers (say to your agent)

| Trigger | What the agent does |
|---------|---------------------|
| `validate@{target}` | Checks unit or rule spec consistency, design executability, and rule constraints; gate output changes cache state, not spec truth |
| `verify@{unit}` | Checks unit implementation against spec truth (behavioral alignment); P0/P1 findings block promotion |
| `promote@{target}` | Confirms intent, checks the target's existing applicable gate results, then transitions candidate truth to stable |
| `fresh@{scope}` | Read-only readiness and done report: gate freshness, promise closure, and the global `DONE` count |
| `spec_flow_update` | Pulls the latest specFlow source, updates binaries and hooks, checks project format |
| `spec_flow_version` | Checks the installed specFlow version against the remote latest and reports whether the project is up to date |
| `issue@{n}` / `issue@{selector}` | Read-only triage of one GitHub issue or a selected set (`open`, `all`, `closed`, `label:<name>`) against the project's stable spec and code; reports a fix plan locally and never writes back to GitHub |

The agent responds to explicit check or completion signals, but never starts or repeats a gate without your confirmation.

### Typical Session

```
1. Agent creates/edits candidate spec + code (no gate)
2. You: `validate@unit` → agent checks spec consistency and executability
3. You: `verify@unit` → agent checks implementation against spec
4. You: `promote@unit` → agent checks those gate results, then promotes
5. Next iteration...
```

Natural language works too — describe your goal, and the agent reads repo truth and proposes the next action.

## Update

Copy the following instruction to your agent:

> Read https://raw.githubusercontent.com/Bingordinary/SpecFlow/main/UPDATE.md and follow its instructions to update specFlow in this project.

Use this whenever you update. It also works when a runtime breaking change stops the platform adapter from loading and the agent can no longer see specFlow triggers — the case where an in-session trigger like `spec_flow_update` is unavailable.


Shared implementation files may be associated with multiple units. Verify checks declared behavior against declared code and reuses immutable judgment records when their recorded dependencies still hold. Related stable acceptance requirements must remain aligned before promote. See `framework/shared_judgments.md` for records, delta invalidation and protocol binding.

Spec deletion is an ordinary file edit: delete the candidate file, and its stable file to retire a whole unit or rule. Promote mirrors the candidate file set into stable, so an evidence record the candidate drops is removed on promote once it is declared with `--drop-evidence`.
