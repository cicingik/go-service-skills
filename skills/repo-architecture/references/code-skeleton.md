# New-feature code skeleton

A starting point for a new feature slice, one block per layer. Replace
`<module>` with the module path from `go.mod`, `<Feature>` with the exported
name (for example `Order`), `<feature>` with the package name (`order`), and
`<Entity>` with the domain struct name, often the same as `<Feature>`. The
function and method names are fixed, not placeholders. The fx wiring and
layering convention expect them (see `SKILL.md`).

**No dependency between entities in the same layer.** A `Repository`
constructor takes only `*database.GormDB`, plus config or clients, never
another repository. A `Service` constructor takes repositories, caches and
`pkg/` clients, never another `*<other>.Service`. A `Controller` takes
services, never another controller. A package never imports a sibling package
of its own layer, not even for types. Shared structs go to `internal/domain`,
and shared errors go to `internal/domain/errors`. When a request needs several
services, the controller holds each one and calls them in order. See "No
dependency between entities in the same layer" in `SKILL.md`.

## `internal/domain/<feature>/<feature>.go`: plain struct, no behavior

```go
package <feature>

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// <Entity> is <one line: what row this represents>.
type <Entity> struct {
	ID uuid.UUID `gorm:"column:id" json:"id"`
	// ... entity-specific columns
	CreatedAt time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt *time.Time     `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at" json:"-"`
}

// TableName returns the database table name for <Entity>.
func (<Entity>) TableName() string {
	return "<schema>.<table>"
}
```

## `internal/repository/<feature>/<feature>.go`: gorm wrapper, returns gorm errors unchanged

```go
package <feature>

import (
	"context"

	"go.opentelemetry.io/otel/trace"
	"pkg.darkroom.id/pantau"

	"<module>/internal/domain/<feature>"
	"<module>/pkg/database"
)

// Repository stores and retrieves <feature> records.
type Repository struct {
	db *database.GormDB
}

// NewRepository constructs the <feature> repository.
func NewRepository(db *database.GormDB) *Repository {
	return &Repository{db: db}
}

// GetByID returns one <feature> record by id.
func (r *Repository) GetByID(ctx context.Context, id string) (*<feature>.<Entity>, error) {
	span, ctx := pantau.StartSpan(ctx, "<Feature>Repository.GetByID", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	var found <feature>.<Entity>
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&found).Error
	if err != nil {
		return nil, err
	}

	return &found, nil
}
```

## `internal/service/<feature>/request.go`: boundary validation with ozzo

```go
package <feature>

import validation "github.com/go-ozzo/ozzo-validation/v4"

// CreateRequest is <what it creates>.
type CreateRequest struct {
	Field string `json:"field"`
}

// Validate checks the <feature> creation request fields.
func (r *CreateRequest) Validate() error {
	return validation.ValidateStruct(r,
		validation.Field(&r.Field, validation.Required),
	)
}
```

## `internal/service/<feature>/<feature>.go`: business logic, sentinel errors, one span per method

```go
package <feature>

import (
	"context"
	"errors"
	"fmt"

	"go.opentelemetry.io/otel/trace"
	"pkg.darkroom.id/pantau"
	"gorm.io/gorm"

	"<module>/internal/domain/<feature>"
	<feature>repo "<module>/internal/repository/<feature>"
)

// ErrNotFound means the <feature> record does not exist.
var ErrNotFound = errors.New("<feature> not found")

// Service owns <feature> business logic.
type Service struct {
	repo *<feature>repo.Repository
}

// NewService constructs the <feature> service.
func NewService(repo *<feature>repo.Repository) *Service {
	return &Service{repo: repo}
}

// Get returns one <feature> record. It returns ErrNotFound when the row does not exist.
func (s *Service) Get(ctx context.Context, id string) (*<feature>.<Entity>, error) {
	span, ctx := pantau.StartSpan(ctx, "<Feature>Service.Get", trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()

	entry, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		span.RecordError(err)
		return nil, fmt.Errorf("get <feature> %s: %w", id, err)
	}

	return entry, nil
}
```

## `internal/api/<feature>/controller.go`: echo controller, maps sentinel errors to `hxxp.Err*`

```go
package <feature>

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
	"go.opentelemetry.io/otel/trace"
	"pkg.darkroom.id/hxxp"
	"pkg.darkroom.id/pantau"

	ihxxp "<module>/internal/hxxp"
	"<module>/internal/service/<feature>"
)

// Controller serves the <feature> HTTP endpoints.
type Controller struct {
	service *<feature>.Service
	rbac    *ihxxp.NimbusRBAC
}

// NewController constructs the <feature> controller.
func NewController(service *<feature>.Service, rbac *ihxxp.NimbusRBAC) *Controller {
	return &Controller{service: service, rbac: rbac}
}

// RegisterRoutes registers the <feature> routes on e.
func (c *Controller) RegisterRoutes(e *echo.Echo) error {
	group := e.Group("/v1/<feature>", c.rbac.ValidateTokenMiddleware())

	group.GET("/:id", c.Find, c.rbac.ValidatePermission(`<feature>.read`)).Name = "find-<feature>"

	return nil
}

// Find returns one <feature> record.
func (c *Controller) Find(ec echo.Context) error {
	span, ctx := pantau.StartSpan(ec.Request().Context(), "<Feature>Controller.Find", trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()

	entry, err := c.service.Get(ctx, ec.Param("id"))
	if err != nil {
		span.RecordError(err)
		if errors.Is(err, <feature>.ErrNotFound) {
			return hxxp.ErrNotFound.WithInternal(err)
		}
		return hxxp.ErrInternalServerError.WithInternal(err)
	}

	return ec.JSON(http.StatusOK, hxxp.HTTPResponse{
		Status:  http.StatusOK,
		Message: hxxp.DefaultMessage,
		Data:    entry,
	})
}
```

## fx wiring: one line in each layer's existing provider, nowhere else

```go
// internal/repository/provide.go, inside ProvideRepository()
fx.Provide(<feature>.NewRepository),

// internal/service/provide.go, inside ProvideServices()
fx.Provide(<feature>.NewService),

// internal/api/handler.go, inside ProvideControllers()
fx.Provide(AsController(<feature>.NewController)),
```
