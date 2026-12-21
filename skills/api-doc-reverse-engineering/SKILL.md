---
name: api-doc-reverse-engineering
description: Write or update an API spec document under docs/api/specs/ for a Go echo service, in a fixed template shape that ends with a Layer call-graph section. Covers reverse-engineering a spec from existing code (a controller, one endpoint, or everything a commit introduced), splitting one endpoint's doc out of a controller's doc or merging it back, adding or updating a doc's Layer section, and planning a new feature's spec in the same shape before any code exists. Also covers checking whether existing specs still match the code, with a bundled drift-check script. Use when asked to document, write a spec for, or reverse an endpoint, controller or commit into docs, or to plan or design a new feature or endpoint before coding it, even when the request never says API spec, for example "make a doc for this endpoint", "reverse this commit into docs", "merge that endpoint's doc back into its controller doc" or "make a plan for the X feature".
---

# API spec docs from code, or before code

A spec under `docs/api/specs/` documents what the code does. It does not
document what the code was meant to do or what a sibling endpoint does. Trace
every claim to a line you read, not to an inference from a similar endpoint.

The same file, shape and location also serve the other direction, which is
planning a feature's spec before its code exists. See "Planning a feature
before any code exists". A plan says so at the top of the file, so the two
directions never get confused.

## 1. Read before writing

Read the controller, the service methods it calls, the repository methods
those call, and the domain structs involved, end to end, before you write a
word. Don't infer behavior from a sibling endpoint. Two endpoints that look
alike can diverge, for example when one treats an empty result as success and
the other returns a 400. If something looks like it should exist (a health
checker, a permission check, an error mapping), grep for it and confirm it
either way. An invented claim that you must retract later is the failure this
step prevents.

## 2. Use the template's shape, read fresh

Use `docs/api/specs/TEMPLATE.md` when the repo has one. If it does not, copy
`references/TEMPLATE.md` from this skill's directory to
`docs/api/specs/TEMPLATE.md` first. The template defines the per-endpoint
block (auth table, path and query params, request body with its ozzo rules,
success response with the real envelope, error table, business rules and side
effects) and a `## Layer` section after the endpoint blocks.

Re-read the template from disk every time. Its shape changes as the
convention is refined, and a remembered version makes a doc inconsistent
with its siblings.

Read `docs/api/specs/README.md` too, when it exists. It holds the conventions
that every spec shares (envelope, auth mechanisms, error mapping), so a new
spec does not explain them again.

## 3. The `## Layer` section

It comes after the endpoint blocks and the optional "Decisions" section, and
before "Open questions". Write one
call-graph tree per endpoint, top-down from the controller handler, which is
the direction a reader traces a request. Use indented `→` arrows in a
` ```text ` fenced block, so no renderer applies another language's
highlighting, and draw no rendered diagram. The shape comes from
[this gist](https://gist.github.com/r17x/90eb2f7be93932b5693753aedb09c01a#file-ecall_graph_in_your_agents-md).

Write every call as `pkg.Type.Method`: the package name from the callee's
`package` clause, its type, and the method. Use the package name, not the
import alias a caller gives it. The fixed type names (`Controller`,
`Service`, `Repository`, `Client`) tell the layers apart when their packages
share a feature name.

```text
invoice.Controller.GetInvoice
  → account.Service.GetMyAccount
  → invoice.Service.Inquiry
    → invoice.Service.customerInquiry
      → customer.Repository.GetActiveByID
      → invoice.Repository.GetOutstanding
```

- Use the real names (`invoice.Service.Inquiry`, not
  `<feature>.Service.Inquiry`). An unexported method keeps its lowercase
  name.
- A call worth a side note (which repository or `pkg` client it hits, why it
  runs more than once, a cache, a per-item loop) gets a `//` comment at the
  end of its own line. Don't add a separate block per layer. The one tree is
  what the section documents.
- A `pkg` dependency, from the repo's own `pkg/` or from the shared
  `pkg.darkroom.id` (an HTTP client, a cache store), appears in the tree
  where it is called, like a repository call, as `<vendor>.Client.<Method>`.
  Don't move it into its own category.
- Leave out the cross-cutting calls that every method makes
  (`pantau.StartSpan`, `intip.Ctx`, logging). See section 7 of
  `/go-service-skills:design-thinking`.

When the call graph differs between production and tests, because a narrow
interface such as `store` is swapped for a fake, give the tree two labeled
parts:

```text
Production:
  order.Controller.Create
    → order.Service.Create
      → order.Repository.FindByKey
      → order.Repository.Create

Tests:
  order.Service.Create
    → order.fakeStore.FindByKey
    → order.fakeStore.Create
```

Most endpoints have no fake, so they get one unlabeled tree. Don't add a
`Tests:` part just to have one.

A controller with several endpoints gets one `## Layer` section with one
`### <METHOD> <path>` subsection per endpoint. Don't write one `## Layer` per
endpoint, and don't merge the trees into one trace that hides which endpoint
makes which call.

## 4. One doc per controller, or one endpoint split out

- **Whole controller** is the default. It keeps shared context in one file:
  one envelope, one auth story, one cache-key format.
- **Split out one endpoint** only when asked for just that endpoint, or when
  the endpoint is heavy enough (several repositories, an external client, a
  non-obvious business rule) to crowd out its siblings.
- **Merge a split doc back** once it stops earning its keep, for example when
  the endpoint is no heavier than its siblings, or when an open question is
  easier to spot with the siblings in one file. Update the README index and
  delete the standalone file. Don't keep a stale split "just in case".

Keep the index table in `docs/api/specs/README.md` in sync, with exactly one
row per spec file that exists. Its columns are File, Controller and
Endpoints. If the README is missing, create it with that table.

## 5. Open questions, only real ones

Add an "Open questions / drift noticed" entry only for something you found
while reading: an inconsistency between sibling endpoints, a TODO or FIXME, a
hardcoded value, a missing error mapping, a dead branch. If nothing stood
out, delete the section. Never invent a caveat to fill it.

## 6. Decisions, only with a source

The code shows what a rule does. It cannot show why the rule exists, and that
reason is what a reader or an agent most often lacks. The optional
`## Decisions` section records it. Each entry names the rule, the reason and
the source: a PR, a ticket, a commit message, a design discussion, or a person
who confirmed it.

Write an entry only when you have that source. Never infer a reason from the
code, because a plausible invented reason is worse than none. If you have no
sourced reasons, delete the section. When a rule looks deliberate but its
reason is unknown, ask the user, or put it in "Open questions" instead.

## 7. Check for drift

After you write or update a spec, and before you commit, run the drift check
from the service repo's root:

```sh
go run <this skill's directory>/scripts/specdrift.go
```

It needs only a Go toolchain. It parses each function that takes an
`*echo.Echo`, follows `Group` prefixes, and compares the registered routes,
the `## Layer` symbols and the README index with the specs. It exits nonzero
when it finds any of these:

| Finding | Meaning |
|---|---|
| `undocumented-route` | A registered route has no spec block. |
| `orphan-spec-block` | A spec block names a route the code no longer registers. |
| `missing-layer-method` | A `## Layer` tree names a `pkg.Type.Method` the repo does not declare. |
| `missing-readme-row` | A spec file has no row in the README index. |
| `stale-readme-row` | A README row names a spec file that does not exist. |

Fix each finding by reading the code, the same way as rule 1: document the
route, delete the dead block, or correct the tree. Never edit a spec only to
silence a finding.

The check reads paths in endpoint headings as relative to the base path unless
they already start with it, and it treats `:id` and `{id}` as the same
parameter. It skips the orphan and Layer checks for a plan, which it
recognizes by a `>` banner containing the word "plan" before the first `##`
heading. A symbol in a package outside the repo, such as a `pkg.darkroom.id`
client, is listed as unchecked, not as a finding. A warning, such as a route
path that is not a string literal or a function that takes an `*echo.Group`,
marks routes the check could not see. Check those by hand.

## Planning a feature before any code exists

A plan uses the same file, template shape and location. It is the same
document, written earlier.

- Write it to `docs/api/specs/<feature>.md`, not only to chat, even when the
  design discussion happened in chat.
- Open the file with a `>` blockquote banner that says it is a plan, not yet
  implemented, and that it must be reconciled against the code once built.
  Without the banner, the file seems to break rule 1.
- Add it to the README index at once, with `(planned, not yet implemented)`
  in the Controller column, because the controller does not exist yet.
- Put a "Files to touch" list where the `## Layer` trace would go. No call
  graph exists yet.
- Put an undecided business rule in "Open questions / drift noticed". A
  plan's open question asks which option to build. It does not report drift
  found in code.
- Record each business rule settled in the design discussion under
  "Decisions", with the discussion as its source. A plan is where the reason
  is freshest, and the code will never show it.
- The drift check skips a plan's orphan and Layer checks until the banner is
  removed, but it still reports a plan missing from the README index.
- Once the feature is built, reconcile this same file against the code, in
  place. Remove the banner and don't start a second file. From then on it is
  an ordinary spec, and the rest of this skill applies to it.

## Match the existing specs

Before you write, look in `docs/api/specs/` for one reverse-engineered spec
and one plan, and match them. A reverse-engineered spec has one block per
route under `## Endpoints`, one `## Layer` section with a
`### <METHOD> <path>` subsection per endpoint, and "Open questions" only for
real findings. A plan has the banner, a "Files to touch" list instead of
`## Layer`, and open questions that are undecided business rules.
