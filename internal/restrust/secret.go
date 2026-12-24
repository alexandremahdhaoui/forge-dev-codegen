package restrust

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
)

const (
	secretKey      = "x-secret"
	storedPrefix   = "Stored"
	shortestSecret = 32
)

var cratesOfADigest = []string{"aws-lc-rs"}

func checkSecretPlaces(value any, place []string, schemas map[string]schema) error {
	switch held := value.(type) {
	case []any:
		for at, item := range held {
			if err := checkSecretPlaces(item, append(slices.Clone(place), strconv.Itoa(at)), schemas); err != nil {
				return err
			}
		}
	case map[string]any:
		if declared, named := held[secretKey]; named && !namesProperties(place) {
			if err := checkSecretPlace(declared, place, schemas); err != nil {
				return err
			}
		}

		for _, key := range sortedKeys(held) {
			if err := checkSecretPlaces(held[key], append(slices.Clone(place), key), schemas); err != nil {
				return err
			}
		}
	}

	return nil
}

func namesProperties(place []string) bool {
	return !isPropertyOfASchema(place) && len(place) > 0 && place[len(place)-1] == "properties"
}

func isPropertyOfASchema(place []string) bool {
	return len(place) == 5 && place[0] == "components" && place[1] == "schemas" && place[3] == "properties"
}

func checkSecretPlace(declared any, place []string, schemas map[string]schema) error {
	where := strings.Join(place, ".")

	if !isPropertyOfASchema(place) || len(schemas[place[2]].Store) == 0 {
		return fmt.Errorf("reading %s: x-secret generates nothing here, it belongs on a property of a schema with x-store", where)
	}

	if declared != true {
		return fmt.Errorf("reading %s: x-secret is %v, the only value is true, remove the key when the property holds no secret", where, declared)
	}

	return nil
}

func checkSecretField(f Field) error {
	const rule = "a stored secret is a required property of type string"

	switch {
	case !f.Secret:
		return nil
	case f.Type.Kind != "string":
		return fmt.Errorf("x-secret is declared on a property of type %s, %s", f.Type.Kind, rule)
	case f.Type.Nullable:
		return fmt.Errorf("x-secret is declared on a property that allows null, %s", rule)
	case f.Optional:
		return fmt.Errorf("x-secret is declared on an optional property, %s", rule)
	case f.Format == "password":
		return errors.New("x-secret is declared beside format password, SHA-256 is too fast for a password, a password needs a slow function such as argon2")
	case len(f.Type.Bounds.Enum) > 0:
		return errors.New("x-secret is declared beside enum, a stored secret is a random text and nobody can list its values")
	case f.Type.Bounds.MaxLength != nil && *f.Type.Bounds.MaxLength < shortestSecret:
		return fmt.Errorf("x-secret is declared beside maxLength %d, a stored secret holds at least 128 random bits and needs a maxLength of %d or more", *f.Type.Bounds.MaxLength, shortestSecret)
	default:
		return nil
	}
}

func checkSecretsOfStore(name string, store *Store, fields []Field) error {
	for _, f := range fields {
		if !f.Secret {
			continue
		}

		declared := fmt.Sprintf("reading schema %q: x-secret is declared on property %q, which is", name, f.Name)

		if f.Name == store.Key {
			return fmt.Errorf("%s the x-store key, and every error of the store names the key", declared)
		}

		if store.Order != nil && f.Name == store.Order.Name {
			return fmt.Errorf("%s the x-store order, and the order of digests means nothing", declared)
		}

		if !slices.ContainsFunc(store.Lookups, func(l Lookup) bool { return slices.Contains(l.By, f.Name) }) {
			return fmt.Errorf("reading schema %q: x-secret is declared on property %q, which no x-store lookup reads, a store never answers a secret, so nothing could ever use it", name, f.Name)
		}
	}

	return nil
}

func checkSecretsStayInTheirStore(schemas map[string]schema) error {
	for _, name := range sortedKeys(schemas) {
		s := schemas[name]

		if stored := storedPrefix + name; holdsASecret(s) && declares(schemas, stored) {
			return fmt.Errorf("reading schema %q: the engine writes the type %s, which is %q without its secrets, choose another name", stored, stored, name)
		}

		if len(s.Store) == 0 {
			continue
		}

		for _, property := range sortedKeys(s.Properties) {
			if held := schemaWithASecret(s.Properties[property], schemas, nil); held != "" {
				return fmt.Errorf("reading schema %q: property %q holds schema %q, which has a secret, and the store of %q would hold the plain text", name, property, held, name)
			}
		}
	}

	return nil
}

func declares(schemas map[string]schema, name string) bool {
	_, declared := schemas[name]

	return declared
}

func holdsASecret(s schema) bool {
	for _, property := range s.Properties {
		if property.Secret != nil {
			return true
		}
	}

	return false
}

func schemaWithASecret(s schema, schemas map[string]schema, followed []string) string {
	if s.Ref != "" {
		name := strings.TrimPrefix(s.Ref, schemaPrefix)
		if slices.Contains(followed, name) {
			return ""
		}

		followed = append(slices.Clone(followed), name)
		s = schemas[name]

		if holdsASecret(s) {
			return name
		}
	}

	for _, inner := range schemasInside(s) {
		if name := schemaWithASecret(inner, schemas, followed); name != "" {
			return name
		}
	}

	return ""
}

func holdsDigestsSQL(fields []Field) string {
	clauses := []string{}

	for _, f := range fields {
		if f.Secret {
			held := storeddl.Extract(f.Name)
			clauses = append(clauses, "length("+held+") = 71 AND substr("+held+", 1, 7) = 'sha256:' AND substr("+held+", 8) NOT GLOB '*[^0-9a-f]*'")
		}
	}

	return strings.Join(clauses, " AND ")
}
