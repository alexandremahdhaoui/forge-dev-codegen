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
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/healthchecks"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	addressField = "addr"
	healthDriver = "health"
)

var errHealthIsTaken = errors.New("hexagonal-rust writes the driver health itself, it answers /healthz and /readyz, so choose another name")

type plan struct {
	Header       string
	Crate        string
	Binary       string
	BinaryIdent  string
	EnvPrefix    string
	ConfigType   string
	Ports        []portPlan
	Controllers  []controllerPlan
	Drivers      []driverPlan
	Imports      []string
	Keys         []specKey
	Secrets      []string
	BuildScripts []buildScriptPlan
	Tool         *toolPlan
	Version      string
	Description  string

	concrete  map[string]mountedDirectory
	databases map[string]string
}

func (p plan) HasTargets() bool {
	hasTarget := func(port portPlan) bool {
		return slices.ContainsFunc(port.Candidates, func(c candidatePlan) bool { return c.Target != "" })
	}

	return slices.ContainsFunc(p.Ports, hasTarget) ||
		p.Tool != nil && slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return slices.ContainsFunc(c.Ports, hasTarget) })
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

	ReadsSetting bool
	Injected     bool
	IsStore      bool
}

type candidatePlan struct {
	Name       string
	Database   string
	New        string
	ConfigType string
	Target     string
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
	Settings  *settingsPlan
	IsPreview bool
}

type settingsPlan struct {
	Name        string
	Var         string
	Fields      []fieldPlan
	Reads       bool
	AnswersOnce bool
	Kept        bool
}

type driverPlan struct {
	Name        string
	Var         string
	Type        string
	ConfigType  string
	EnabledVar  string
	Fields      []fieldPlan
	Settings    []string
	Controllers []string
	Drains      bool
	Traces      bool
	Listens     bool
	Wraps       bool

	AnswersRequests bool
}

func (p plan) AnswersRequests() bool {
	return slices.ContainsFunc(p.Drivers, func(d driverPlan) bool { return d.AnswersRequests })
}

func (p plan) Traces() bool {
	return slices.ContainsFunc(p.Drivers, func(d driverPlan) bool { return d.Traces })
}

func (p plan) Listens() bool {
	return slices.ContainsFunc(p.Drivers, func(d driverPlan) bool { return d.Listens })
}

func holdsInjected(ports []portPlan) bool {
	return slices.ContainsFunc(ports, func(port portPlan) bool { return port.Injected })
}

func (p plan) Injects() bool { return holdsInjected(p.Ports) }

func (p plan) InjectVariable() string { return p.envName(injectErrorsKey) }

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
	Format       string
	General      bool
	Commands     []string
	ArgumentOf   []string
	Property     map[string]any

	ListenProtocol string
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
		Format:      declared.Format,
	}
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

func readExpr(key string, declared cellmanifest.ConfigField) string {
	switch {
	case declared.Wiring == cellmanifest.OpenRequestsKey:
		return "u32::try_from(config." + key + ").ok().filter(|limit| *limit > 0).context(" +
			configgen.Quote("reading the parameter "+key+": the number is not from 1 to "+strconv.Itoa(math.MaxUint32)) + ")?"
	case declared.Wiring == cellmanifest.TimeLimitKey:
		return "u64::try_from(config." + key + ").ok().filter(|limit| *limit > 0).map(std::time::Duration::from_millis).context(" +
			configgen.Quote("reading the parameter "+key+": the time is not above 0") + ")?"
	case declared.Format == cellmanifest.FormatDirectory:
		return "std::path::absolute(&config." + key + ").context(" + configgen.Quote("reading the parameter "+key) + ")?"
	case declared.Format != "":
		return "config." + key + ".clone().into()"
	case rustType(declared.Type) == "String":
		return "config." + key + ".clone()"
	default:
		return "config." + key
	}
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

func buildPlan(w *writer, wiring program.Wiring, service string, cells cells) (plan, error) {
	merged := w.merged

	p := plan{
		Header:      header,
		Crate:       rustname.Snake(service),
		Binary:      wiring.Binary,
		BinaryIdent: rustname.Snake(wiring.Binary),
		EnvPrefix:   wiring.PrefixOfVariables(),
		ConfigType:  rustname.Pascal(service) + "Config",
		concrete:    w.concrete,
		databases:   w.databases,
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

	imports := map[string]bool{}

	if err := planDrivers(&p, w, wiring); err != nil {
		return plan{}, err
	}

	needed := map[string]bool{}

	for _, d := range p.Drivers {
		for _, name := range d.Controllers {
			needed[name] = false
		}
	}

	planControllers(&p, w, needed, imports)

	if len(cells.handwritten) == 0 {
		if err := checkEveryMethodIsCalled(w); err != nil {
			return plan{}, err
		}
	}

	if err := planPorts(&p, w, wiring, imports); err != nil {
		return plan{}, err
	}

	p.Imports = sortedKeys(imports)

	if merged.Tool != nil {
		if err := planTool(&p, w, wiring); err != nil {
			return plan{}, err
		}

		if err := planParameters(&p, w); err != nil {
			return plan{}, err
		}
	}

	if err := checkEveryChoiceIsUsed(p, wiring); err != nil {
		return plan{}, err
	}

	if err := planSettings(&p, w); err != nil {
		return plan{}, err
	}

	if err := sortKeys(&p); err != nil {
		return plan{}, err
	}

	if merged.Tool != nil {
		if err := fillFromConfig(&p, w); err != nil {
			return plan{}, err
		}
	} else if len(p.Drivers) > 0 {
		binary, err := configOf(p)
		if err != nil {
			return plan{}, err
		}

		p.Secrets = secretsOf(binary.Config)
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

func checkEveryMethodIsCalled(w *writer) error {
	called := map[string]bool{}

	for _, entry := range w.merged.Drivers {
		for _, call := range entry.Driver.Calls {
			called[call] = true
		}
	}

	if w.merged.Tool != nil {
		for _, c := range w.merged.Tool.Tool.Commands {
			called[c.Calls] = true
		}
	}

	mistakes := []error{}

	for _, c := range w.spec.Controllers {
		for _, m := range c.Methods {
			if call := c.Name + "." + m.Name; !called[call] {
				uncalled := fmt.Errorf("no driver calls %s, remove the method from %s or call it in a driver", call, controllers.File)
				mistakes = append(mistakes, refusal.In(refusal.Controllers, uncalled, "controllers", c.Name, "methods", m.Name))
			}
		}
	}

	return errors.Join(mistakes...)
}

func planDrivers(p *plan, w *writer, wiring program.Wiring) error {
	merged := w.merged
	provided := sortedKeys(keysOfDrivers(merged.Drivers))
	mistakes := []error{}
	aNameIsMisspelled := false

	for _, name := range sortedKeys(wiring.Drivers) {
		aNameIsMisspelled = aNameIsMisspelled || !slices.Contains(provided, name)

		if err := checkOpenRequests(name, merged.Drivers[name].Driver, wiring.Drivers[name].Limits); err != nil {
			mistakes = append(mistakes, err)

			continue
		}

		if err := planDriver(p, w, name, wiring.Drivers[name], provided); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("wiring driver %q: %w", name, err), "drivers", name))
		}
	}

	for _, name := range provided {
		if merged.Drivers[name].Driver.Command != "" {
			if merged.Tool == nil {
				mistakes = append(mistakes, fmt.Errorf("wiring driver %q: a command starts this driver, and the program has no commands, add the cell driver/cli", name))
			}

			continue
		}

		if _, wired := wiring.Drivers[name]; !wired && !aNameIsMisspelled {
			mistakes = append(mistakes, refusal.At(fmt.Errorf(
				"wiring the drivers: cell %q provides driver %q and the wiring never names it",
				merged.Drivers[name].Cell, name,
			), "drivers"))
		}
	}

	if p.Listens() {
		p.Keys = append(p.Keys, specKey{
			Key:            healthchecks.Setting,
			Owner:          "the health checks",
			Type:           "string",
			Default:        healthchecks.Address,
			Description:    "Address of the health checks /healthz and /readyz",
			ListenProtocol: "TCP",
		})
	}

	return errors.Join(mistakes...)
}

func checkOpenRequests(name string, driver cellmanifest.Driver, limits program.WiringLimits) error {
	hasALimit := driver.Config[cellmanifest.OpenRequestsField].Wiring == cellmanifest.OpenRequestsKey

	switch {
	case hasALimit && limits.OpenRequests == nil:
		return refusal.At(fmt.Errorf("driver %q answers requests and has no openRequests. Add a line such as openRequests: 256 below drivers.%s.limits", name, name), "drivers", name, "limits", cellmanifest.OpenRequestsKey)
	case !hasALimit && driver.Name != "" && limits.OpenRequests != nil:
		return refusal.At(fmt.Errorf("driver %q answers no HTTP and no gRPC requests, so openRequests limits nothing, remove openRequests", name), "drivers", name, "limits", cellmanifest.OpenRequestsKey)
	default:
		return nil
	}
}

func (p plan) HealthSources() string {
	return "--" + program.FlagName(healthchecks.Setting) + ", " + p.envName(healthchecks.Setting)
}

func planDriver(p *plan, w *writer, name string, wired program.WiringDriver, provided []string) error {
	if name == healthDriver {
		return errHealthIsTaken
	}

	entry, taken := w.merged.Drivers[name]
	if !taken {
		return fmt.Errorf("no cell manifest provides a driver with that name, the cells provide %s", list(provided))
	}

	if command := entry.Driver.Command; command != "" {
		return fmt.Errorf("the command %s starts this driver and nothing can switch it off, remove the entry", command)
	}

	if _, bound := entry.Driver.Config[addressField]; !bound && entry.Driver.Protocol != "" {
		return fmt.Errorf("it listens on %s and its config has no field %s, a chart reads the port from that address", entry.Driver.Protocol, addressField)
	}

	traits, err := w.spec.Traits(entry.Driver.Calls)
	if err != nil {
		return err
	}

	for _, call := range entry.Driver.Calls {
		if _, method, _ := w.spec.Call(call); method.Changes {
			return fmt.Errorf("it calls %s, which changes something, and only a command can show the changes and ask", call)
		}
	}

	typePath := p.Crate + "::" + entry.Driver.Module + "::" + entry.Driver.Type

	dp := driverPlan{
		Name:       name,
		Var:        rustname.Snake(name) + "_driver",
		Type:       typePath,
		ConfigType: typePath + "Config",
		EnabledVar: program.DriverEnabledKey(name),
		Drains:     entry.Driver.Drains,
		Traces:     entry.Driver.Traces,
		Listens:    entry.Driver.Protocol != "",
		Wraps:      entry.Driver.Wraps,
	}

	for _, field := range sortedFieldNames(entry.Driver.Config) {
		declared := entry.Driver.Config[field]
		key := program.ConfigKey(name, field)

		if declared.Wiring == cellmanifest.OpenRequestsKey {
			declared.Default = *wired.Limits.OpenRequests
			dp.AnswersRequests = true
		} else {
			dp.Settings = append(dp.Settings, "--"+program.FlagName(key), p.envName(key))
		}

		dp.Fields = append(dp.Fields, fieldPlan{
			Name: field,
			Expr: readExpr(key, declared),
		})

		planned := declaredKey(key, fmt.Sprintf("driver %q", name), declared)
		if field == addressField {
			planned.ListenProtocol = entry.Driver.Protocol
		}

		p.Keys = append(p.Keys, planned)
	}

	for _, trait := range traits {
		dp.Controllers = append(dp.Controllers, rustname.Snake(trait))
	}

	if dp.Traces {
		dp.Controllers = append(dp.Controllers, rustname.Snake(observability.Controller))
	}

	p.Keys = append(p.Keys, specKey{
		Key:         program.DriverEnabledKey(name),
		Owner:       fmt.Sprintf("driver %q", name),
		Type:        "boolean",
		Default:     wired.Enabled,
		Description: "Whether the " + name + " driver starts",
	})

	p.Drivers = append(p.Drivers, dp)

	return nil
}

func planControllers(p *plan, w *writer, changesOf map[string]bool, imports map[string]bool) {
	if _, needed := changesOf[rustname.Snake(authenticationController)]; needed {
		p.addController(controllerPlan{Trait: authenticationController, Ports: []string{crateports.TicketVerifierPort}}, imports)
	}

	if _, needed := changesOf[rustname.Snake(observability.Controller)]; needed {
		p.addController(controllerPlan{Trait: observability.Controller, Ports: []string{observability.Port}}, imports)
	}

	for _, c := range w.spec.Controllers {
		changes, needed := changesOf[c.Snake+"_controller"]
		if !needed {
			continue
		}

		cp := controllerPlan{Trait: c.Name + "Controller", Ports: c.Ports}

		if use := w.functions.Command(c.Name); use.Reads || changes {
			cp.Settings = &settingsPlan{Name: c.Name, Var: c.Snake + "_settings", Reads: use.Reads, Kept: changes}

			for _, field := range use.Settings {
				name := settingNamed(field, w.spec.Settings)
				cp.Settings.Fields = append(cp.Settings.Fields, fieldPlan{Name: field, Expr: settingExpr(name, w.spec.Settings.Properties[name])})
			}

			if use.Reads {
				imports[p.Crate+"::adapter::"+c.Snake+"_reads_system::"+c.Name+"ReadsSystem"] = true
			}

			imports[p.Crate+"::types::"+c.Snake+"_ports::"+c.Name+"Settings"] = true
		}

		p.addController(cp, imports)
	}

	sort.Slice(p.Controllers, func(i, j int) bool { return p.Controllers[i].Trait < p.Controllers[j].Trait })
}

func (p *plan) addController(cp controllerPlan, imports map[string]bool) {
	cp.Impl = cp.Trait + "WithPorts"
	if cp.Trait == authenticationController || cp.Trait == observability.Controller {
		cp.Impl = cp.Trait + "Impl"
	}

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

func (c controllerPlan) ReadsDirectory() bool {
	return c.Settings != nil && slices.ContainsFunc(c.Settings.Fields, func(f fieldPlan) bool { return strings.HasPrefix(f.Expr, directoryCall) })
}

func (p plan) ReadsDirectory() bool {
	return slices.ContainsFunc(p.Controllers, controllerPlan.ReadsDirectory)
}

func checkEveryChoiceIsUsed(p plan, wiring program.Wiring) error {
	ports := slices.Clone(p.Ports)

	if p.Tool != nil {
		for _, c := range p.Tool.Commands {
			ports = append(ports, c.Ports...)
		}
	}

	consumed := map[string]bool{}
	for _, port := range ports {
		consumed[port.Trait] = true
	}

	mistakes := []error{}

	for _, trait := range sortedKeys(wiring.Ports) {
		if !consumed[trait] {
			unused := fmt.Errorf("wiring port %q: no controller and no adapter consumes this port, the consumed ports are %s", trait, list(sortedKeys(consumed)))
			mistakes = append(mistakes, refusal.At(unused, "ports", trait))
		}
	}

	return errors.Join(mistakes...)
}

func planPorts(p *plan, w *writer, wiring program.Wiring, imports map[string]bool) error {
	merged := w.merged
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
	mistakes := []error{}

	for len(queue) > 0 {
		trait := queue[0]
		queue = queue[1:]

		if _, done := planned[trait]; done {
			continue
		}

		pp, err := planPort(p, trait, consumed[trait][0], wiring, merged, byName, imports)
		if err != nil {
			mistakes = append(mistakes, err)
		}

		pp.Injected, pp.IsStore = w.isInjected(trait), w.isStore(trait)
		planned[trait] = pp

		for _, cp := range pp.Candidates {
			for _, needed := range cp.Ports {
				consumed[needed] = append(consumed[needed], fmt.Sprintf("adapter %q", cp.Name))
				needs[trait] = append(needs[trait], needed)
				queue = append(queue, needed)
			}
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return err
	}

	order, err := orderPorts(planned, needs)
	if err != nil {
		return err
	}

	for _, trait := range order {
		p.Ports = append(p.Ports, planned[trait])
	}

	if holdsInjected(p.Ports) {
		p.Keys = append(p.Keys, specKey{
			Key:         injectErrorsKey,
			Owner:       "injectErrors of the wiring",
			Type:        "boolean",
			Default:     false,
			Description: "Whether a test can make a port fail, only a test environment sets true",
		})
	}

	return nil
}

func planPort(
	p *plan,
	trait, consumer string,
	wiring program.Wiring,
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
		ConfigVar: program.ConfigKey(trait),
		Names:     list(names),
	}

	imports[p.Crate+"::"+portEntry.Port.Module+"::"+trait] = true

	for _, name := range names {
		cp, err := planCandidate(p, trait, name, wiring.Ports[trait].TimeLimit, byName, imports)
		if err != nil {
			return portPlan{}, err
		}

		if cp.Database != "" {
			imports[p.Crate+"::port::"+transactionModule+"::Transactional"] = true
		}

		pp.Candidates = append(pp.Candidates, cp)
		pp.ReadsSetting = len(names) == 1 && len(byName[name].Adapter.Settings) > 0
	}

	if pp.ReadsSetting {
		return pp, nil
	}

	p.Keys = append(p.Keys, specKey{
		Key:         program.ConfigKey(trait),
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

func portBlock(trait, consumer string, wiring program.Wiring, merged cellmanifest.Merged) ([]string, string, error) {
	provided := []string{}
	isAClient := false

	for _, entry := range merged.Adapters {
		if entry.Adapter.Implements == trait {
			provided = append(provided, entry.Adapter.Name)
			isAClient = isAClient || entry.Adapter.Config[cellmanifest.TimeLimitField].Wiring == cellmanifest.TimeLimitKey
		}
	}

	sort.Strings(provided)

	if len(provided) == 0 {
		return nil, "", fmt.Errorf(
			"wiring the ports: %s consumes port %q and no cell provides an adapter for it",
			consumer, trait,
		)
	}

	block, isWired := wiring.Ports[trait]
	if err := checkTimeLimit(trait, isAClient, block); err != nil {
		return nil, "", err
	}

	switch {
	case block.Default == "" && len(provided) > 1:
		place := []any{"ports"}
		if isWired {
			place = append(place, trait)
		}

		return nil, "", refusal.At(fmt.Errorf(
			"wiring the ports: %s consumes port %q, the cells provide %s for it and the wiring names no choice",
			consumer, trait, list(provided),
		), place...)
	case block.Default == "":
		return provided, provided[0], nil
	case len(provided) == 1 && block.TimeLimit != nil:
		return nil, "", refusal.At(fmt.Errorf("wiring port %q: %s is its only adapter, so default chooses nothing, remove default", trait, provided[0]), "ports", trait, "default")
	case len(provided) == 1:
		return nil, "", refusal.At(fmt.Errorf("wiring port %q: %s is its only adapter, so the entry chooses nothing, remove the entry", trait, provided[0]), "ports", trait)
	}

	for _, name := range provided {
		if name == block.Default {
			return provided, block.Default, nil
		}
	}

	return nil, "", refusal.At(fmt.Errorf(
		"wiring port %q: the default is %q, which no cell provides, the cells provide %s",
		trait, block.Default, list(provided),
	), "ports", trait, "default")
}

func checkTimeLimit(trait string, isAClient bool, block program.WiringPort) error {
	switch {
	case isAClient && block.TimeLimit == nil:
		return refusal.At(fmt.Errorf("port %q calls another server and has no timeLimit. Add a line such as timeLimit: 5s below ports.%s", trait, trait), "ports", trait, cellmanifest.TimeLimitKey)
	case !isAClient && block.TimeLimit != nil:
		return refusal.At(fmt.Errorf("port %q waits for no other server, so timeLimit limits nothing, remove timeLimit", trait), "ports", trait, cellmanifest.TimeLimitKey)
	default:
		return nil
	}
}

func planCandidate(
	p *plan,
	trait, name string,
	timeLimit *string,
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
		Database:   p.databases[name],
		New:        entry.Adapter.Type + "::new",
		ConfigType: entry.Adapter.Type + "Config",
		Fallible:   entry.Adapter.Fallible,
		Ports:      append([]string{}, entry.Adapter.Ports...),
	}

	for _, port := range entry.Adapter.Ports {
		cp.PortVars = append(cp.PortVars, rustname.Snake(port))
	}

	module := p.Crate + "::" + entry.Adapter.Module

	if directory, isConcrete := p.concrete[name]; isConcrete {
		cp.New, cp.ConfigType, cp.Target = module+"::new", module+"::"+cp.ConfigType, directory.Target
	} else {
		imports[module+"::{"+entry.Adapter.Type+", "+cp.ConfigType+"}"] = true
	}

	for _, field := range sortedFieldNames(entry.Adapter.Config) {
		declared := entry.Adapter.Config[field]
		key := program.ConfigKey(name, field)

		if declared.Wiring == cellmanifest.TimeLimitKey {
			declared.Type, declared.Format, declared.Default = cellmanifest.FieldTypeString, cellmanifest.FormatDuration, *timeLimit
		}

		cp.Fields = append(cp.Fields, fieldPlan{
			Name: field,
			Expr: readExpr(key, declared),
		})

		p.Keys = append(p.Keys, pickedKey(declaredKey(key, fmt.Sprintf("adapter %q", name), declared), program.ConfigKey(trait), name))
	}

	for _, field := range sortedKeys(entry.Adapter.Settings) {
		cp.Fields = append(cp.Fields, fieldPlan{Name: field, Expr: entry.Adapter.Settings[field]})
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
