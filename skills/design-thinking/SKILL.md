---
name: design-thinking
description: A design pass to run before writing a new endpoint, service method or AMQP consumer handler in a Go service built on fx, echo, gorm and ozzo-validation. It reads the method signature as the contract, names the data shapes, draws the happy-path call graph, classifies every error into sentinels and typed errors matched with errors.Is and errors.As, declares dependencies as fx constructor params, validates at the ozzo boundary, keeps tracing and auth out of the logic, scopes resources with fx.Lifecycle and defer, and makes dependencies swappable for tests through small interfaces the consumer declares. Run it before /go-service-skills:repo-architecture, which decides which files the code lands in. Also use it to review whether a diff tangles error handling into the happy path, leaves an error unclassified, or wires one service or repository to a sibling, and to decide how a new data flow should be structured before coding it.
---

# Design thinking before code

Every service method on this stack has one signature shape. Read it as the
design:

```go
// Create stores a new order. It returns ErrDuplicateKey when the key is taken.
func (s *Service) Create(ctx context.Context, req CreateRequest) (*domain.Order, error)
```

- `*domain.Order` is what success returns.
- `error` is what can fail. The doc comment names the errors a caller can
  tell apart. Any other error is unclassified.
- The `*Service` fields are what the method needs. `NewService` takes each
  one as a parameter.
- `ctx` carries the deadline, cancellation and trace span. It is always the
  first parameter and never a struct field.

The compiler checks those types. Nothing fails the build if you skip a rule
below, so you enforce each one by convention.

Sections 4 and 9 match conventions the house stack already follows. Use this
pass to keep them deliberate instead of accidental.

## The pipeline

Answer each question in order before you write code.

```
PROBLEM
  -> What are the shapes?                 domain structs, DTOs, sentinel errors, the method signature
  -> What is the happy path?              controller -> service -> repository -> domain, as a call graph
  -> One value, or many or ongoing?       single struct, database.Paginator, or a cache with a TTL
  -> Where can it break?                  classify every error: retry, escape hatch, die
  -> What does each piece need?           fx constructor params, the dependency graph
  -> Where does untrusted data enter?     ozzo Validate() and Normalize() on the service DTO
  -> What wraps this without changing it? middleware, pantau.StartSpan, never inline in the logic
  -> What resources need cleanup?         fx.Lifecycle for the app, defer for one call
  -> Can I swap a dependency to test it?  a small interface the service declares
  -> Is the happy path tangled?           one error check per call, nothing more
  -> Should this be its own function?     two callers from another layer, or a lint limit
  -> Does it need a type parameter?       no; only a human adds generics
  -> Does it take a function parameter?   no, unless a library API requires it
  -> CODE
```

## 1. Name the shapes first

Before you write a handler, name the nouns: the domain structs
(`internal/domain/...`), the request and response DTOs
(`internal/service/<feature>/request.go`), the sentinel errors the service
needs, and any status or level constants. A sentinel looks like
`var ErrNotFound = errors.New("order not found")`. It is exported, its name
starts with `Err`, and its message is lowercase with no trailing punctuation.
Then write the method signature. You cannot draw the call graph until these
exist. Write the structs first, even as a rough draft, to decide what flows
through the system before you decide how.

Pick field types whose zero value means something. A nil slice is an empty
list, and an empty string fails `validation.Required`. Use a pointer only when
"absent" must differ from the zero value, as in `UpdatedAt *time.Time`.

## 2. Draw the happy path as a call graph

The call graph always has the shape `controller -> service -> repository ->
domain`. `/go-service-skills:repo-architecture` has the full layering rules.
Draw which methods call which before you write any of them. Each arrow is a
method call through a struct field, so the drawing also lists the fields each
struct needs. If the drawing has a controller calling gorm or a repository
calling a service, the drawing is wrong. Fix the drawing, not the rule. An
arrow between two boxes of the same layer, such as a service calling another
service or a repository calling another repository, is also wrong. Move that
orchestration up into the controller or consumer handler.

## 3. One value, or many, or ongoing?

- **One value.** `func (s *Service) Get(ctx context.Context, id string) (*T,
  error)`. Most methods are this kind.
- **Many values, paged.** Return a `database.Paginator`, or use the
  `gorm-cursor-paginator` plugin when `go.mod` has it.
- **Time-bounded or worth deduplicating.** Cache it, for example in Redis with
  a TTL. A failed cache write is logged, not propagated.

Decide this before you write the signature. A one-shot method that later
needs paging changes the signature for every caller.

## 4. Classify every error

Every error a function can produce is one of three kinds:

- **Retry.** A transient failure, such as a network timeout or lock
  contention. Unless the repo has a retry wrapper, decide whether the caller
  should retry a flaky call (an external HTTP client, AMQP) and say so in a
  comment. Never swallow a transient failure as if it were permanent. A
  canceled or expired `ctx` is not transient. Check `ctx.Err()` before a retry
  and stop when it is non-nil.
- **Escape hatch.** A recoverable failure. Return an alternative or degrade.
  A failed cache write is logged and the method still returns its result. A
  non-critical side effect never fails the whole request.
- **Die.** A defect, not a domain outcome. `envconfig.Process` failing at
  startup is a legitimate die, because the binary cannot run and exits. Die
  only at the edges (startup, impossible states). Never `panic` or call
  `log.Fatal` in a request path. Return the error instead.

Each layer remaps the errors it receives. The repository returns the raw error
(`gorm.ErrRecordNotFound`). The service remaps it to a sentinel it owns
(`ErrNotFound`), or wraps it with `fmt.Errorf("get order %s: %w", id, err)`
when the message needs context. The controller matches with `errors.Is`, or
`errors.As` for a typed error, and remaps to the HTTP-facing error
(`hxxp.ErrNotFound`, `hxxp.ErrUnprocessableEntity`). Never compare errors with
`==` or by `err.Error()` text. Both fail once an error is wrapped. Each layer
knows only the errors it received, never what originated two layers down. It
is the most important rule to keep when you add code.

**Divergent strategy.** When two calls in one method need different handling,
one aborting and one degrading, handle the degrading call inline instead of in
a shared error check. This should be rare. If you need it more than once in a
method, the method does two things. Section 11 decides whether that becomes
a new function.

## 5. Declare what each piece needs

A dependency is a struct field, and the constructor takes it as a parameter.
fx calls each constructor with the parameters it lists and resolves the whole
graph at startup. When a type is missing, fx fails and names it. That check
runs at startup, not compile time, but it is real. A service that gains a
repository dependency that `provide.go` does not register stops the app at
startup instead of misbehaving. The fx wiring section of
`/go-service-skills:repo-architecture` says where each layer registers its
constructors.

Keep dependencies out of package-level variables and `init()`. fx cannot see
a global client, and a test cannot swap it.

## 6. Trust nothing until the boundary says so

The boundary is ozzo's `Validate()`, plus `Normalize()` when present, in the
service package's `request.go`. The controller calls it right after binding.
Before `Validate()` returns nil, every field is untrusted. After it returns
nil, trust the struct for the rest of the call graph. Don't re-validate a
field three layers down "just in case". For a contract that must be
unambiguous, decode strictly and reject unknown and trailing JSON fields.

## 7. Wrap behavior without rearranging the logic

Attach cross-cutting concerns (auth, RBAC, tracing, body limits) as middleware
(`echo.MiddlewareFunc` on the route) or as a wrapper at the top of the
function (`pantau.StartSpan(...)` followed by `defer span.End()`). Never inline
them in the business logic. An `if traced { ... }` in the middle of a method
belongs in a middleware or at the function boundary. The span travels in
`ctx`, so a method that drops `ctx` also drops the trace. Open the span at
the top of the method that holds the logic. Never split a method into a
public one that only opens the span and a private one that does the work.

## 8. Scope every resource

Release what you acquire, by structure and not by habit, at the end of the
resource's lifetime. An app-lifetime resource (a DB pool, the echo server, an
AMQP connection) gets `fx.Lifecycle` `OnStart` and `OnStop` hooks. In
`internal/app/provide.go`, the gorm DB provider connects in `OnStart` and
closes in `OnStop`, and the echo server and AMQP consumer hooks follow the
same shape. A one-call resource (a span, an HTTP response body) is released
with `defer` right after it is acquired and its error is checked. A DB
transaction goes through the repository's `Transaction` callback, which
commits on nil and rolls back on an error. Never open an app-lifetime
connection in a request handler and close it with `defer`. It then lives only
as long as that one request.

## 9. Make it swappable so you can test it

Declare a small interface in the service package that lists only the
repository methods the service calls. The consumer owns the interface. The
repository never names it, because Go satisfies an interface implicitly.

```go
// store is what Service needs from the order repository.
type store interface {
	FindByKey(ctx context.Context, key string) (*domain.Order, error)
	Create(ctx context.Context, o *domain.Order) error
}

var _ store = (*orderrepo.Repository)(nil)

// NewService takes the concrete repository, because fx provides that type.
func NewService(repo *orderrepo.Repository) *Service {
	return &Service{store: repo}
}
```

The Go guideline "accept interfaces, return structs" would have `NewService`
take a `store`. The house fx wiring wins, because fx matches a parameter by
its exact type and `provide.go` provides `*orderrepo.Repository`. The field
holds the interface, and the `var _` line makes the compiler check that the
repository satisfies `store`. A test in the same package builds
`&Service{store: fake}` and runs a table with one row per error class from
step 4. Each row sets what the fake returns and the error the method must
return, checked with `errors.Is`.

A service that holds concrete `*<feature>repo.Repository` fields can only be
tested against a real or test database. That is acceptable for a thin service.
If a service's logic is worth testing alone, use the interface from the start.
Retrofitting it later changes every call site.

## 10. Keep the happy path straight

Write the method body as the straight-line success flow. Call the dependency,
check its error at once, and continue. Put one `if err != nil { ... }` right
after each call and nothing else in that check. Return early, and write no
`else` after a `return`. If a call needs more (extra logging, branches,
retries), the method does too much. Rework the flow first. Section 11
decides whether part of it becomes a new function.

## 11. Split a function only for callers in another layer

A new function needs two or more callers from another layer. A repository
method called by two services, or a service method called by two controllers,
is its own function. Code whose callers all sit in the same layer stays
inline in each caller, even when that repeats a few lines. That covers private
helpers in the same package and code shared by sibling packages of one layer.

Layer boundaries themselves are not splits. The controller handler, the
service method and the repository method each stay a function even with one
caller, because the layering in /go-service-skills:repo-architecture requires
them.

The repository's lint limits win over this rule. When inlining would push a
function past a limit in `.golangci.yml`, such as `funlen` (lines and
statements), `gocyclo` (complexity) or `dupl` (repeated blocks), extract a
same-layer helper. Extract only what brings the function back under the limit:
the largest block that repeats, or the one that carries most of the branches.
Keep everything else inline. Run the linter after inlining to find out what
has to come out.

A block of a few lines is too small to extract, even for a lint limit. When the
only way under `dupl` is a helper that small, such as the span, cache header
and actor lines that open every handler, keep the code inline and suppress the
hit on each function with a reason, which `nolintlint` requires:
`//nolint:dupl // each read handler stays inline; the shared steps are too small to extract`.
Suppress only `dupl` this way, never `gocyclo` or `funlen`.

When you review a diff, inline every function that fails this rule and is not
needed for a lint limit: one-caller helpers, pass-through wrappers, span-only
wrappers and same-layer helpers.

## 12. Do not write generics

Write concrete types. Do not add a type parameter (`func f[T any]`,
`type Box[T any]`) to a new or existing function or type, even when it would
remove repetition. Repeat the code for each concrete type instead. When a lint
limit forces a helper (section 11), write it for the concrete type it serves.

Only a human adds a generic. When the code already has one, leave it as it is:
do not change its signature, its constraints, its body or its callers' type
arguments, and do not replace it with concrete code. Touch it only when the
user explicitly asks for that generic to change. If a task seems to need a new
generic or a change to an existing one, stop and ask instead.

When you review a diff, flag every type parameter it adds and every change to
an existing generic that the user did not ask for.

## 13. Do not take a function as a parameter

A parameter is a value, a struct or a small interface, not a function. Do not
write `func f(get func(ctx context.Context) (T, error))` to share the steps
around a call. Make the call where it happens and pass its result on. When a
lint limit (section 11) needs the shared steps out, split them into helpers that
take and return values, for example one helper before the call and one after it.

The exceptions are APIs that take a callback and that you do not own: a
repository `Transaction(ctx, func(tx *gorm.DB) error)`, `validation.By`, an echo
handler or middleware, `sort.Slice`, a `defer func() { ... }()`. Pass a closure
there and keep it short. Do not add a new function parameter to code you own
to look like them.

When you review a diff, flag every new function-typed parameter outside those
APIs.
