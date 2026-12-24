package cellmanifest

import (
	_ "embed"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

const (
	FileName        = "zz_generated_cell.yaml"
	Version         = "1"
	GeneratedPrefix = "zz_generated"
)

//go:embed cell.schema.json
var schema []byte

func Schema() []byte {
	out := make([]byte, len(schema))
	copy(out, schema)

	return out
}

type Manifest struct {
	Version     string   `json:"version" yaml:"version"`
	Cell        string   `json:"cell" yaml:"cell"`
	Generator   string   `json:"generator" yaml:"generator"`
	BuildScript string   `json:"buildScript,omitempty" yaml:"buildScript,omitempty"`
	Provides    Provides `json:"provides" yaml:"provides"`
	Requires    Requires `json:"requires" yaml:"requires"`
}

type Provides struct {
	Drivers     []Driver     `json:"drivers,omitempty" yaml:"drivers,omitempty"`
	Adapters    []Adapter    `json:"adapters,omitempty" yaml:"adapters,omitempty"`
	Controllers []Controller `json:"controllers,omitempty" yaml:"controllers,omitempty"`
	Ports       []Port       `json:"ports,omitempty" yaml:"ports,omitempty"`
	Tool        *Tool        `json:"tool,omitempty" yaml:"tool,omitempty"`
}

type Requires struct {
	Ports []string `json:"ports" yaml:"ports"`
}

type Driver struct {
	Name     string                 `json:"name" yaml:"name"`
	Type     string                 `json:"type" yaml:"type"`
	Module   string                 `json:"module" yaml:"module"`
	Protocol string                 `json:"protocol,omitempty" yaml:"protocol,omitempty"`
	Calls    []string               `json:"calls,omitempty" yaml:"calls,omitempty"`
	Requires []string               `json:"requires,omitempty" yaml:"requires,omitempty"`
	Config   map[string]ConfigField `json:"config,omitempty" yaml:"config,omitempty"`
}

type Adapter struct {
	Name       string                 `json:"name" yaml:"name"`
	Type       string                 `json:"type" yaml:"type"`
	Module     string                 `json:"module" yaml:"module"`
	Implements string                 `json:"implements" yaml:"implements"`
	Fallible   bool                   `json:"fallible,omitempty" yaml:"fallible,omitempty"`
	Ports      []string               `json:"ports,omitempty" yaml:"ports,omitempty"`
	Rpc        string                 `json:"rpc,omitempty" yaml:"rpc,omitempty"`
	Config     map[string]ConfigField `json:"config,omitempty" yaml:"config,omitempty"`
}

type Controller struct {
	Trait  string   `json:"trait" yaml:"trait"`
	Impl   string   `json:"impl" yaml:"impl"`
	Module string   `json:"module" yaml:"module"`
	Ports  []string `json:"ports" yaml:"ports"`
}

type Port struct {
	Trait      string    `json:"trait" yaml:"trait"`
	Module     string    `json:"module" yaml:"module"`
	Infallible bool      `json:"infallible,omitempty" yaml:"infallible,omitempty"`
	Rpcs       []Rpc     `json:"rpcs,omitempty" yaml:"rpcs,omitempty"`
	Messages   []Message `json:"messages,omitempty" yaml:"messages,omitempty"`
}

type Rpc struct {
	Name    string  `json:"name" yaml:"name"`
	Request Message `json:"request" yaml:"request"`
	Reply   Message `json:"reply" yaml:"reply"`
	Stream  bool    `json:"stream,omitempty" yaml:"stream,omitempty"`
}

type Message struct {
	Type   string  `json:"type" yaml:"type"`
	Module string  `json:"module" yaml:"module"`
	Fields []Field `json:"fields,omitempty" yaml:"fields,omitempty"`
}

type Field struct {
	Name     string `json:"name" yaml:"name"`
	Number   int    `json:"number" yaml:"number"`
	Kind     string `json:"kind" yaml:"kind"`
	Repeated bool   `json:"repeated,omitempty" yaml:"repeated,omitempty"`
	Optional bool   `json:"optional,omitempty" yaml:"optional,omitempty"`
	Nullable bool   `json:"nullable,omitempty" yaml:"nullable,omitempty"`
	Scalar   string `json:"scalar,omitempty" yaml:"scalar,omitempty"`
	Message  string `json:"message,omitempty" yaml:"message,omitempty"`
}

const (
	FieldKindScalar  = "scalar"
	FieldKindMessage = "message"
)

func (p Port) Rpc(name string) (Rpc, bool) {
	for _, rpc := range p.Rpcs {
		if rpc.Name == name {
			return rpc, true
		}
	}

	return Rpc{}, false
}

func (p Port) RpcNames() []string {
	names := make([]string, 0, len(p.Rpcs))
	for _, rpc := range p.Rpcs {
		names = append(names, rpc.Name)
	}

	return names
}

type ConfigField struct {
	Type        string `json:"type" yaml:"type"`
	Required    bool   `json:"required,omitempty" yaml:"required,omitempty"`
	Secret      bool   `json:"secret,omitempty" yaml:"secret,omitempty"`
	Default     any    `json:"default,omitempty" yaml:"default,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Format      string `json:"-" yaml:"-"`
}

const (
	FieldTypeString   = "string"
	FieldTypeInteger  = "integer"
	FieldTypeBoolean  = "boolean"
	FieldTypeDuration = "duration"
)

const (
	ProtocolTCP = "TCP"
	ProtocolUDP = "UDP"
)

var (
	snakeNamePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	rustIdentPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	callPattern       = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*\.[a-z][A-Za-z0-9]*$`)
	modulePathPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*(::[a-z_][a-z0-9_]*)*$`)
)

func FieldTypes() []string {
	return []string{FieldTypeString, FieldTypeInteger, FieldTypeBoolean, FieldTypeDuration}
}

func knownFieldType(fieldType string) bool {
	for _, known := range FieldTypes() {
		if fieldType == known {
			return true
		}
	}

	return false
}

func Parse(data []byte) (Manifest, error) {
	var m Manifest

	if err := refuseNullKeys(data); err != nil {
		return Manifest{}, fmt.Errorf("parsing cell manifest: %w", err)
	}

	if err := yaml.UnmarshalStrict(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("parsing cell manifest: %w", err)
	}

	if err := m.Validate(); err != nil {
		return Manifest{}, fmt.Errorf("parsing cell manifest: %w", err)
	}

	return m, nil
}

func refuseNullKeys(data []byte) error {
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil
	}

	return refuseNullValue(document, "", "")
}

func refuseNullValue(value any, key, path string) error {
	if value == nil {
		return nullError(key, path)
	}

	switch typed := value.(type) {
	case map[string]any:
		return refuseNullFields(typed, key, path)
	case []any:
		return refuseNullItems(typed, key, path)
	}

	return nil
}

func refuseNullFields(fields map[string]any, key, path string) error {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}

	sort.Strings(names)

	for _, name := range names {
		if err := refuseNullValue(fields[name], fieldKey(key, name), join(path, name)); err != nil {
			return err
		}
	}

	return nil
}

func refuseNullItems(items []any, key, path string) error {
	for index, item := range items {
		if err := refuseNullValue(item, key+itemSuffix, fmt.Sprintf("%s[%d]", path, index)); err != nil {
			return err
		}
	}

	return nil
}

func fieldKey(key, name string) string {
	named := join(key, name)
	if _, known := schemaKeys[named]; known {
		return named
	}

	return join(key, anyNameSegment)
}

func nullError(key, path string) error {
	node, known := schemaKeys[key]
	if !known || !node.refusesNull {
		return nil
	}

	return fmt.Errorf("key %q is null, %s", path, nullAdvice(node.kind))
}

func nullAdvice(kind string) string {
	switch kind {
	case kindList:
		return "write an empty list"
	case kindMap:
		return "write an empty map"
	}

	return "write a value"
}

func Read(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("reading cell manifest %q: %w", path, err)
	}

	m, err := Parse(data)
	if err != nil {
		return Manifest{}, fmt.Errorf("reading cell manifest %q: %w", path, err)
	}

	return m, nil
}

func ReadAll(dir string) ([]Manifest, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading the cell manifests under %q: %w", dir, err)
	}

	manifests := []Manifest{}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		path := filepath.Join(dir, entry.Name(), FileName)

		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}

		m, err := Read(path)
		if err != nil {
			return nil, fmt.Errorf("reading the cell manifests under %q: %w", dir, err)
		}

		manifests = append(manifests, m)
	}

	return manifests, nil
}

func Write(path string, m Manifest) error {
	data, err := Marshal(m)
	if err != nil {
		return fmt.Errorf("writing cell manifest %q: %w", path, err)
	}

	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("writing cell manifest %q: %w", path, err)
		}
	}

	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing cell manifest %q: %w", path, err)
	}

	return nil
}

func Marshal(m Manifest) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("marshalling cell manifest: %w", err)
	}

	body, err := yaml.Marshal(withEmptySlices(m))
	if err != nil {
		return nil, fmt.Errorf("marshalling cell manifest: %w", err)
	}

	header := fmt.Sprintf("# Code generated by %s. DO NOT EDIT.\n", m.Generator)

	return append([]byte(header), body...), nil
}

func withEmptySlices(m Manifest) Manifest {
	m.Requires.Ports = copyStrings(m.Requires.Ports)

	drivers := make([]Driver, 0, len(m.Provides.Drivers))
	for _, driver := range m.Provides.Drivers {
		driver.Requires = copyStrings(driver.Requires)
		drivers = append(drivers, driver)
	}

	controllers := make([]Controller, 0, len(m.Provides.Controllers))
	for _, controller := range m.Provides.Controllers {
		controller.Ports = copyStrings(controller.Ports)
		controllers = append(controllers, controller)
	}

	m.Provides.Drivers = drivers
	m.Provides.Controllers = controllers
	m.Provides.Adapters = append(make([]Adapter, 0, len(m.Provides.Adapters)), m.Provides.Adapters...)
	m.Provides.Ports = append(make([]Port, 0, len(m.Provides.Ports)), m.Provides.Ports...)

	return m
}

func copyStrings(values []string) []string {
	return append(make([]string, 0, len(values)), values...)
}

func (m Manifest) Validate() error {
	if m.Cell == "" {
		return fmt.Errorf("cell name is empty")
	}

	if !snakeNamePattern.MatchString(m.Cell) {
		return fmt.Errorf("cell name %q is not snake case", m.Cell)
	}

	if m.Version != Version {
		return fmt.Errorf(
			"cell %q declares version %q and the only version is %q",
			m.Cell, m.Version, Version,
		)
	}

	if m.Generator == "" {
		return fmt.Errorf("cell %q names no generator", m.Cell)
	}

	if err := validateBuildScript(m.Cell, m.BuildScript); err != nil {
		return err
	}

	for _, driver := range m.Provides.Drivers {
		if err := driver.validate(m.Cell); err != nil {
			return err
		}
	}

	for _, adapter := range m.Provides.Adapters {
		if err := adapter.validate(m.Cell); err != nil {
			return err
		}
	}

	for _, controller := range m.Provides.Controllers {
		if err := controller.validate(m.Cell); err != nil {
			return err
		}
	}

	for _, port := range m.Provides.Ports {
		if err := port.validate(m.Cell); err != nil {
			return err
		}
	}

	if m.Provides.Tool != nil {
		if err := m.Provides.Tool.validate(m.Cell); err != nil {
			return err
		}
	}

	for _, trait := range m.Requires.Ports {
		if !rustIdentPattern.MatchString(trait) {
			return fmt.Errorf("cell %q requires port %q which is not a Rust ident", m.Cell, trait)
		}
	}

	return nil
}

func (d Driver) validate(cell string) error {
	if d.Name == "" {
		return fmt.Errorf("cell %q provides a driver with no name", cell)
	}

	if !snakeNamePattern.MatchString(d.Name) {
		return fmt.Errorf("driver name %q in cell %q is not snake case", d.Name, cell)
	}

	owner := fmt.Sprintf("driver %q in cell %q", d.Name, cell)

	if err := validateType(owner, d.Type); err != nil {
		return err
	}

	if err := validateModule(owner, d.Module); err != nil {
		return err
	}

	if d.Protocol != "" && d.Protocol != ProtocolTCP && d.Protocol != ProtocolUDP {
		return fmt.Errorf("%s has protocol %q which is not TCP or UDP", owner, d.Protocol)
	}

	if len(d.Requires) == 0 && len(d.Calls) == 0 {
		return fmt.Errorf("driver %q in cell %q requires no controller trait", d.Name, cell)
	}

	for _, call := range d.Calls {
		if !callPattern.MatchString(call) {
			return fmt.Errorf("%s calls %q, a call is written Controller.method", owner, call)
		}
	}

	for _, trait := range d.Requires {
		if !rustIdentPattern.MatchString(trait) {
			return fmt.Errorf("%s requires %q which is not a Rust ident", owner, trait)
		}
	}

	return validateConfig(owner, d.Config)
}

func (a Adapter) validate(cell string) error {
	if a.Name == "" {
		return fmt.Errorf("cell %q provides an adapter with no name", cell)
	}

	if !snakeNamePattern.MatchString(a.Name) {
		return fmt.Errorf("adapter name %q in cell %q is not snake case", a.Name, cell)
	}

	owner := fmt.Sprintf("adapter %q in cell %q", a.Name, cell)

	if err := validateType(owner, a.Type); err != nil {
		return err
	}

	if err := validateModule(owner, a.Module); err != nil {
		return err
	}

	if a.Implements == "" {
		return fmt.Errorf("adapter %q in cell %q implements no port", a.Name, cell)
	}

	if !rustIdentPattern.MatchString(a.Implements) {
		return fmt.Errorf("%s implements %q which is not a Rust ident", owner, a.Implements)
	}

	for _, trait := range a.Ports {
		if !rustIdentPattern.MatchString(trait) {
			return fmt.Errorf("%s consumes port %q which is not a Rust ident", owner, trait)
		}

		if trait == a.Implements {
			return fmt.Errorf("%s consumes the port %q it implements", owner, trait)
		}
	}

	if err := validateAdapterRpc(owner, a); err != nil {
		return err
	}

	if err := validateConfig(owner, a.Config); err != nil {
		return err
	}

	return refuseAWaitingFieldThatIsNoString(owner, a.Config)
}

func refuseAWaitingFieldThatIsNoString(owner string, config map[string]ConfigField) error {
	for _, name := range sortedNames(config) {
		if config[name].Required && config[name].Type != FieldTypeString {
			return fmt.Errorf(
				"config field %q of %s is required and of type %q, a required adapter field waits on its port choice and the config loader has no rule yet for a waiting key that is not a string",
				name, owner, config[name].Type,
			)
		}
	}

	return nil
}

func sortedNames(config map[string]ConfigField) []string {
	names := make([]string, 0, len(config))
	for name := range config {
		names = append(names, name)
	}

	sort.Strings(names)

	return names
}

func (c Controller) validate(cell string) error {
	if c.Trait == "" {
		return fmt.Errorf("cell %q provides a controller with no trait", cell)
	}

	if !rustIdentPattern.MatchString(c.Trait) {
		return fmt.Errorf("controller trait %q in cell %q is not a Rust ident", c.Trait, cell)
	}

	owner := fmt.Sprintf("controller %q in cell %q", c.Trait, cell)

	if c.Impl == "" {
		return fmt.Errorf("%s names no impl", owner)
	}

	if !rustIdentPattern.MatchString(c.Impl) {
		return fmt.Errorf("%s has impl %q which is not a Rust ident", owner, c.Impl)
	}

	if err := validateModule(owner, c.Module); err != nil {
		return err
	}

	for _, trait := range c.Ports {
		if !rustIdentPattern.MatchString(trait) {
			return fmt.Errorf("%s consumes port %q which is not a Rust ident", owner, trait)
		}
	}

	return nil
}

func (p Port) validate(cell string) error {
	if p.Trait == "" {
		return fmt.Errorf("cell %q provides a port with no trait", cell)
	}

	if !rustIdentPattern.MatchString(p.Trait) {
		return fmt.Errorf("port trait %q in cell %q is not a Rust ident", p.Trait, cell)
	}

	owner := fmt.Sprintf("port %q in cell %q", p.Trait, cell)

	if err := validateModule(owner, p.Module); err != nil {
		return err
	}

	for _, message := range p.Messages {
		if err := message.validate(fmt.Sprintf("the message %q of %s", message.Type, owner)); err != nil {
			return err
		}
	}

	seen := map[string]bool{}

	for _, rpc := range p.Rpcs {
		if !rustIdentPattern.MatchString(rpc.Name) {
			return fmt.Errorf("%s serves rpc %q which is not a Rust ident", owner, rpc.Name)
		}

		if seen[rpc.Name] {
			return fmt.Errorf("%s serves rpc %q twice", owner, rpc.Name)
		}

		seen[rpc.Name] = true

		rpcOwner := fmt.Sprintf("rpc %q of %s", rpc.Name, owner)

		if err := rpc.Request.validate("the request of " + rpcOwner); err != nil {
			return err
		}

		if err := rpc.Reply.validate("the reply of " + rpcOwner); err != nil {
			return err
		}
	}

	return nil
}

func validateAdapterRpc(owner string, a Adapter) error {
	if a.Rpc == "" {
		return nil
	}

	if !rustIdentPattern.MatchString(a.Rpc) {
		return fmt.Errorf("%s calls rpc %q which is not a Rust ident", owner, a.Rpc)
	}

	if len(a.Ports) != 1 {
		return fmt.Errorf("%s calls rpc %q and consumes %d ports, an adapter that calls an rpc consumes the one client port that serves it", owner, a.Rpc, len(a.Ports))
	}

	return nil
}

func (m Message) validate(owner string) error {
	if err := validateType(owner, m.Type); err != nil {
		return err
	}

	if err := validateModule(owner, m.Module); err != nil {
		return err
	}

	for _, f := range m.Fields {
		if err := f.validate(owner); err != nil {
			return err
		}
	}

	return nil
}

func (f Field) validate(owner string) error {
	if !rustIdentPattern.MatchString(f.Name) {
		return fmt.Errorf("%s has field %q which is not a Rust ident", owner, f.Name)
	}

	if f.Number < 1 {
		return fmt.Errorf("field %q of %s has number %d, a field number starts at 1", f.Name, owner, f.Number)
	}

	switch f.Kind {
	case FieldKindScalar:
		if f.Scalar == "" {
			return fmt.Errorf("field %q of %s is a scalar and names no scalar type", f.Name, owner)
		}
	case FieldKindMessage:
		if f.Message == "" {
			return fmt.Errorf("field %q of %s is a message and names no message", f.Name, owner)
		}
	default:
		return fmt.Errorf("field %q of %s has kind %q which is not %s or %s", f.Name, owner, f.Kind, FieldKindScalar, FieldKindMessage)
	}

	return nil
}

func validateBuildScript(cell, script string) error {
	if script == "" {
		return nil
	}

	if path.IsAbs(script) || path.Clean(script) != script || strings.HasPrefix(script, "../") {
		return fmt.Errorf(
			"cell %q declares build script %q which is not a clean path relative to the cell",
			cell, script,
		)
	}

	if !strings.HasPrefix(path.Base(script), GeneratedPrefix) {
		return fmt.Errorf(
			"cell %q declares build script %q whose name does not start with %q",
			cell, script, GeneratedPrefix,
		)
	}

	return nil
}

func validateType(owner, fieldType string) error {
	if fieldType == "" {
		return fmt.Errorf("%s names no type", owner)
	}

	if !rustIdentPattern.MatchString(fieldType) {
		return fmt.Errorf("%s has type %q which is not a Rust ident", owner, fieldType)
	}

	return nil
}

func validateModule(owner, module string) error {
	if module == "" {
		return fmt.Errorf("%s names no module", owner)
	}

	if !modulePathPattern.MatchString(module) {
		return fmt.Errorf("%s has module %q which is not a :: path", owner, module)
	}

	return nil
}

func validateConfig(owner string, config map[string]ConfigField) error {
	for _, name := range sortedNames(config) {
		if !snakeNamePattern.MatchString(name) {
			return fmt.Errorf("config field %q of %s is not snake case", name, owner)
		}

		if !knownFieldType(config[name].Type) {
			return fmt.Errorf(
				"config field %q of %s has type %q which is not one of string, integer, boolean, duration",
				name, owner, config[name].Type,
			)
		}

		if config[name].Secret && config[name].Type != FieldTypeString {
			return fmt.Errorf(
				"config field %q of %s is marked secret and has the type %q, a secret is a string that nobody can guess",
				name, owner, config[name].Type,
			)
		}

		if config[name].Secret && config[name].Default != nil {
			return fmt.Errorf(
				"config field %q of %s is marked secret and carries a default, a secret has no default because git holds no secret",
				name, owner,
			)
		}

		if config[name].Secret && !config[name].Required {
			return fmt.Errorf(
				"config field %q of %s is marked secret and is not required, a secret is required because git holds no secret to fall back on",
				name, owner,
			)
		}
	}

	return nil
}
