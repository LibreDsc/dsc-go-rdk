package dsc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"strings"
)

// ExtensionManifestSchemaURI is the bundled DSC v3 extension manifest schema
// every generated extension manifest declares.
const ExtensionManifestSchemaURI = "https://aka.ms/dsc/schemas/v3/bundled/extension/manifest.json"

// ExtensionConfig declares an extension's identity.
type ExtensionConfig struct {
	// Type is the fully-qualified extension type name, e.g.
	// "MyOrg.Vault/Secrets". Same format as a resource type.
	Type string

	// Version is the extension's semantic version, e.g. "0.1.0".
	Version string

	// Description of the extension, surfaced in the manifest.
	Description string

	// Tags for discovery; each must match ^\w+$.
	Tags []string

	// Author of the extension. Empty falls back to the manager-wide author
	// set with [WithAuthor]. The extension manifest schema has no author
	// field, so the author is written to the manifest's metadata instead
	// (see [ExtensionManifest.Author]).
	Author string

	// Condition is an optional DSC expression; when it evaluates to false
	// the engine skips the extension during discovery.
	Condition string

	// DeprecationMessage marks the extension as deprecated.
	DeprecationMessage string

	// Metadata is free-form data written to the manifest's metadata field.
	Metadata map[string]any

	// ExitCodes maps provider errors to custom exit codes, checked in order.
	ExitCodes []ExitCodeRule
}

// SecretProvider retrieves secrets for the DSC secret() configuration
// function. name is the first argument of secret(); vault is the optional
// second argument and is empty when the configuration did not name one.
// Return found=false (and a nil error) when the secret does not exist, so the
// engine can ask other secret extensions.
//
// The engine transports a secret as one line of text, so a value that
// contains a line break cannot be returned; the library rejects it with an
// error instead of handing the engine a truncated secret. A value whose text
// is a JSON object reaches the configuration as a secure object rather than a
// secure string (DSC 3.4+).
type SecretProvider interface {
	GetSecret(ctx context.Context, name, vault string) (value string, found bool, err error)
}

// SecretProviderFunc adapts a function to the [SecretProvider] interface.
type SecretProviderFunc func(ctx context.Context, name, vault string) (value string, found bool, err error)

// GetSecret calls f.
func (f SecretProviderFunc) GetSecret(ctx context.Context, name, vault string) (string, bool, error) {
	return f(ctx, name, vault)
}

// ExtensionManifest is the *.dsc.extension.json document that makes an
// extension discoverable by the DSC engine.
type ExtensionManifest struct {
	SchemaURI   string `json:"$schema"`
	Type        string `json:"type"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	// Author is not a field of the extension manifest schema, and the engine
	// rejects manifests with fields it does not know. It is therefore not
	// written as a top-level field: marshaling records it as
	// metadata.author, unless Metadata already has an author entry.
	Author             string                 `json:"-"`
	Tags               []string               `json:"tags,omitempty"`
	Condition          string                 `json:"condition,omitempty"`
	DeprecationMessage string                 `json:"deprecationMessage,omitempty"`
	Secret             *ExtensionSecretMethod `json:"secret,omitempty"`
	ExitCodes          map[string]string      `json:"exitCodes,omitempty"`
	Metadata           map[string]any         `json:"metadata,omitempty"`
}

// metadataAuthorKey is the metadata entry that carries
// [ExtensionManifest.Author].
const metadataAuthorKey = "author"

// MarshalJSON writes the manifest with Author folded into the metadata field.
func (m ExtensionManifest) MarshalJSON() ([]byte, error) {
	// plain has the same fields but none of the methods, so encoding it does
	// not recurse into this method.
	type plain ExtensionManifest
	out := plain(m)
	if m.Author != "" {
		if _, exists := m.Metadata[metadataAuthorKey]; !exists {
			metadata := make(map[string]any, len(m.Metadata)+1)
			maps.Copy(metadata, m.Metadata)
			metadata[metadataAuthorKey] = m.Author
			out.Metadata = metadata
		}
	}
	return json.Marshal(out)
}

// ExtensionSecretMethod describes how the engine invokes the secret
// operation of an extension.
type ExtensionSecretMethod struct {
	Executable string      `json:"executable"`
	Args       []SecretArg `json:"args"`
}

// SecretArg is one entry of the secret method's args array: a plain string,
// the name argument {"nameArg": "--name"}, or the vault argument
// {"vaultArg": "--vault"}. The engine requires exactly one name argument and
// accepts at most one vault argument.
type SecretArg struct {
	str      string
	nameArg  string
	vaultArg string
}

// SecretStringArg builds a plain string argument.
func SecretStringArg(s string) SecretArg { return SecretArg{str: s} }

// SecretNameArg builds the argument object telling the engine to pass the
// name of the requested secret as the value of the named flag.
func SecretNameArg(flag string) SecretArg { return SecretArg{nameArg: flag} }

// SecretVaultArg builds the argument object telling the engine to pass the
// vault name as the value of the named flag. The engine leaves the flag out
// when the configuration did not name a vault.
func SecretVaultArg(flag string) SecretArg { return SecretArg{vaultArg: flag} }

// MarshalJSON emits the string or the tagged object form.
func (a SecretArg) MarshalJSON() ([]byte, error) {
	switch {
	case a.nameArg != "":
		return json.Marshal(map[string]string{"nameArg": a.nameArg})
	case a.vaultArg != "":
		return json.Marshal(map[string]string{"vaultArg": a.vaultArg})
	default:
		return json.Marshal(a.str)
	}
}

// UnmarshalJSON accepts all forms, for round-tripping manifests.
func (a *SecretArg) UnmarshalJSON(data []byte) error {
	*a = SecretArg{}
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &a.str)
	}
	var probe map[string]string
	if err := json.Unmarshal(data, &probe); err != nil || len(probe) != 1 {
		return fmt.Errorf("unsupported secret arg %s", string(data))
	}
	switch {
	case probe["nameArg"] != "":
		a.nameArg = probe["nameArg"]
	case probe["vaultArg"] != "":
		a.vaultArg = probe["vaultArg"]
	default:
		return fmt.Errorf("unsupported secret arg %s", string(data))
	}
	return nil
}

// Flags of the secret subcommand, as the manager parses them and as the
// generated manifest names them.
const (
	secretExtensionFlag = "--extension"
	secretNameFlag      = "--name"
	secretVaultFlag     = "--vault"
)

// extension is the type-erased view a Manager holds of an extension.
type extension interface {
	typeName() string
	buildManifest(executable string) *ExtensionManifest
	// runSecret writes the secret value as a single line to out, or writes
	// nothing when the secret does not exist.
	runSecret(ctx context.Context, name, vault string, out io.Writer) error
	exitCodeFor(err error, fallback ExitCode) ExitCode
}

// secretExtension is an extension with the secret capability.
type secretExtension struct {
	cfg      ExtensionConfig
	provider SecretProvider
}

// RegisterSecretExtension adds a secret extension to the manager. The
// generated manifest makes the engine call
// `<exe> secret --extension <type> --name <name> [--vault <vault>]` for the
// secret() configuration function (DSC 3.2+).
func RegisterSecretExtension(m *Manager, cfg ExtensionConfig, provider SecretProvider) error {
	if m == nil {
		return fmt.Errorf("dsc: manager must not be nil")
	}
	if provider == nil {
		return fmt.Errorf("dsc: %s: secret provider must not be nil", cfg.Type)
	}
	if err := validateIdentity("extension", cfg.Type, cfg.Version, cfg.Tags); err != nil {
		return err
	}
	return m.addExtension(&secretExtension{cfg: cfg, provider: provider})
}

// MustRegisterSecretExtension is [RegisterSecretExtension] but panics on
// configuration errors.
func MustRegisterSecretExtension(m *Manager, cfg ExtensionConfig, provider SecretProvider) {
	if err := RegisterSecretExtension(m, cfg, provider); err != nil {
		panic(err)
	}
}

// validateIdentity applies the checks every manifest kind shares: the type
// name format, a semantic version, and the tag format. kind names what is
// being validated in the error message.
func validateIdentity(kind, typeName, version string, tags []string) error {
	if !resourceTypeRegex.MatchString(typeName) {
		return fmt.Errorf("dsc: invalid %s type %q: must match <owner>[.<group>][.<area>]/<name>", kind, typeName)
	}
	if !semverRegex.MatchString(version) {
		return fmt.Errorf("dsc: %s: invalid version %q: must be a semantic version", typeName, version)
	}
	for _, tag := range tags {
		if !tagRegex.MatchString(tag) {
			return fmt.Errorf("dsc: %s: invalid tag %q: must match ^\\w+$", typeName, tag)
		}
	}
	return nil
}

func (e *secretExtension) typeName() string { return e.cfg.Type }

func (e *secretExtension) exitCodeFor(err error, fallback ExitCode) ExitCode {
	return resolveExitCode(err, e.cfg.ExitCodes, fallback)
}

// buildManifest produces the extension manifest for a binary named
// executable. The manifest uses the command form of the secret method, which
// every engine with secret support understands.
func (e *secretExtension) buildManifest(executable string) *ExtensionManifest {
	return &ExtensionManifest{
		SchemaURI:          ExtensionManifestSchemaURI,
		Type:               e.cfg.Type,
		Version:            e.cfg.Version,
		Description:        e.cfg.Description,
		Author:             e.cfg.Author,
		Tags:               e.cfg.Tags,
		Condition:          e.cfg.Condition,
		DeprecationMessage: e.cfg.DeprecationMessage,
		Secret: &ExtensionSecretMethod{
			Executable: executable,
			Args: []SecretArg{
				SecretStringArg(cmdSecret),
				SecretStringArg(secretExtensionFlag),
				SecretStringArg(e.cfg.Type),
				SecretNameArg(secretNameFlag),
				SecretVaultArg(secretVaultFlag),
			},
		},
		ExitCodes: mergeExitCodes(e.cfg.ExitCodes),
		Metadata:  e.cfg.Metadata,
	}
}

// runSecret asks the provider for the secret and writes it as one line. A
// secret that does not exist writes nothing, which the engine reads as "this
// extension does not have it". The value itself is never logged.
func (e *secretExtension) runSecret(ctx context.Context, name, vault string, out io.Writer) error {
	value, found, err := e.provider.GetSecret(ctx, name, vault)
	if err != nil {
		return err
	}
	if !found {
		Logger.Debugf("%s: secret %q not found", e.cfg.Type, name)
		return nil
	}
	if strings.ContainsAny(value, "\r\n") {
		// The engine reads the secret as a single stdout line and fails on
		// more than one; a line break inside the value cannot be transported.
		return NewExitCodeErrorf(ExitResourceError,
			"secret %q contains a line break: the DSC secret protocol transports single-line values only", name)
	}
	_, err = fmt.Fprintln(out, value)
	return err
}
