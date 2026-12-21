# go-service-skills

Claude Code skills for Go services on the house stack: fx dependency
injection, echo HTTP, gorm, ozzo-validation, and the `pkg.darkroom.id`
helpers (pantau spans, hxxp errors, intip logging, pos messaging). The skills
hold no repo-specific names. Each one tells Claude to read `go.mod` and
`internal/` to learn the module path and features of the repo it runs in.

## Skills

| Skill | What it does |
|---|---|
| `/go-service-skills:repo-architecture` | Says which layer and file new code belongs in, how to wire it into fx, how errors flow from repository to HTTP status, and the build, vet, test and lint checklist after every change. Includes a four-layer code skeleton in `references/code-skeleton.md`. |
| `/go-service-skills:design-thinking` | A ten-step design pass to run before you code an endpoint, service method or consumer handler: shapes, call graph, error classes, dependencies, boundary validation, resource scope and testability. |
| `/go-service-skills:api-doc-reverse-engineering` | Writes a spec under `docs/api/specs/` from existing code, or plans one before the code exists, including a `## Layer` call-graph section and an optional sourced `## Decisions` section. Ships the spec template in `references/TEMPLATE.md`, and `scripts/specdrift.go`, which reports routes, Layer methods and index rows that no longer match the code. |

Claude also loads a skill on its own when a request matches the skill's
description, for example "add an endpoint for X" or "document this
controller".

## Install

Run these commands in Claude Code. Replace `<source>` with this repository's
git URL, or with the path to a local clone.

```
/plugin marketplace add <source>
/plugin install go-service-skills@go-service-skills
```

The same steps from a shell:

```sh
claude plugin marketplace add <source>
claude plugin install go-service-skills@go-service-skills
```

Restart Claude Code if the skills do not appear in `/` completion.

## Update

To publish a change:

1. Edit the skills.
2. Bump `version` in `.claude-plugin/plugin.json` and in the plugin entry of
   `.claude-plugin/marketplace.json`. Keep the two equal.
3. Run `claude plugin validate .` and fix every error.
4. Commit and push.

To pick up a published change:

```sh
claude plugin marketplace update go-service-skills
claude plugin update go-service-skills@go-service-skills
```

Restart Claude Code to apply the update.

## Layout

```
.claude-plugin/
  plugin.json          plugin manifest
  marketplace.json     single-plugin marketplace, source "./"
skills/
  repo-architecture/
    SKILL.md
    references/code-skeleton.md
  design-thinking/
    SKILL.md
  api-doc-reverse-engineering/
    SKILL.md
    references/TEMPLATE.md
    scripts/specdrift.go
```
