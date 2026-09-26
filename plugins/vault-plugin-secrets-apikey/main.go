// Command vault-plugin-secrets-apikey is an external Vault secrets engine.
//
// It does not run inside Vault. Vault launches this binary as a separate process
// and talks to it over gRPC, which is why a plugin that panics takes down only
// itself. The handshake is negotiated through environment variables Vault sets on
// the child process, so running this binary by hand does nothing useful.
package main

import (
	"log"
	"os"

	hclog "github.com/hashicorp/go-hclog"
	"github.com/hashicorp/vault/api"
	"github.com/hashicorp/vault/sdk/plugin"

	"github.com/farukbey09/inventory-example-app/plugins/vault-plugin-secrets-apikey/backend"
)

func main() {
	apiClientMeta := &api.PluginAPIClientMeta{}
	flags := apiClientMeta.FlagSet()
	if err := flags.Parse(os.Args[1:]); err != nil {
		log.Fatal(err)
	}

	// Vault passes the TLS configuration it expects the plugin to use for the
	// gRPC connection; VaultPluginTLSProvider derives it from the flags above.
	tlsConfig := apiClientMeta.GetTLSConfig()
	tlsProviderFunc := api.VaultPluginTLSProvider(tlsConfig)

	logger := hclog.New(&hclog.LoggerOptions{
		Level:      hclog.Info,
		JSONFormat: true,
	})

	// ServeMultiplex, not Serve: multiplexing lets one plugin process back several
	// mounts of the same engine instead of Vault starting a process per mount.
	err := plugin.ServeMultiplex(&plugin.ServeOpts{
		BackendFactoryFunc: backend.Factory,
		TLSProviderFunc:    tlsProviderFunc,
		Logger:             logger,
	})
	if err != nil {
		logger.Error("plugin shutting down", "error", err)
		os.Exit(1)
	}
}
