// Package http exposes the use cases over HTTP with Fiber.
package http

import (
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/domain"
)

// userResponse has no password field by construction, rather than relying on a
// json:"-" tag on the domain entity.
type userResponse struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toUserResponse(u domain.User) userResponse {
	return userResponse{
		ID:        u.ID,
		Email:     u.Email,
		Name:      u.Name,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

type listResponse struct {
	Items  []userResponse `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

func toListResponse(p port.Page, q port.ListQuery) listResponse {
	items := make([]userResponse, 0, len(p.Users))
	for _, u := range p.Users {
		items = append(items, toUserResponse(u))
	}
	return listResponse{Items: items, Total: p.Total, Limit: q.Limit, Offset: q.Offset}
}

type createUserRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (r createUserRequest) toCommand() port.CreateUser {
	return port.CreateUser{Email: r.Email, Name: r.Name, Password: r.Password}
}

// updateUserRequest uses pointers to tell "field omitted" from "field set to
// empty", which is what PATCH depends on.
type updateUserRequest struct {
	Email    *string `json:"email"`
	Name     *string `json:"name"`
	Password *string `json:"password"`
}

func (r updateUserRequest) toCommand(id uuid.UUID) port.UpdateUser {
	return port.UpdateUser{ID: id, Email: r.Email, Name: r.Name, Password: r.Password}
}

type verifyCredentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type verifyCredentialsResponse struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
}

func toVerifyResponse(u domain.User) verifyCredentialsResponse {
	return verifyCredentialsResponse{ID: u.ID, Email: u.Email, Name: u.Name}
}
