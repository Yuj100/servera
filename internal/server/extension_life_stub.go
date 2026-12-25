package server

import (
	"context"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v4"
)

// TODO(ext-life): this file stands in for extension_life.go, which replaces all of it.

// ExtensionUpdate says that there is a newer version.
type ExtensionUpdate struct {
	Version string `json:"version"`
}

// extensionLife fills in what installing and removing know: settings, address, update and what is left.
func (s *Server) extensionLife(_ context.Context, _ *extension, v *Extension) error {
	v.Settings = []ExtensionSetting{}
	return nil
}

// extensionPublicURL is the extension's own address, or "" where it has none.
func (s *Server) extensionPublicURL(context.Context, *extension) string { return "" }

// extensionLeft removes an extension that has cleaned up.
func (s *Server) extensionLeft(ctx context.Context, e *extension) error {
	if _, err := s.store.db.Exec(ctx, `DELETE FROM extensions WHERE id=$1`, e.ID); err != nil {
		return err
	}
	s.extensions.forget(e.ID)
	s.publishExtension(e.ID, "extension.remove")
	return nil
}

// readExtensionFile reads what a Compose file says about its extension.
func readExtensionFile(file string) (extension, error) {
	var doc struct {
		Servera struct {
			Name      string `yaml:"name"`
			Extension *struct {
				Contract    int      `yaml:"contract"`
				Level       int      `yaml:"level"`
				Version     string   `yaml:"version"`
				About       string   `yaml:"about"`
				Permissions []string `yaml:"permissions"`
				Links       []string `yaml:"links"`
				Public      *int     `yaml:"public"`
				Variables   []string `yaml:"variables"`
			} `yaml:"extension"`
		} `yaml:"x-servera"`
	}
	if err := yaml.Unmarshal([]byte(file), &doc); err != nil {
		return extension{}, validationError{fmt.Errorf("the file cannot be read: %w", err)}
	}
	x := doc.Servera.Extension
	if x == nil {
		return extension{}, validationError{errors.New("the file has no x-servera.extension")}
	}
	name, err := givenName(doc.Servera.Name, 60)
	if err != nil {
		return extension{}, err
	}
	for _, p := range x.Permissions {
		if _, ok := extensionPermissions[p]; !ok {
			return extension{}, validationError{fmt.Errorf("%q is no permission", p)}
		}
	}
	return extension{Name: name, About: x.About, Version: x.Version, Contract: x.Contract, Level: x.Level, Permissions: x.Permissions,
		Links: x.Links, VariableNames: x.Variables, PublicPort: x.Public, Compose: file}, nil
}
