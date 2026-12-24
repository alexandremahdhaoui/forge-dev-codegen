// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package hexrust

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type plan struct {
	Header       string
	Crate        string
	Binary       string
	BinaryIdent  string
	ConfigType   string
	Ports        []portPlan
	Controllers  []controllerPlan
	Drivers      []driverPlan
	Imports      []string
	Keys         []specKey
	BuildScripts []buildScriptPlan
	Tool         *toolPlan
}

type buildScriptPlan struct {
	Cell string
	Path string
	Fn   string
}

type portPlan struct {
	Trait      string
	Var        string
	ConfigVar  string
	Candidates []candidatePlan
	Names      string
}

type candidatePlan struct {
	Name       string
	Type       string
	ConfigType string
	Fallible   bool
	Fields     []fieldPlan
	Ports      []string
	PortVars   []string
}

type fieldPlan struct {
	Name string
	Expr string
}

type controllerPlan struct {
	Trait     string
	Impl      string
	PortsType string
	Var       string
	Ports     []string
	PortVars  []string
	Reads     *readsPlan
}

type readsPlan struct {
	Name     string
	Var      string
	Settings []fieldPlan
}

type driverPlan struct {
	Name        string
	Var         string
	Type        string
	ConfigType  string
	EnabledVar  string
	Fields      []fieldPlan
	Controllers []string
}

type requiredWhen struct {
	Key    string `json:"key"`
	Equals string `json:"equals"`
}

type specKey struct {
	Key          string
	Owner        string
	Type         string
	Required     bool
	RequiredWhen *requiredWhen
	Secret       bool
	Default      any
	Description  string
	General      bool
	Commands     []string
	ArgumentOf   []string
	Property     map[string]any
}

func pickedKey(key specKey, choice, adapter string) specKey {
	if !key.Required {
		return key
	}

	key.Required = false
	key.RequiredWhen = &requiredWhen{Key: choice, Equals: adapter}

	return key
}

func declaredKey(key, owner string, declared cellmanifest.ConfigField) specKey {
	return specKey{
		Key:         key,
		Owner:       owner,
		Type:        specType(declared.Type),
		Required:    declared.Required,
		Secret:      declared.Secret,
		Default:     declared.Default,
		Description: declared.Description,
	}
}

func ConfigKey(parts ...string) string {
	out := make([]string, 0, len(parts))

	for _, part := range parts {
		if part == "" {
			continue
		}

		out = append(out, rustname.Snake(part))
	}

	return strings.Join(out, "_")
}

func DriverEnabledKey(driver string) string {
	return ConfigKey("driver", driver)
}

func rustType(fieldType string) string {
	switch fieldType {
	case cellmanifest.FieldTypeInteger, cellmanifest.FieldTypeDuration:
		return "i64"
	case cellmanifest.FieldTypeBoolean:
		return "bool"
	default:
		return "String"
	}
}

func specType(fieldType string) string {
	switch fieldType {
	case cellmanifest.FieldTypeInteger, cellmanifest.FieldTypeDuration:
		return "integer"
	case cellmanifest.FieldTypeBoolean:
		return "boolean"
	default:
		return "string"
	}
}

func readExpr(configField, fieldType string) string {
	if rustType(fieldType) == "String" {
		return "config." + configField + ".clone()"
	}

	return "config." + configField
}

func sortedFieldNames(config map[string]cellmanifest.ConfigField) []string {
	names := make([]string, 0, len(config))
	for name := range config {
		names = append(names, name)
	}

	sort.Strings(names)

	return names
}

func list(values []string) string {
	return strings.Join(values, ", ")
}

func buildPlan(w *writer, wiring Wiring, service string, cells cells) (plan, error) {
	merged := w.merged

	p := plan{
		Header:      header,
		Crate:       rustname.Snake(service),
		Binary:      wiring.Binary,
		BinaryIdent: rustname.Snake(wiring.Binary),
		ConfigType:  rustname.Pascal(service) + "Config",
	}

	scripts := append([]cellmanifest.BuildScript{}, merged.BuildScripts...)
	sort.Slice(scripts, func(i, j int) bool { return scripts[i].Cell < scripts[j].Cell })

	for _, script := range scripts {
		p.BuildScripts = append(p.BuildScripts, buildScriptPlan{
			Cell: script.Cell,
			Path: path.Join("src", cells.placeOf[script.Cell], script.Path),
			Fn:   "build_" + rustname.Snake(script.Cell),
		})
	}

	if err := checkRequiredPorts(merged); err != nil {
		return plan{}, err
	}

	imports := map[string]bool{}

	if err := planDrivers(&p, w, wiring, imports); err != nil {
		return plan{}, err
	}

	planControllers(&p, w, imports)

	if err := planSettings(&p, w, wiring.Binary); err != nil {
		return plan{}, err
	}

	if len(cells.handwritten) == 0 && merged.Tool == nil {
		if err := checkEveryMethodIsCalled(w); err != nil {
			return plan{}, err
		}
	}

	if err := planPorts(&p, merged, wiring, imports); err != nil {
		return plan{}, err
	}

	p.Imports = sortedKeys(imports)

	sort.SliceStable(p.Keys, func(i, j int) bool { return p.Keys[i].Key < p.Keys[j].Key })

	if err := checkKeysSpelledOnce(p.Keys); err != nil {
		return plan{}, err
	}

	if merged.Tool != nil {
		if err := planTool(&p, merged, wiring); err != nil {
			return plan{}, err
		}
	}

	return p, nil
}

func checkKeysSpelledOnce(sorted []specKey) error {
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Key == sorted[i-1].Key {
			return fmt.Errorf(
				"wiring the config: %s and %s both spell the config key %q, rename one so each key has one owner",
				sorted[i-1].Owner, sorted[i].Owner, sorted[i].Key,
			)
		}
	}

	return nil
}

func checkRequiredPorts(merged cellmanifest.Merged) error {
	for _, required := range merged.RequiredPorts {
		if _, provided := merged.Ports[required.Trait]; !provided {
			return fmt.Errorf(
				"wiring the ports: cell %q requires port %q and no cell manifest declares that port trait",
				required.Cell, required.Trait,
			)
		}
	}

	return nil
}

func checkEveryMethodIsCalled(w *writer) error {
	called := map[string]bool{}

	for _, entry := range w.merged.Drivers {
		for _, call := range entry.Driver.Calls {
			called[call] = true
		}
	}

	for _, c := range w.spec.Controllers {
		for _, m := range c.Methods {
			if call := c.Name + "." + m.Name; !called[call] {
				return fmt.Errorf("no driver calls %s, remove the method from %s or call it in a driver", call, controllers.File)
			}
		}
	}

	return nil
}

func planSettings(p *plan, w *writer, binary string) error {
	settings := w.spec.Settings
	if len(settings.Properties) == 0 {
		return nil
	}

	keys, err := settings.Keys(binary)
	if err != nil {
		return err
	}

	used := []string{}
	if w.spec.Changes() {
		used = append(used, controllers.StateDir)
	}

	for _, c := range w.spec.Controllers {
		used = append(used, settingsOf(w.functions.Command(c.Name).Settings, keys)...)
	}

	for _, key := range keys {
		if key.ConfigFile {
			used = append(used, key.Name)
		}
	}

	used = configgen.Closure(keys, used)

	for _, key := range keys {
		if !slices.Contains(used, key.Name) {
			return fmt.Errorf("setting %q: no port and no default of another setting uses it", key.Name)
		}

		property := settings.Properties[key.Name]
		p.Keys = append(p.Keys, specKey{
			Key:      key.Name,
			Owner:    fmt.Sprintf("setting %q", key.Name),
			Required: property["default"] == nil,
			Property: property,
		})
	}

	return nil
}

func settingsOf(fields []string, keys []configgen.Key) []string {
	names := []string{}

	for _, key := range keys {
		if slices.Contains(fields, rustname.Snake(key.Name)) {
			names = append(names, key.Name)
		}
	}

	return names
}

func planDrivers(p *plan, w *writer, wiring Wiring, imports map[string]bool) error {
	merged := w.merged
	provided := sortedKeys(keysOfDrivers(merged.Drivers))

	for _, name := range sortedDriverNames(wiring.Drivers) {
		entry, taken := merged.Drivers[name]
		if !taken {
			return fmt.Errorf(
				"wiring driver %q: no cell manifest provides a driver with that name, the cells provide %s",
				name, list(provided),
			)
		}

		if len(entry.Driver.Calls) == 0 {
			return fmt.Errorf("wiring driver %q: its manifest names no method under calls", name)
		}

		traits, err := w.spec.Traits(entry.Driver.Calls)
		if err != nil {
			return fmt.Errorf("wiring driver %q: %w", name, err)
		}

		for _, call := range entry.Driver.Calls {
			if _, method, _ := w.spec.Call(call); method.Changes {
				return fmt.Errorf("wiring driver %q: it calls %s, which changes something, and only a command can show the changes and ask", name, call)
			}
		}

		dp := driverPlan{
			Name:       name,
			Var:        rustname.Snake(name) + "_driver",
			Type:       entry.Driver.Type,
			ConfigType: entry.Driver.Type + "Config",
			EnabledVar: DriverEnabledKey(name),
		}

		for _, field := range sortedFieldNames(entry.Driver.Config) {
			declared := entry.Driver.Config[field]
			key := ConfigKey(name, field)

			dp.Fields = append(dp.Fields, fieldPlan{
				Name: field,
				Expr: readExpr(key, declared.Type),
			})

			p.Keys = append(p.Keys, declaredKey(key, fmt.Sprintf("driver %q", name), declared))
		}

		for _, trait := range traits {
			dp.Controllers = append(dp.Controllers, rustname.Snake(trait))
		}

		p.Keys = append(p.Keys, specKey{
			Key:         DriverEnabledKey(name),
			Owner:       fmt.Sprintf("driver %q", name),
			Type:        "boolean",
			Default:     wiring.Drivers[name].Enabled,
			Description: "Whether the " + name + " driver starts",
		})

		imports[p.Crate+"::"+entry.Driver.Module+"::{"+dp.Type+", "+dp.ConfigType+"}"] = true

		p.Drivers = append(p.Drivers, dp)
	}

	for _, name := range provided {
		if _, wired := wiring.Drivers[name]; !wired {
			return fmt.Errorf(
				"wiring the drivers: cell %q provides driver %q and the wiring never names it",
				merged.Drivers[name].Cell, name,
			)
		}
	}

	return nil
}

func planControllers(p *plan, w *writer, imports map[string]bool) {
	needed := map[string]bool{}

	for _, d := range p.Drivers {
		for _, name := range d.Controllers {
			needed[name] = true
		}
	}

	if needed[rustname.Snake(authenticationController)] {
		p.addController(controllerPlan{Trait: authenticationController, Ports: []string{crateports.TicketVerifierPort}}, imports)
	}

	for _, c := range w.spec.Controllers {
		if !needed[c.Snake+"_controller"] {
			continue
		}

		cp := controllerPlan{Trait: c.Name + "Controller", Ports: c.Ports}

		if use := w.functions.Command(c.Name); use.Reads {
			cp.Reads = &readsPlan{Name: c.Name, Var: c.Snake + "_settings"}

			for _, field := range use.Settings {
				name := settingNamed(field, w.spec.Settings)
				cp.Reads.Settings = append(cp.Reads.Settings, fieldPlan{Name: field, Expr: settingExpr(name, w.spec.Settings.Properties[name])})
			}

			imports[p.Crate+"::adapter::"+c.Snake+"_reads_system::"+c.Name+"ReadsSystem"] = true
			imports[p.Crate+"::types::"+c.Snake+"_ports::"+c.Name+"Settings"] = true
		}

		p.addController(cp, imports)
	}

	sort.Slice(p.Controllers, func(i, j int) bool { return p.Controllers[i].Trait < p.Controllers[j].Trait })
}

func (p *plan) addController(cp controllerPlan, imports map[string]bool) {
	cp.Impl = cp.Trait + "Impl"
	cp.PortsType = cp.Trait + "Ports"
	cp.Var = rustname.Snake(cp.Trait)

	for _, port := range cp.Ports {
		cp.PortVars = append(cp.PortVars, rustname.Snake(port))
	}

	imports[p.Crate+"::controller::{"+cp.Trait+", "+cp.Impl+", "+cp.PortsType+"}"] = true

	p.Controllers = append(p.Controllers, cp)
}

func settingNamed(field string, settings controllers.Parameters) string {
	names := sortedKeys(settings.Properties)

	return names[slices.IndexFunc(names, func(name string) bool { return rustname.Snake(name) == field })]
}

func settingExpr(name string, property map[string]any) string {
	field := "config." + rustname.RustIdent(name)

	if property["format"] == cellmanifest.FormatDirectory {
		return directoryCall + configgen.Quote(name) + ", &" + field + ")?"
	}

	return field + ".clone().into()"
}

func (p plan) ReadsDirectory() bool {
	return slices.ContainsFunc(p.Controllers, func(c controllerPlan) bool {
		return c.Reads != nil && slices.ContainsFunc(c.Reads.Settings, func(f fieldPlan) bool { return strings.HasPrefix(f.Expr, directoryCall) })
	})
}

func planPorts(p *plan, merged cellmanifest.Merged, wiring Wiring, imports map[string]bool) error {
	consumed := map[string][]string{}

	for _, c := range p.Controllers {
		for _, trait := range c.Ports {
			consumed[trait] = append(consumed[trait], fmt.Sprintf("controller %q", c.Trait))
		}
	}

	byName := map[string]cellmanifest.AdapterEntry{}
	for _, entry := range merged.Adapters {
		if earlier, taken := byName[entry.Adapter.Name]; taken {
			return fmt.Errorf("wiring the ports: %q and %q both provide the adapter %q, rename one of them", earlier.Cell, entry.Cell, entry.Adapter.Name)
		}

		byName[entry.Adapter.Name] = entry
	}

	planned := map[string]portPlan{}
	needs := map[string][]string{}
	queue := sortedKeys(consumed)

	for len(queue) > 0 {
		trait := queue[0]
		queue = queue[1:]

		if _, done := planned[trait]; done {
			continue
		}

		pp, err := planPort(p, trait, consumed[trait][0], wiring, merged, byName, imports)
		if err != nil {
			return err
		}

		planned[trait] = pp

		for _, cp := range pp.Candidates {
			for _, needed := range cp.Ports {
				consumed[needed] = append(consumed[needed], fmt.Sprintf("adapter %q", cp.Name))
				needs[trait] = append(needs[trait], needed)
				queue = append(queue, needed)
			}
		}
	}

	order, err := orderPorts(planned, needs)
	if err != nil {
		return err
	}

	for _, trait := range order {
		p.Ports = append(p.Ports, planned[trait])
	}

	return nil
}

func planPort(
	p *plan,
	trait, consumer string,
	wiring Wiring,
	merged cellmanifest.Merged,
	byName map[string]cellmanifest.AdapterEntry,
	imports map[string]bool,
) (portPlan, error) {
	names, chosen, err := portBlock(trait, consumer, wiring, merged)
	if err != nil {
		return portPlan{}, err
	}

	portEntry, provided := merged.Ports[trait]
	if !provided {
		return portPlan{}, fmt.Errorf(
			"wiring port %q: no cell manifest declares that port trait",
			trait,
		)
	}

	pp := portPlan{
		Trait:     trait,
		Var:       rustname.Snake(trait),
		ConfigVar: ConfigKey(trait),
		Names:     list(names),
	}

	imports[p.Crate+"::"+portEntry.Port.Module+"::"+trait] = true

	for _, name := range names {
		cp, err := planCandidate(p, trait, name, byName, imports)
		if err != nil {
			return portPlan{}, err
		}

		pp.Candidates = append(pp.Candidates, cp)
	}

	p.Keys = append(p.Keys, specKey{
		Key:         ConfigKey(trait),
		Owner:       fmt.Sprintf("port %q", trait),
		Type:        "string",
		Default:     chosen,
		Description: "Which " + trait + " adapter to build, one of " + pp.Names,
	})

	return pp, nil
}

func orderPorts(planned map[string]portPlan, needs map[string][]string) ([]string, error) {
	order := []string{}
	built := map[string]bool{}

	for len(order) < len(planned) {
		progressed := false

		for _, trait := range sortedKeys(planned) {
			if built[trait] || !allBuilt(needs[trait], built) {
				continue
			}

			built[trait] = true
			order = append(order, trait)
			progressed = true
		}

		if !progressed {
			return nil, fmt.Errorf(
				"wiring the ports: the adapters of %s consume each other in a cycle, an adapter cannot need the port it answers",
				list(unbuilt(planned, built)),
			)
		}
	}

	return order, nil
}

func allBuilt(traits []string, built map[string]bool) bool {
	for _, trait := range traits {
		if !built[trait] {
			return false
		}
	}

	return true
}

func unbuilt(planned map[string]portPlan, built map[string]bool) []string {
	out := []string{}

	for _, trait := range sortedKeys(planned) {
		if !built[trait] {
			out = append(out, trait)
		}
	}

	return out
}

func portBlock(trait, consumer string, wiring Wiring, merged cellmanifest.Merged) ([]string, string, error) {
	provided := []string{}

	for _, entry := range merged.Adapters {
		if entry.Adapter.Implements == trait {
			provided = append(provided, entry.Adapter.Name)
		}
	}

	sort.Strings(provided)

	if len(provided) == 0 {
		return nil, "", fmt.Errorf(
			"wiring the ports: %s consumes port %q and no cell provides an adapter for it",
			consumer, trait,
		)
	}

	block, wired := wiring.Ports[trait]
	if !wired {
		if len(provided) > 1 {
			return nil, "", fmt.Errorf(
				"wiring the ports: %s consumes port %q, the cells provide %s for it and the wiring names no choice",
				consumer, trait, list(provided),
			)
		}

		return provided, provided[0], nil
	}

	for _, name := range provided {
		if name == block.Default {
			return provided, block.Default, nil
		}
	}

	return nil, "", fmt.Errorf(
		"wiring port %q: the default is %q, which no cell provides, the cells provide %s",
		trait, block.Default, list(provided),
	)
}

func planCandidate(
	p *plan,
	trait, name string,
	byName map[string]cellmanifest.AdapterEntry,
	imports map[string]bool,
) (candidatePlan, error) {
	entry, provided := byName[name]
	if !provided {
		return candidatePlan{}, fmt.Errorf(
			"wiring port %q: no cell manifest provides an adapter named %q",
			trait, name,
		)
	}

	if entry.Adapter.Implements != trait {
		return candidatePlan{}, fmt.Errorf(
			"wiring port %q: candidate %q implements %q instead",
			trait, name, entry.Adapter.Implements,
		)
	}

	cp := candidatePlan{
		Name:       name,
		Type:       entry.Adapter.Type,
		ConfigType: entry.Adapter.Type + "Config",
		Fallible:   entry.Adapter.Fallible,
		Ports:      append([]string{}, entry.Adapter.Ports...),
	}

	for _, port := range entry.Adapter.Ports {
		cp.PortVars = append(cp.PortVars, rustname.Snake(port))
	}

	imports[p.Crate+"::"+entry.Adapter.Module+"::{"+cp.Type+", "+cp.ConfigType+"}"] = true

	for _, field := range sortedFieldNames(entry.Adapter.Config) {
		declared := entry.Adapter.Config[field]
		key := ConfigKey(name, field)

		cp.Fields = append(cp.Fields, fieldPlan{
			Name: field,
			Expr: readExpr(key, declared.Type),
		})

		p.Keys = append(p.Keys, pickedKey(declaredKey(key, fmt.Sprintf("adapter %q", name), declared), ConfigKey(trait), name))
	}

	return cp, nil
}

func keysOfDrivers(drivers map[string]cellmanifest.DriverEntry) map[string]bool {
	out := map[string]bool{}
	for name := range drivers {
		out[name] = true
	}

	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}
