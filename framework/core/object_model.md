# Object Model

This file defines the durable specFlow object model used by active entry files.

## Object Families

specFlow has two formal object families:

1. `unit` - one independently governed engineering responsibility.
2. `rule` - a reusable shared constraint.

`scenario` is not a supported formal object type.

## Unit

A unit owns behavior truth, implementation planning, implementation work, and verification evidence for one engineering responsibility. A unit may describe a local capability, a service slice, or a complete user-visible result chain.

Unit truth lives in:

| Layer | Main Spec | Evidence Record |
|---|---|---|
| stable | `docs/specs/units/stable/unit_{unit}.md` | `docs/specs/units/stable/evidence/unit_{unit}.md` |
| candidate | `docs/specs/units/candidate/unit_{unit}.md` | `docs/specs/units/candidate/evidence/unit_{unit}.md` |

Unit frontmatter records identity and `rule_refs` — the layer is encoded by the file path (see `framework/spec_writing_guide.md` §3).

A unit main spec also declares its **promises** in the `## Promises` section. A consumer declares the provider promise on its own promise's `depends_on`. See `framework/core/promise_model.md`.

==ATOM_BEGIN:promise_carrier_role==
The `## Promises` block is the unit's sole formal behavior carrier: the place
a consumer reads the unit's formal, externally observable contract. A promise
states what the unit offers; an acceptance item states how the unit proves a
promise; the design narrative states why the unit is designed that way.

Consumers read provider promises; they do not read provider acceptance items,
the evidence record, or code to learn the contract. A contract statement that
no promise carries is invalid, and an evidence record that introduces
normative contract content outside a promise is a finding. The evidence record
records observed behavior that supports acceptance items: if a responsibility
needs its own contract, dependencies, acceptance items, code scope, or
independent verification, it is a unit, not an evidence record. A promise
has its own ID and fingerprint but is not a separate formal object family: it
has no independent lifecycle.

A promise does not certify its own content: it names its readers — consumers
that exist independently of the promise's own declaration. The named readers
are the units already reached by its `depends_on` edges, or a public boundary
outside the unit graph that the promise itself declares (a public package, a
port, a host or adapter callback). Content whose own wording places it on the
internal side (`framework/spec_writing_guide.md` §15.2) is not made observable
by being carried in a promise — a promise cannot declare a reader for content
its own wording calls internal; the narrative states that boundary as a design
decision.

Provenance is explicit: every promise, and every acceptance item that verifies
a promise, declares `source:` with the heading text of the Design Narrative
block it projects. `source` records where the contract comes from; it is not
part of the contract fingerprint. A source block change makes the projection
re-checkable without pretending the consumer contract changed.
==ATOM_END:promise_carrier_role==

## Rule

Rules carry shared constraints. Rule scope selects which complete documents a unit reviews. A clause is one separately identifiable obligation inside a rule. For example, every unit reviews a global data rule, but a read-only unit may record why its deletion clause is inapplicable.

Unit promises declare explicit contract dependencies through `depends_on`. A unit never declares a list of clauses. Full validate assesses applicability against the design and full verify assesses it against the implementation. Each gate saves its own evidence in `GATE_JUDGMENTS.rule_clauses`. An unchanged exclusion survives an edit to the obligation. A changed condition requires a new assessment. See `framework/spec_writing_guide.md` §6 and `framework/validation_cache.md` §Format.

Rules carry rule_scope in frontmatter — `rule_scope: global` or `rule_scope: bound` — which takes precedence. The id prefix (`g_rule_` for global, `b_rule_` for bound) is the fallback indicator.

- `g_rule_` / `rule_scope: global` → repository-wide rule, applies to every current-layer unit.
- `b_rule_` / `rule_scope: bound` → applies only to units that explicitly list them in `rule_refs`.

Bound rule consumers are derived from current-layer unit `rule_refs`; rule files must not store consumer lists.
