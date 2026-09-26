package backend

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

const configStoragePath = "config"

const (
	defaultKeyPrefix = "inv"
	defaultMaxTTL    = 24 * time.Hour
)

type engineConfig struct {
	KeyPrefix string        `json:"key_prefix"`
	MaxTTL    time.Duration `json:"max_ttl"`
}

func pathConfig(b *backend) *framework.Path {
	return &framework.Path{
		Pattern: "config",

		Fields: map[string]*framework.FieldSchema{
			"key_prefix": {
				Type:        framework.TypeString,
				Default:     defaultKeyPrefix,
				Description: "Prefix put in front of every generated key, to make its origin obvious in logs.",
			},
			"max_ttl": {
				Type:        framework.TypeDurationSecond,
				Default:     int(defaultMaxTTL.Seconds()),
				Description: "Upper bound on any role's TTL. A role asking for more is capped at this value.",
			},
		},

		Operations: map[logical.Operation]framework.OperationHandler{
			logical.ReadOperation: &framework.PathOperation{
				Callback: b.pathConfigRead,
				Summary:  "Read the engine configuration.",
			},
			logical.CreateOperation: &framework.PathOperation{
				Callback: b.pathConfigWrite,
				Summary:  "Configure the engine.",
			},
			logical.UpdateOperation: &framework.PathOperation{
				Callback: b.pathConfigWrite,
				Summary:  "Update the engine configuration.",
			},
			logical.DeleteOperation: &framework.PathOperation{
				Callback: b.pathConfigDelete,
				Summary:  "Reset the engine configuration to its defaults.",
			},
		},

		// ExistenceCheck decides whether an incoming write is a Create or an
		// Update. Without it Vault cannot tell the two apart and rejects the
		// request with "unsupported operation".
		ExistenceCheck: b.configExists,

		HelpSynopsis:    "Configure the apikey secrets engine.",
		HelpDescription: "Engine-wide settings: the prefix applied to generated keys and the ceiling on role TTLs.",
	}
}

func (b *backend) configExists(ctx context.Context, req *logical.Request, _ *framework.FieldData) (bool, error) {
	entry, err := req.Storage.Get(ctx, configStoragePath)
	if err != nil {
		return false, fmt.Errorf("read configuration: %w", err)
	}
	return entry != nil, nil
}

func (b *backend) pathConfigRead(ctx context.Context, req *logical.Request, _ *framework.FieldData) (*logical.Response, error) {
	cfg, err := b.readConfig(ctx, req.Storage)
	if err != nil {
		return nil, err
	}

	return &logical.Response{
		Data: map[string]any{
			"key_prefix": cfg.KeyPrefix,
			"max_ttl":    int64(cfg.MaxTTL.Seconds()),
		},
	}, nil
}

func (b *backend) pathConfigWrite(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	cfg, err := b.readConfig(ctx, req.Storage)
	if err != nil {
		return nil, err
	}

	// GetOk distinguishes "field absent" from "field set to its zero value",
	// which is what makes a partial update possible.
	if raw, ok := data.GetOk("key_prefix"); ok {
		cfg.KeyPrefix = raw.(string)
	}
	if raw, ok := data.GetOk("max_ttl"); ok {
		cfg.MaxTTL = time.Duration(raw.(int)) * time.Second
	}

	if cfg.KeyPrefix == "" {
		// logical.ErrorResponse is a 400 to the caller; returning a Go error
		// instead would be a 500 and would read as a plugin fault.
		return logical.ErrorResponse("key_prefix cannot be empty"), nil
	}
	if cfg.MaxTTL <= 0 {
		return logical.ErrorResponse("max_ttl must be positive"), nil
	}

	entry, err := logical.StorageEntryJSON(configStoragePath, cfg)
	if err != nil {
		return nil, fmt.Errorf("encode configuration: %w", err)
	}
	if err := req.Storage.Put(ctx, entry); err != nil {
		return nil, fmt.Errorf("write configuration: %w", err)
	}

	return nil, nil
}

func (b *backend) pathConfigDelete(ctx context.Context, req *logical.Request, _ *framework.FieldData) (*logical.Response, error) {
	if err := req.Storage.Delete(ctx, configStoragePath); err != nil {
		return nil, fmt.Errorf("delete configuration: %w", err)
	}
	return nil, nil
}

// readConfig returns the stored configuration, or the defaults when the engine
// has never been configured — so roles and creds work out of the box.
func (b *backend) readConfig(ctx context.Context, storage logical.Storage) (engineConfig, error) {
	cfg := engineConfig{KeyPrefix: defaultKeyPrefix, MaxTTL: defaultMaxTTL}

	entry, err := storage.Get(ctx, configStoragePath)
	if err != nil {
		return engineConfig{}, fmt.Errorf("read configuration: %w", err)
	}
	if entry == nil {
		return cfg, nil
	}
	if err := entry.DecodeJSON(&cfg); err != nil {
		return engineConfig{}, fmt.Errorf("decode configuration: %w", err)
	}
	return cfg, nil
}
