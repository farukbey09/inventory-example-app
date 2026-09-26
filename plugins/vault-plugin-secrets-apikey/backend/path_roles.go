package backend

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

const rolesStoragePrefix = "role/"

type apiKeyRole struct {
	Name   string        `json:"name"`
	Scopes []string      `json:"scopes"`
	TTL    time.Duration `json:"ttl"`
	MaxTTL time.Duration `json:"max_ttl"`
}

// pathRoles returns two paths: the list endpoint and the per-role CRUD endpoint.
//
// Order matters. "roles/?$" is registered first so a LIST of roles/ is not
// swallowed by the name-matching pattern below it.
func pathRoles(b *backend) []*framework.Path {
	return []*framework.Path{
		{
			Pattern: "roles/?$",
			Operations: map[logical.Operation]framework.OperationHandler{
				logical.ListOperation: &framework.PathOperation{
					Callback: b.pathRolesList,
					Summary:  "List the configured roles.",
				},
			},
			HelpSynopsis: "List the roles this engine can issue keys for.",
		},
		{
			// GenericNameRegex captures the segment as a named field, and keeps a
			// name with a slash in it from silently creating a nested path.
			Pattern: "roles/" + framework.GenericNameRegex("name"),

			Fields: map[string]*framework.FieldSchema{
				"name": {
					Type:        framework.TypeLowerCaseString,
					Description: "Name of the role.",
					Required:    true,
				},
				"scopes": {
					Type:        framework.TypeCommaStringSlice,
					Description: "Scopes granted to keys issued under this role, e.g. products:read,products:write.",
				},
				"ttl": {
					Type:        framework.TypeDurationSecond,
					Description: "Lifetime of a key issued under this role. Capped by the engine's max_ttl.",
					Default:     3600,
				},
				"max_ttl": {
					Type:        framework.TypeDurationSecond,
					Description: "Longest a key may live after renewals. Capped by the engine's max_ttl.",
					Default:     0,
				},
			},

			Operations: map[logical.Operation]framework.OperationHandler{
				logical.ReadOperation: &framework.PathOperation{
					Callback: b.pathRolesRead,
					Summary:  "Read a role.",
				},
				logical.CreateOperation: &framework.PathOperation{
					Callback: b.pathRolesWrite,
					Summary:  "Create a role.",
				},
				logical.UpdateOperation: &framework.PathOperation{
					Callback: b.pathRolesWrite,
					Summary:  "Update a role.",
				},
				logical.DeleteOperation: &framework.PathOperation{
					Callback: b.pathRolesDelete,
					Summary:  "Delete a role.",
				},
			},

			ExistenceCheck: b.roleExists,

			HelpSynopsis:    "Manage the roles keys are issued against.",
			HelpDescription: "A role fixes the scopes and the lifetime of the keys generated from creds/<name>.",
		},
	}
}

func (b *backend) roleExists(ctx context.Context, req *logical.Request, data *framework.FieldData) (bool, error) {
	role, err := b.readRole(ctx, req.Storage, data.Get("name").(string))
	if err != nil {
		return false, err
	}
	return role != nil, nil
}

func (b *backend) pathRolesList(ctx context.Context, req *logical.Request, _ *framework.FieldData) (*logical.Response, error) {
	names, err := req.Storage.List(ctx, rolesStoragePrefix)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	return logical.ListResponse(names), nil
}

func (b *backend) pathRolesRead(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	name := data.Get("name").(string)

	role, err := b.readRole(ctx, req.Storage, name)
	if err != nil {
		return nil, err
	}
	if role == nil {
		// A nil response with no error is Vault's 404.
		return nil, nil
	}

	return &logical.Response{
		Data: map[string]any{
			"name":    role.Name,
			"scopes":  role.Scopes,
			"ttl":     int64(role.TTL.Seconds()),
			"max_ttl": int64(role.MaxTTL.Seconds()),
		},
	}, nil
}

func (b *backend) pathRolesWrite(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	name := data.Get("name").(string)
	if name == "" {
		return logical.ErrorResponse("name is required"), nil
	}

	cfg, err := b.readConfig(ctx, req.Storage)
	if err != nil {
		return nil, err
	}

	role, err := b.readRole(ctx, req.Storage, name)
	if err != nil {
		return nil, err
	}
	if role == nil {
		role = &apiKeyRole{Name: name}
	}

	if raw, ok := data.GetOk("scopes"); ok {
		role.Scopes = raw.([]string)
	}
	if raw, ok := data.GetOk("ttl"); ok {
		role.TTL = time.Duration(raw.(int)) * time.Second
	}
	if raw, ok := data.GetOk("max_ttl"); ok {
		role.MaxTTL = time.Duration(raw.(int)) * time.Second
	}

	if role.TTL <= 0 {
		role.TTL = time.Hour
	}
	if role.MaxTTL == 0 {
		role.MaxTTL = cfg.MaxTTL
	}

	// The engine's ceiling is applied before the ttl/max_ttl comparison below.
	// Doing it the other way round rejects a role that asks for more than the
	// engine allows, instead of quietly capping it — and the caller gets a
	// confusing "max_ttl cannot be shorter than ttl" for values it never set.
	var warnings []string
	if role.TTL > cfg.MaxTTL {
		warnings = append(warnings, fmt.Sprintf("ttl capped to the engine max_ttl of %s", cfg.MaxTTL))
		role.TTL = cfg.MaxTTL
	}
	if role.MaxTTL > cfg.MaxTTL {
		warnings = append(warnings, fmt.Sprintf("max_ttl capped to the engine max_ttl of %s", cfg.MaxTTL))
		role.MaxTTL = cfg.MaxTTL
	}

	if role.MaxTTL < role.TTL {
		return logical.ErrorResponse("max_ttl (%s) cannot be shorter than ttl (%s)", role.MaxTTL, role.TTL), nil
	}

	if len(role.Scopes) == 0 {
		return logical.ErrorResponse("at least one scope is required"), nil
	}
	for _, scope := range role.Scopes {
		if strings.TrimSpace(scope) == "" {
			return logical.ErrorResponse("scopes cannot contain an empty value"), nil
		}
	}

	entry, err := logical.StorageEntryJSON(rolesStoragePrefix+name, role)
	if err != nil {
		return nil, fmt.Errorf("encode role: %w", err)
	}
	if err := req.Storage.Put(ctx, entry); err != nil {
		return nil, fmt.Errorf("write role: %w", err)
	}

	if len(warnings) > 0 {
		resp := &logical.Response{}
		for _, w := range warnings {
			resp.AddWarning(w)
		}
		return resp, nil
	}
	return nil, nil
}

func (b *backend) pathRolesDelete(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	name := data.Get("name").(string)

	if err := req.Storage.Delete(ctx, rolesStoragePrefix+name); err != nil {
		return nil, fmt.Errorf("delete role: %w", err)
	}

	// Keys already issued under this role are deliberately left alone: their
	// leases still exist, and Vault revokes them on schedule. Deleting them here
	// would revoke credentials without going through the lease system, which is
	// what the audit log tracks.
	return nil, nil
}

func (b *backend) readRole(ctx context.Context, storage logical.Storage, name string) (*apiKeyRole, error) {
	if name == "" {
		return nil, nil
	}

	entry, err := storage.Get(ctx, rolesStoragePrefix+name)
	if err != nil {
		return nil, fmt.Errorf("read role %q: %w", name, err)
	}
	if entry == nil {
		return nil, nil
	}

	var role apiKeyRole
	if err := entry.DecodeJSON(&role); err != nil {
		return nil, fmt.Errorf("decode role %q: %w", name, err)
	}
	return &role, nil
}
