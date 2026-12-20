---
name: repo-architecture
description: Layering, fx wiring, error mapping and verification rules for a Go service built on fx, echo, gorm and ozzo-validation with the pkg.darkroom.id helpers (pantau spans, hxxp errors, intip logging, pos messaging). Use when writing, planning or reviewing code in such a service, including adding an HTTP endpoint, an AMQP consumer handler, a service method, a repository query or an external pkg client, wiring a constructor into fx, deciding where validation or error mapping goes, or reviewing a diff for layer violations. Consult it before creating any file under internal/api, internal/service, internal/repository, internal/domain, internal/app or internal/consumer, even when the request never says architecture or layering, for example "add an endpoint for X", "create a repository for Y", "wire this service into fx" or "where should this validation go".
---

# Layered Go service architecture (fx, echo, gorm, ozzo)

A service on this stack is strictly layered. Each layer has one job and calls
only the layer directly below it. fx wires constructors together by type, so a
layer that skips its neighbor, such as a controller calling gorm, breaks the
shape of the DI graph and makes the code hard to test or swap. Decide which
layer a change belongs in before you write it.

## Discover the repo first

The rules below hold for every service on this stack. The names differ per
repo. Learn them before you write code:

- `go.mod` gives the module path, written `<module>` below.
- `cmd/` gives the binary, written `<binary>`. Its `main.go` shows how an
  entrypoint is picked.
- `ls internal/api internal/service internal/repository internal/domain`
  lists the existing features, written `<feature>`.
- `internal/app/` is the fx composition root.
- The `Makefile` has the targets named below. If one is missing, run the
  command it would wrap and say so.

## Before and after a code change

**Before** a schema change, create the migration file first. Run `make
migrate-create-table` to add or alter one table, or `make migrate-create` for
anything else. Both prompt for a name and run the `migration` binary's
`create` command, which writes an empty, correctly timestamped
`<timestamp>_<name>.up.sql` and `.down.sql` pair. Never hand-write the
filename or guess the timestamp format.

**After any change to a `.go` file**, run these steps in order before you call
the change done. A one-line edit counts.

1. `go build ./...`, then `go vet ./...`. Add `-tags=integration` when the
   change touches a file behind that build tag, such as a
   `*_integration_test.go` file.
2. `go mod tidy` as soon as you add an import. `go build` can pass off the
   module cache while `go.mod` does not list the module. `go vet ./...`
   reports the gap as `go: updates to go.mod needed`.
3. `make test`. It is not optional, and neither `go vet` nor `make lint`
   replaces it, because only tests catch behavior regressions. `make test`
   depends on `verify` (`go mod tidy && go mod verify`), so it also re-checks
   step 2. When the change touches code behind `//go:build integration`, also
   run `make test-integration`. Those tests call `t.Skip()` when
   `TEST_DATABASE_DSN` is unset, so the run costs nothing without a database.
4. `make lint`, and fix every finding. A clean `go vet` does not mean a clean
   lint. The target runs `format` (`goimports`, `gofumpt` and `gofmt -s`,
   which rewrite files in place), `golint`, `gosec` (non-failing, but read
   its output), then `lint-ci`. `lint-ci` runs `golangci-lint run` with
   `.golangci.yml` and is the step that fails CI.

If a step cannot run here (a missing `golangci-lint` or `gosec` binary, no
network to fetch it, no test database), say so in your report. Never skip it
silently and report the change as finished.

### Other Makefile targets

These are not part of the checklist:

- `make rest` runs the HTTP service locally. Export the env vars the
  `README.md` lists first.
- `make serve` restarts the REST service on every `.go` change via `fswatch`.
  A `serve-<name>` target does the same for a consumer entrypoint.
- `make show-coverage` opens the HTML report for `make test`'s
  `reports/coverage.out`.
- `make migrate-up` and `make migrate-down` apply or roll back migrations.
  They read a `MIGRATE_ARGS` env var or prompt for `-dsn` and `-dir`.
- `make generate-mock` runs `go generate ./...` with `mockery`. Rerun it after
  you change an interface that has a `//go:generate` directive or a
  `.mockery.yaml` entry. Check for either before you assume a mock exists.
- `make compile` builds the binary with `-ldflags` that set
  `config.BuildTime`, `CommitHash`, `CommitMsg`, `Branch`, `AppVersion` and
  `ReleaseVersion`. A version endpoint returns these link-time constants.
  Nothing computes them at request time.

## Layer diagram and dependency direction

One binary can serve several entrypoints, such as an HTTP API and AMQP
workers. `cmd/<binary>/main.go` picks one at runtime from a flag or config.
Every entrypoint shares the service, repository and domain layers. Only the
top layer and its `internal/app/*` composition differ.

```
cmd/<binary>/main.go            entrypoint, picks which service to run
        |
internal/app/*                  composition root: fx.New(...), config, lifecycle hooks
        |
   ,----------------+----------------.
   |                                  |
internal/api/<feature>      internal/consumer/<topic>
echo HTTP controllers       AMQP message handlers
   |                                  |
   '----------------+----------------'
                    |
internal/service/<feature>      business logic
                    |
internal/repository/<feature>   gorm persistence
                    |
internal/domain/<feature>       plain gorm model structs
```

Dependencies point downward only:

- **api** and **consumer** depend on **service**. They never import an
  `internal/repository/*` package and never build a gorm query. The only gorm
  symbol they use is `gorm.ErrRecordNotFound`, in an `errors.Is` check.
- **service** depends on **repository**, caches, and external clients under
  `pkg/` (see "External integrations"). It never imports echo or a raw AMQP
  client and never builds a gorm query. It uses gorm only for
  `gorm.ErrRecordNotFound` and for the `*gorm.DB` a repository's
  `Transaction` callback passes in. It publishes messages only through an
  injected `pos.Publisher`.
- **repository** depends on **domain** and `<module>/pkg/database`. It is the
  only layer that builds gorm queries.
- **domain** depends on nothing in the repo. It is data only: struct tags and
  `TableName()`, with no methods that have behavior.

### No dependency between entities in the same layer

A controller, service or repository never depends on a sibling in its own
layer:

- A `Service` struct never holds another `*<other>.Service`, and a service
  method never calls a method of another service. The same holds for a
  `Repository` and another `*<other>.Repository`, a `Controller` and another
  controller, and a consumer handler and another handler.
- When one request needs several services, the caller one layer up (the
  controller or the consumer handler) holds each service and calls them in
  order. It passes one result into the next as a plain value.
- When a service needs data that another repository owns, the service holds
  that repository directly. It does not go through the other service.
- A package never imports a sibling package of its own layer, not even for
  plain types, sentinel errors or pure functions. `internal/service/a` never
  imports `internal/service/b`, and the same holds for `internal/repository/*`
  and `internal/api/*`. Data that two services share moves down. Plain
  structs and constants go to `internal/domain`. Typed errors go to
  `internal/domain/errors`. A small helper is copied inline into each caller
  instead of shared (see /go-service-skills:design-thinking section 11).
- When one service needs a hook from another, such as a profile step inside
  another service's transaction, the controller builds that hook from the
  first service's exported methods and passes it in. The two services never
  see each other's types.

A sibling dependency hides the call graph inside one layer. It invites
dependency cycles that fx reports only at startup, and it makes a service test
mock another service's repositories as well as its own.

To check, confirm that no non-test `.go` file under `internal/service/<x>`
imports `internal/service/<y>`, and likewise for `internal/repository` and
`internal/api`. `go list -f '{{.ImportPath}} {{.Imports}}'
./internal/service/...` prints the imports of each package on one line.

If you are about to skip a layer (a controller building a gorm query, a
consumer handler calling a repository, a domain struct getting a
`Validate()` method), stop. The change belongs one layer over.

## Per-layer responsibilities

### Controllers in `internal/api/<feature>/controller.go`

- The struct holds `*<feature>.Service` pointers, injected through the
  constructor. Some controllers also hold an auth helper from the repo's
  `internal/hxxp` package (imported as `ihxxp`), such as
  `*ihxxp.BasicAuthCredential` or `*ihxxp.NimbusRBAC`.
- `RegisterRoutes(e *echo.Echo) error` registers an `echo.Group` and its
  routes with the middleware each route needs, such as
  `c.rbac.ValidateTokenMiddleware()`, `c.rbac.ValidatePermission(...)`,
  `c.rbac.ValidateRole(...)`, `ihxxp.ServiceBasicAuth(...)` or
  `middleware.BasicAuthWithConfig(...)`.
- Each handler method has the signature `func (c *Controller) Find(ec
  echo.Context) error` and runs these steps in order:
  1. Start a span with `pantau.StartSpan(ec.Request().Context(),
     "<Controller>.<Method>", trace.WithSpanKind(trace.SpanKindServer))`.
  2. Bind the request with `ec.Bind(&req)`. A contract that must reject
     unknown or trailing fields uses a strict decoder instead. Search the repo
     for one (`grep -rn DisallowUnknownFields internal pkg`) before you write
     one.
  3. Call `req.Validate()`.
  4. Call the service with the span's `ctx`.
  5. Map errors to `hxxp.Err*`, for example
     `hxxp.ErrBadRequest.WithInternal(err)`, `hxxp.ErrNotFound`,
     `hxxp.ErrUnprocessableEntity` or `hxxp.ErrInternalServerError`.
  6. Return success with `ec.JSON(http.StatusOK, hxxp.HTTPResponse{Status:
     ..., Message: hxxp.DefaultMessage, Data: ...})`.
- A controller never holds a `*database.GormDB` or a repository. It holds
  services only.

### Services in `internal/service/<feature>/`

- `<feature>.go` holds the `Service` struct and `NewService(...)`. The struct
  holds the repository pointers it needs. A service can compose several
  repositories, a Redis cache and a `pkg/` client.
- Request and response DTOs live in `request.go` and `response.go` in the
  service package, not in domain. ozzo-validation lives here:
  - `Validate() error` calls `validation.ValidateStruct(...)` with rules such
    as `validation.Required`, `validation.Length`, `validation.In` and
    `validation.Match` with a compiled regexp.
  - `Normalize()` trims and defaults fields before validation, for example
    paging defaults or `strings.TrimSpace`.
  - Both use a pointer receiver. `Normalize()` changes the struct, and one
    type keeps one receiver kind.
- Errors that a caller must tell apart are sentinels, `var ErrXxx =
  errors.New("...")`, declared at the top of the service file. See "Error
  handling in detail".
- Every exported method starts its own span with `pantau.StartSpan(ctx,
  "<Service>.<Method>", trace.WithSpanKind(...))`. Use `trace.SpanKindServer`
  for orchestration and `trace.SpanKindClient` for calls to repositories or
  external systems.
- A multi-table write uses the repository's `Transaction` and
  `WithTransaction` methods. Open a transaction from one repository, derive a
  `WithTransaction(tx)` copy of each repository involved, and do every write
  inside the callback.
- A service may declare a small unexported interface, such as `store`, that
  lists only the repository methods it calls. A unit test can then use a fake
  instead of a database. The constructor still takes the concrete repository,
  because fx provides it by that type. Section 9 of
  `/go-service-skills:design-thinking` shows the pattern. The interface is
  optional. Prefer it for a new service whose logic is worth testing alone.
  Don't retrofit an existing service unless asked.

### Repositories in `internal/repository/<feature>/<feature>.go`

- `Repository` wraps `*database.GormDB`. The constructor is
  `NewRepository(db *database.GormDB) *Repository`.
- Each method takes `ctx context.Context` first, starts a span with
  `trace.WithSpanKind(trace.SpanKindClient)`, and builds its query with
  `r.db.WithContext(ctx)`.
- Return gorm errors unchanged, including `gorm.ErrRecordNotFound` on a
  lookup miss. Don't wrap or swallow them. Go code often wraps with
  `fmt.Errorf("...: %w", err)` to add context, but here the service decides
  what an error means and adds any context. Wrapping in both layers would
  repeat it.
- A listing method builds its own paging (count, offset and limit, order) and
  returns a `*database.Paginator` with `TotalPage`, `PrevPage` and `NextPage`
  filled in.
- For multi-statement writes, expose `Transaction(ctx, func(tx *gorm.DB)
  error)` and `WithTransaction(tx) *Repository` so a service can coordinate
  several repositories in one DB transaction.

### External integrations in `pkg/<vendor>/`

A third-party HTTP API gets its own package under `pkg/`, named after the
vendor. It never goes under `internal/repository/`. Match an existing client
under `pkg/` when the repo has one. The package has these files:

- `<vendor>.go` holds the `Client` struct, `NewClient(config *Config)
  (*Client, error)`, and every method that calls the vendor. Build it on
  `pkg.darkroom.id/hxxp/client.HXXPClient`. Start one
  `pantau.StartSpan` per method with `trace.SpanKindClient`. Some existing
  clients use `SpanKindServer` here. That is drift, not the rule.
- `config.go` holds a plain `Config` struct with `envconfig` tags. It is
  loaded with `envconfig.Process` and provided to fx like every other config
  block.
- `request.go` and `response.go` hold the vendor's wire DTOs. Keep them apart
  from the app's domain and service types. Never reuse a domain struct as a
  vendor payload, or a vendor response as a domain struct.
- `cache.go`, when needed, holds a cache that the client owns for its own
  state, such as an auth token in an in-memory store kept apart from the
  app's shared Redis. Callers never see token handling. The client
  re-authenticates inside its own methods.
- `constant.go` holds the vendor name, path templates and other constants.

Register the client with `fx.Provide(<vendor>.NewClient)` next to the other
`pkg` client providers in `internal/app`, not in
`internal/repository/provide.go`. A service holds `*<vendor>.Client` as a
plain field. To the service, a `pkg` client plays the role of a repository.
For the same reason, the `## Layer` trace in an API spec lists it like a
repository call (see `/go-service-skills:api-doc-reverse-engineering`).

### Domain models in `internal/domain/`

- A model is a plain struct with gorm column tags and a `TableName() string`
  method. It has no business logic, no validation and no behavior beyond
  field mapping.
- Feature-specific models get their own subpackage,
  `internal/domain/<feature>/`. Shared or simple models live directly in
  `internal/domain`. Follow where the repo already puts the feature's models.

### Composition root in `internal/app/`

These files are typical:

- `app.go` defines the app and config types and builds one `fx.New(...)`
  graph per entrypoint from `repository.ProvideRepository()`,
  `service.ProvideServices()`, `provideREST()` and `provideCommons()`.
- `provide.go` holds `provideCommons()` (DB connection lifecycle, Redis, RBAC
  client) and `provideREST()` (echo server, middlewares,
  `api.ProvideControllers()`, the HTTP lifecycle hook). A service with AMQP
  also has `provideConsumer()` and `providePublisher()` here.
- `setup.go` runs bootstrapping before the fx container exists (timezone,
  logger, APM tracer and metrics) and handles graceful shutdown.
- `http_server.go` and `consumer.go` hold the `ServeableService`
  implementations that `main.go` picks between.

A new feature rarely touches this layer. Touch it only for a new
cross-cutting dependency, such as a new external client or middleware.

## fx wiring for a new feature slice

Each layer collects its constructors into one `fx.Module` in `provide.go`
(`handler.go` for api). To add a feature end to end:

1. **Domain.** Add the model structs under `internal/domain/<feature>/`, or in
   `internal/domain/` if they are trivial or shared.
2. **Repository.** Add `internal/repository/<feature>/<feature>.go` with
   `NewRepository(db *database.GormDB) *Repository` and its methods. Register
   it in `ProvideRepository()` in `internal/repository/provide.go` with
   `fx.Provide(<feature>.NewRepository)`.
3. **Service.** Add `internal/service/<feature>/<feature>.go`, `request.go`
   and `response.go`, with `NewService(repo *<feature>repo.Repository, ...)
   *Service`. Register it in `ProvideServices()` in
   `internal/service/provide.go` with `fx.Provide(<feature>.NewService)`.
4. **Controller.** Add `internal/api/<feature>/controller.go` with
   `NewController(svc *<feature>.Service, ...) *Controller` and
   `RegisterRoutes(e *echo.Echo) error`. Return `(*Controller, error)` only
   when construction can fail. fx accepts both. Register it in
   `ProvideControllers()` in `internal/api/handler.go` with the
   `AsController(...)` helper, which annotates the constructor with
   `fx.As(new(hxxp.Controller))` and ``fx.ResultTags(`group:"controllers"`)``.
   When the controller needs a named dependency, such as one specific
   basic-auth config, pass `fx.ParamTags(...)` positionally. Copy an existing
   `fx.ParamTags` entry in `handler.go`.

A consumer handler registers the same way, with `AsConsumerHandlers(...)` and
`group:"consumers"`. See "AMQP workers".

## AMQP workers

Skip this section when the repo has no `internal/consumer/`.

A worker entrypoint has its own `internal/app/*` composition, with its own
`fx.New(...)` graph and config struct. It shares the service, repository and
domain layers with REST. Its "controller" is a `pos.ConsumerHandler`, and
everything below the handler matches the REST path. Read `main.go` to find how
a worker starts and which config field names its topic, for example
`ConsumerName pos.MessageTopic`.

### Handlers in `internal/consumer/<topic>/handler.go`

- A handler implements `pkg.darkroom.id/pos.ConsumerHandler`. `Topic()
  pos.MessageTopic` returns a package constant, and `Handle(ctx
  context.Context, msg *pos.Message) error` processes one message.
- The constructor has no fixed name. Name it after its topic or feature, such
  as `New<Feature>Handler`, not a generic `NewHandler`. It takes service
  pointers, like a controller constructor.
- The span is `pantau.StartSpan(ctx, fmt.Sprintf("consumer-%s", Topic),
  trace.WithSpanKind(trace.SpanKindProducer))`. This is the one place that
  uses `SpanKindProducer`, because the span is a message being processed, not
  a client or server RPC.
- Return a non-nil error from `Handle` for a failed or retryable message.
  Never swallow an error to keep a job-pool row looking clean.

### The job-pool wrapper

Not every service has one. Look for a `jobpool` package. When present, it
decorates the raw `pos.Publisher` and `pos.Consumer` and records each publish
and consume as a durable row before and after the broker call. A crash in
mid-delivery is then recoverable instead of silently lost.

- **Publish side.** The wrapped publisher is the `pos.Publisher` named
  `publisher_with_jobpool`, wired in `providePublisher()`. It inserts a
  `job_pool` row with status `queued` before the publish and marks it `error`
  if the publish fails.
- **Consume side.** Wired in `provideConsumer()`, it wraps every handler
  passed to `Consumer.Register`. It sets the row to `processing` before your
  `Handle` runs, then to `success` or `error` from its return value.
- Write a handler as if the job pool did not exist. `provide.go` injects it
  around the handler.
- To publish from a service, inject the `pos.Publisher` tagged
  `name:"publisher_with_jobpool"` with `fx.ParamTags`, the same
  named-dependency pattern as a controller's basic-auth config. If the repo
  has no publishing call site yet, you are writing the first one. Don't
  assume an example exists.

### Adding a consumer handler

1. Add the domain, repository and service pieces as for a REST feature.
2. Add `internal/consumer/<topic>/handler.go` that implements
   `pos.ConsumerHandler`, with its own `Topic pos.MessageTopic` constant.
3. Register it in `ProvideConsumerHandlers()` in
   `internal/consumer/provider.go` with
   `AsConsumerHandlers(<topic>.New<Feature>Handler)`. It has the same shape as
   `AsController`, with `fx.As(new(pos.ConsumerHandler))` and
   ``fx.ResultTags(`group:"consumers"`)``.
4. Assign the topic to a process, as the next section describes.

### One process, one topic

A worker process subscribes to one topic. Registering a handler in the fx
group does not run it anywhere. Something must assign its topic to a deployed
process. If you add a topic, say so in your report.

Check how the repo picks the topic. In one common shape, the consumer
provider's startup hook registers only the handlers whose `Topic()` matches
the process's configured topic and logs a warning for the rest, and `main.go`
sets that topic in one `case` per entrypoint flag value. There, a new topic
needs a new `case`. A repo that reads the topic from an env var or flag does
not.

## Rules for every layer

- **Context.** Every method that does I/O takes `ctx context.Context` as its
  first parameter and passes it down. Never store `ctx` in a struct.
- **Receivers.** Use `c` for a Controller, `s` for a Service and `r` for a
  Repository, on every method of the type. A handler names its
  `echo.Context` `ec`, so `c` always means the controller and `ctx` always
  means a `context.Context`. In an existing file, keep the names it already
  uses.
- **Doc comments.** Every exported identifier has a doc comment that starts
  with its name.
- **Panics.** Never `panic` in a request path. Return an error.
- **Validation.** ozzo `Validate()`, and optionally `Normalize()`, live on
  request DTOs in the service package. The controller calls `Validate()`
  after binding and before calling the service.
- **Errors.** Repositories return gorm errors unchanged. Services translate
  them into named sentinels where needed and add their own. Controllers match
  them and map each to an `hxxp.Err*` response. See "Error handling in
  detail".
- **Observability.** Every exported method on a controller, service or
  repository opens its own `pantau.StartSpan(ctx, "<Type>.<Method>",
  trace.WithSpanKind(...))` and calls `span.RecordError(err)` before it
  returns an error. Use `SpanKindServer` for controller and service
  orchestration and `SpanKindClient` for repository and external calls. New
  code must do this. It keeps tracing useful.

## Error handling in detail

### The three-layer flow

1. **Repository.** Return gorm errors unchanged. `gorm.ErrRecordNotFound` is a
   normal signal, so pass it straight through.
2. **Service.** Declare a sentinel, `var ErrXxx = errors.New("...")`, at the
   top of the service file for every condition that a caller must tell apart
   and that is not "the record does not exist". Its message is lowercase with
   no trailing punctuation. Examples are an already-active record, an amount
   over a limit or a pending payment.
   Translate `gorm.ErrRecordNotFound` into a sentinel only when plain "not
   found" does not describe the case, such as "no active intent for this
   account" as opposed to "this account does not exist". Otherwise let it
   propagate unwrapped. Wrap any other error with
   `fmt.Errorf("<operation>: %w", err)` when the message needs context the
   span does not carry, such as which item of a loop failed. Use `%w`, not
   `%v`, so `errors.Is` and `errors.As` still see the cause. An error that
   more than one package needs goes to `internal/domain/errors`, never to a
   sibling service package.
3. **Controller.** Only the controller touches `hxxp.Err*` and
   `hxxp.HTTPError`. Match every error with `errors.Is`, or `errors.As` for a
   typed error from `internal/domain/errors`. Never compare with `==`, a type
   switch or a string match. Each one fails once an error is wrapped.

### Status-code mapping

If the repo's `docs/api/specs/README.md` has this table, keep the two in
sync. `ihxxp` is the repo's `internal/hxxp` package.

| Helper | HTTP status | Used for |
|---|---|---|
| `hxxp.ErrBadRequest` | 400 | request bind or `Validate()` failure |
| `hxxp.ErrUnauthorized` | 401 | basic-auth or JWT credential rejected |
| `ihxxp.ErrAuthorization` | 401 | missing or malformed `Authorization` header |
| `ihxxp.ErrTokenExpired` | 403 | JWT invalid or expired |
| `ihxxp.ErrNoPermission` | 403 | RBAC permission or role check failed |
| `hxxp.ErrNotFound` | 404 | `gorm.ErrRecordNotFound` or a service "not found" sentinel |
| `hxxp.ErrUnprocessableEntity` | 422 | known business-rule violation |
| `hxxp.ErrInternalServerError` | 500 | unclassified service error |

### Give each sentinel its own branch

Once a service error has a sentinel, give it its own `errors.Is` case in the
controller, even when that case maps to the same status and message as the
default. Never hide a known, intended rejection in a catch-all `else` or
`default` because the HTTP outcome happens to match today. A reader must see
every error the endpoint expects apart from the unclassified ones. If the
branch duplicates the default, say so in a short comment so a later reader
does not fold it back into the catch-all.

### Don't echo raw error text to the client

`hxxp.HTTPError.Internal`, set with `.WithInternal(err)`, keeps the real error
for logs and traces without sending it to the client. The
`DefaultHTTPErrorHandler` in `pkg.darkroom.id/hxxp` echoes `Internal`
only when Echo runs in debug mode. By default, map to a fixed `hxxp.Err*`
value with its generic bilingual message, call `.WithInternal(err)`, and log
the real text with `intip.Ctx(ctx).Error(...)`. Never put `err.Error()` in
the client-visible `message`. An unclassified error, such as an external
client failure or a raw DB error, can carry infrastructure detail.

The exception is an endpoint whose caller must tell errors apart by their
message, such as a payment channel that must distinguish "pending payment"
from "not found". That endpoint builds `hxxp.NewHTTPError(code,
hxxp.ResponseMessage{"en": err.Error(), "id": err.Error()})`. Use it only
when someone asks for it on that endpoint explicitly. Note the deviation in
the endpoint's spec under `docs/api/specs/` so nobody mistakes it for drift.

## Starting a new feature slice

`references/code-skeleton.md` has a fill-in-the-blanks skeleton for all four
layers plus the three fx wiring lines. It uses the fixed method names
(`NewRepository`, `NewService`, `NewController`, `RegisterRoutes`,
`Validate`). Read it when the feature has no close analog in the repo.

### A requirement in the spec template's shape is a complete spec

A requirement written in the API spec template's shape (see
`/go-service-skills:api-doc-reverse-engineering`) has a base path and one
`### <METHOD> <path>` block per endpoint with auth, params, request body and
validation, success response, error responses and business rules. Treat it as
complete. Don't ask for it in another format. Don't ask for the detail this
skill already fixes (gorm tags, span names, sentinel names, which
`fx.Provide` goes where). Derive the code from it:

| Spec section | Code it becomes |
|---|---|
| Base path and endpoint blocks | the controller's `RegisterRoutes` and routes |
| Auth | the middleware to attach: `ValidateTokenMiddleware`, `ValidatePermission`, `ValidateRole` or a basic-auth variant |
| Request body and validation | the `request.go` DTO with `Validate()` and `Normalize()` |
| Success response | the domain struct's fields, plus a `response.go` DTO when the response is not the persisted entity |
| Error responses | the service's sentinels and the controller's `hxxp.Err*` mapping |
| Business rules and side effects | the service method's logic |

The resulting `docs/api/specs/<feature>.md` is mostly drafted already. Still
check it against the code you wrote before you call it done. The "read before
writing" rule of `/go-service-skills:api-doc-reverse-engineering` applies. A
detail, a default or an edge case can end up different from the requirement,
and the doc describes what was built, not what was asked for.

## Match the closest analog

When unsure how to shape new code, find the closest analog in the repo and
match its structure instead of inventing a new shape. Look for three kinds:

- a simple slice with one repository, one service and one controller
- a composed slice whose service uses several repositories, a cache and an
  external client, with a write that spans a transaction
- an external integration under `pkg/`

Don't copy commented-out wiring as if it were live. For example,
`internal/hxxp/middleware.go` may hold an fx-group middleware registration
that is commented out in favor of one `newMiddlewares` function, because fx
cannot alias `echo.MiddlewareFunc` there.
