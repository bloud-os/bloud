// SPDX-License-Identifier: AGPL-3.0-only

package pluginboundary

import (
	"fmt"
	"log/slog"
	"net/rpc"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// secretsServer serves one app's credentials to one plugin process.
//
// Every method is bound to the app the host passed at construction. No method
// accepts an app name, so the wire cannot express a cross-app read or write.
// This is the enforcement point for the secret scope, and it is why the
// protocol moved to V2: the in-process SDK takes an app name on every call.
type secretsServer struct {
	provider configurator.AppSecretsProvider
	app      string
	logger   *slog.Logger
}

func (s *secretsServer) GenerateAppAdminPassword(_ Empty, resp *string) error {
	v, err := s.provider.GenerateAppAdminPassword(s.app)
	if err != nil {
		return err
	}
	*resp = v
	return nil
}

func (s *secretsServer) GetAppSecret(key string, resp *string) error {
	*resp = s.provider.GetAppSecret(s.app, key)
	return nil
}

func (s *secretsServer) SetAppSecret(args SetSecretArgs, _ *Empty) error {
	return s.provider.SetAppSecret(s.app, args.Key, args.Value)
}

func (s *secretsServer) DeleteAppSecrets(_ Empty, _ *Empty) error {
	return s.provider.DeleteAppSecrets(s.app)
}

func (s *secretsServer) GetAppContractValue(args ContractValueArgs, resp *string) error {
	*resp = s.provider.GetAppContractValue(s.app, args.Contract, args.Key)
	return nil
}

func (s *secretsServer) SetAppContractValue(args ContractValueArgs, _ *Empty) error {
	return s.provider.SetAppContractValue(s.app, args.Contract, args.Key, args.Value)
}

// rpcSecrets is the plugin-side adapter. It satisfies
// configurator.AppSecretsProvider, so a configurator compiled against the SDK
// calls it exactly as it calls the host store today.
//
// The app name in each call is checked against the scope the host granted. The
// check is defence in depth, not the boundary: the host's secretsServer has no
// app parameter, so a call that got past this adapter still could not reach
// another app.
type rpcSecrets struct {
	client *rpc.Client
	ownApp string
	logger *slog.Logger
}

// compile-time assertion: the adapter is a drop-in for the SDK interface.
var _ configurator.AppSecretsProvider = (*rpcSecrets)(nil)

// ErrSecretScope reports a call that named an app outside the granted scope.
type ErrSecretScope struct {
	App   string
	Scope string
	Op    string
}

func (e *ErrSecretScope) Error() string {
	return fmt.Sprintf("%s: app %q is outside the granted secret scope %q", e.Op, e.App, e.Scope)
}

func (s *rpcSecrets) check(app, op string) error {
	if app == s.ownApp {
		return nil
	}
	s.logger.Error("refused a secret call outside the granted scope", "op", op, "app", app, "scope", s.ownApp)
	return &ErrSecretScope{App: app, Scope: s.ownApp, Op: op}
}

func (s *rpcSecrets) GenerateAppAdminPassword(appName string) (string, error) {
	if err := s.check(appName, "GenerateAppAdminPassword"); err != nil {
		return "", err
	}
	var out string
	if err := s.client.Call(rpcService+".GenerateAppAdminPassword", Empty{}, &out); err != nil {
		return "", err
	}
	return out, nil
}

// GetAppSecret returns "" for an out-of-scope call. The SDK signature has no
// error return, and the "" contract already means "not published", so a
// consumer stays safe by doing what it already does with an empty secret: write
// nothing.
func (s *rpcSecrets) GetAppSecret(appName, key string) string {
	if err := s.check(appName, "GetAppSecret"); err != nil {
		return ""
	}
	var out string
	if err := s.client.Call(rpcService+".GetAppSecret", key, &out); err != nil {
		s.logger.Warn("reading a secret failed", "app", s.ownApp, "key", key, "error", err)
		return ""
	}
	return out
}

func (s *rpcSecrets) SetAppSecret(appName, key, value string) error {
	if err := s.check(appName, "SetAppSecret"); err != nil {
		return err
	}
	return s.client.Call(rpcService+".SetAppSecret", SetSecretArgs{Key: key, Value: value}, &Empty{})
}

func (s *rpcSecrets) SetAppContractValue(appName, contract, key, value string) error {
	if err := s.check(appName, "SetAppContractValue"); err != nil {
		return err
	}
	return s.client.Call(rpcService+".SetAppContractValue",
		ContractValueArgs{Contract: contract, Key: key, Value: value}, &Empty{})
}

func (s *rpcSecrets) GetAppContractValue(appName, contract, key string) string {
	if err := s.check(appName, "GetAppContractValue"); err != nil {
		return ""
	}
	var out string
	if err := s.client.Call(rpcService+".GetAppContractValue",
		ContractValueArgs{Contract: contract, Key: key}, &out); err != nil {
		s.logger.Warn("reading a contract value failed", "app", s.ownApp, "error", err)
		return ""
	}
	return out
}

func (s *rpcSecrets) DeleteAppSecrets(appName string) error {
	if err := s.check(appName, "DeleteAppSecrets"); err != nil {
		return err
	}
	return s.client.Call(rpcService+".DeleteAppSecrets", Empty{}, &Empty{})
}
