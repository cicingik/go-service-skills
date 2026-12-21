<!--
Template for documenting one API resource group (one controller).
Copy this file to <feature>.md and fill in every section.
Delete this comment block before committing.

If docs/api/specs/README.md exists, it holds the envelope, auth and error
conventions this template assumes.
-->

# <Feature name> API

- **Base path**: `/v1/<feature>`

<One or two sentences: what this resource represents and why it exists.>

## Endpoints

### `<METHOD> <path>`: <short name>

<One sentence: what it does.>

| | |
|---|---|
| **Auth** | <None / HTTP Basic (`<credential>`) / Bearer JWT (`ValidateTokenMiddleware`) / Bearer JWT + permission `<resource.action>` / Bearer JWT + role `<role>` / Service Basic Auth (`<caller group>`)> |
| **fx route name** | `<echo route .Name>` |

**Path params**

| Name | Type | Notes |
|---|---|---|
| `<id>` | `<uuid/string>` | <meaning> |

**Query params**

| Name | Type | Required | Default | Notes |
|---|---|---|---|---|
| `<name>` | `<type>` | <yes/no> | <value> | <meaning + validation rule> |

**Request body**

```json
{
  "field": "value"
}
```

| Field | Type | Required | Validation (ozzo) | Notes |
|---|---|---|---|---|
| `field` | string | yes | `validation.Required` | <meaning> |

**Success response: `200 OK`**

```json
{
  "status": 200,
  "message": { "id": "Berhasil", "en": "Success" },
  "data": { }
}
```

**Error responses**

| Condition | Status | Body `message.en` |
|---|---|---|
| <validation/bind failure> | 400 | "Failed" |
| <lookup miss> | 404 | "Data not found" |
| <business rule violation> | 422 | "Unprocessable Entity" |

**Business rules / side effects**

- <anything non-obvious the handler or service does: caching, transactions, denormalization>

---

<Repeat the "### `<METHOD> <path>`" block for every endpoint in this controller.>

## Decisions

<Optional. One entry per rule whose reason a reader cannot get from the code.
Write an entry only with a source. If there is none, delete this section.
Never infer a reason from the code.>

- **<Rule>.** <Why it exists.> Source: <PR, ticket, commit, design discussion, or person who confirmed it>.

## Layer

<One call-graph tree per endpoint, top-down from the controller handler
(the entry point), `→` arrows, `pkg.Type.Method` names, in a `text` fenced
block. Section 3 of the `/go-service-skills:api-doc-reverse-engineering` skill
has the full convention, including the Production:/Tests: split for an
endpoint whose call graph differs between them, such as one with a fake
repository swapped in. Most endpoints have no such divergence and get one
unlabeled tree, like this:>

```text
<feature>.Controller.<Handler>
  → <feature>.Service.<Method>
    → <feature>.Repository.<Method>
```

## Open questions / drift noticed

<Only fill this in if something in the code is ambiguous, inconsistent with other
endpoints, or looks unfinished (TODO/FIXME, hardcoded value, missing error
mapping). If nothing stands out, delete this section. Don't invent caveats.>
