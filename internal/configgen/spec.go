package configgen

import (
	"fmt"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Type string

const (
	TypeString   Type = "string"
	TypeInt      Type = "int"
	TypeBool     Type = "bool"
	TypeDuration Type = "duration"
)

type Condition struct {
	Key    string `json:"key"`
	Equals string `json:"equals"`
}

type Key struct {
	Name         string
	Type         Type
	Env          string
	Flag         string
	Default      string
	Doc          string
	Required     bool
	RequiredWhen *Condition
}

type Binary struct {
	Name   string
	Config []Key
}

type document struct {
	Components struct {
		Schemas map[string]schema `json:"schemas"`
	} `json:"components"`
}

type schema struct {
	Type       string              `json:"type"`
	Properties map[string]property `json:"properties"`
	Required   []string            `json:"required"`
}

type property struct {
	Type          string     `json:"type"`
	Format        string     `json:"format"`
	Description   string     `json:"description"`
	Default       any        `json:"default"`
	XEnv          string     `json:"x-env"`
	XFlag         string     `json:"x-flag"`
	XRequiredWhen *Condition `json:"x-required-when"`
}

func FromOpenAPI(doc []byte, binaryName string) (Binary, error) {
	var d document
	if err := yaml.Unmarshal(doc, &d); err != nil {
		return Binary{}, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	spec, ok := d.Components.Schemas["Spec"]
	if !ok {
		return Binary{}, fmt.Errorf("looking up components.schemas.Spec: no Spec schema, nothing decides the config keys")
	}

	required := map[string]bool{}
	for _, name := range spec.Required {
		required[name] = true
	}

	names := make([]string, 0, len(spec.Properties))
	for name := range spec.Properties {
		names = append(names, name)
	}

	sort.Strings(names)

	keys := make([]Key, 0, len(names))

	for _, name := range names {
		key, err := keyOf(name, spec.Properties[name], binaryName, required[name])
		if err != nil {
			return Binary{}, fmt.Errorf("mapping key %q: %w", name, err)
		}

		if err := checkCondition(key, spec); err != nil {
			return Binary{}, fmt.Errorf("mapping key %q: %w", name, err)
		}

		keys = append(keys, key)
	}

	if len(keys) == 0 {
		return Binary{}, fmt.Errorf("reading the Spec schema: no properties, nothing to generate")
	}

	return Binary{Name: binaryName, Config: keys}, nil
}

func keyOf(name string, p property, binaryName string, required bool) (Key, error) {
	t, err := keyType(p)
	if err != nil {
		return Key{}, err
	}

	def, err := defaultString(p.Default)
	if err != nil {
		return Key{}, err
	}

	if t != TypeString && !required && def == "" {
		return Key{}, fmt.Errorf("a %s key needs required: true or a default, an empty string parses as neither", t)
	}

	flag := p.XFlag
	if flag == "" {
		flag = strings.ReplaceAll(rustname.Snake(name), "_", "-")
	}

	env := p.XEnv
	if env == "" {
		env = rustname.Upper(binaryName) + "_" + rustname.Upper(name)
	}

	return Key{
		Name:         name,
		Type:         t,
		Flag:         flag,
		Env:          env,
		Default:      def,
		Doc:          p.Description,
		Required:     required,
		RequiredWhen: p.XRequiredWhen,
	}, nil
}

func checkCondition(key Key, spec schema) error {
	when := key.RequiredWhen
	if when == nil {
		return nil
	}

	if key.Required {
		return fmt.Errorf("it sits in required and carries x-required-when, a key is required always or only when a choice picks it")
	}

	choice, ok := spec.Properties[when.Key]
	if !ok {
		return fmt.Errorf("x-required-when names %q, which the Spec schema does not declare", when.Key)
	}

	if choice.XRequiredWhen != nil {
		return fmt.Errorf(
			"x-required-when names %q, which itself carries x-required-when, a choice resolves before every key that waits on it",
			when.Key)
	}

	if t, err := keyType(choice); err == nil && t != TypeString {
		return fmt.Errorf("x-required-when names %q, which is a %s key, a choice is a string", when.Key, t)
	}

	if when.Equals == "" {
		return fmt.Errorf("x-required-when names no value to equal")
	}

	return nil
}

func keyType(p property) (Type, error) {
	switch {
	case p.Type == "string" && p.Format == "duration":
		return TypeDuration, nil
	case p.Type == "string":
		return TypeString, nil
	case p.Type == "integer":
		return TypeInt, nil
	case p.Type == "boolean":
		return TypeBool, nil
	default:
		return "", fmt.Errorf("type %q is not a config type; string, integer, boolean or string+duration", p.Type)
	}
}

func defaultString(v any) (string, error) {
	switch d := v.(type) {
	case nil:
		return "", nil
	case string:
		return d, nil
	case bool:
		return fmt.Sprintf("%t", d), nil
	case float64:
		if d != float64(int64(d)) {
			return "", fmt.Errorf("default %v is not an integer", d)
		}

		return fmt.Sprintf("%d", int64(d)), nil
	default:
		return "", fmt.Errorf("default %v has no string form", v)
	}
}
