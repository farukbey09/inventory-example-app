package http

import (
	"github.com/gofiber/fiber/v3"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

// actorLocalKey is an unexported type, so no other package can overwrite the
// actor we store on the request.
type actorLocalKey struct{}

// requireActor verifies the bearer token and stores the caller on the request.
//
// Authentication happens here, in the inbound adapter, rather than in a use case:
// the use cases take an actor id and do not care how it was proven. That is what
// would let a background worker or a CLI call the same code with no token at all.
func requireActor(verifier port.TokenVerifier) fiber.Handler {
	return func(c fiber.Ctx) error {
		raw, err := domain.BearerToken(c.Get(fiber.HeaderAuthorization))
		if err != nil {
			return err
		}

		actor, err := verifier.Verify(raw)
		if err != nil {
			return err
		}

		c.Locals(actorLocalKey{}, actor)
		return c.Next()
	}
}

// actorFrom returns the caller stored by requireActor. A missing actor means a
// route was registered without the middleware, which is a wiring bug rather than
// a client error — so it fails closed with 401 instead of a nil dereference.
func actorFrom(c fiber.Ctx) (domain.Actor, error) {
	actor, ok := c.Locals(actorLocalKey{}).(domain.Actor)
	if !ok {
		return domain.Actor{}, domain.ErrInvalidToken
	}
	return actor, nil
}
