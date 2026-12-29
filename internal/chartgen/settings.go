// Copyright 2026 Alexandre Mahdhaoui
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

package chartgen

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/healthchecks"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	addressSuffix       = "_addr"
	healthPort          = "health"
	longestPortName     = 15
	firstInexactNumber  = 1 << 53
	quotedForKubernetes = ` | quote | replace "$" "$$"`
)

var (
	templateName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	portName     = regexp.MustCompile(`^([a-z0-9]+-)*[a-z0-9]+$`)
	aLetter      = regexp.MustCompile(`[a-z]`)
)

type setting struct {
	configgen.Key
}

func settingsOfTheContainer(binary configgen.Binary) []setting {
	settings := []setting{}

	for _, key := range binary.Config {
		ofAnotherCommand := (key.General || len(binary.Commands) > 0) && !slices.Contains(key.Commands, program.ServeCommand)
		if key.ConfigFile || ofAnotherCommand {
			continue
		}

		if key.Name == program.ConfigKey(observability.Port) && key.Default == observability.Directory {
			key.Default = observability.Collector
		}

		settings = append(settings, setting{key})
	}

	return settings
}

func find(settings []setting, name string) (setting, bool) {
	at := slices.IndexFunc(settings, func(s setting) bool { return s.Name == name })
	if at == -1 {
		return setting{}, false
	}

	return settings[at], true
}

func (s setting) holdsEntries() bool {
	return s.Type == configgen.TypeList || s.Type == configgen.TypeMap
}

func (s setting) mustBeSet() bool {
	return s.Required || s.RequiredWhen != nil && s.Default == "" && !s.holdsEntries()
}

func (s setting) hasAValue() bool {
	if s.holdsEntries() {
		return !s.Required
	}

	return s.Default != "" && len(s.References()) == 0
}

func (s setting) value() any {
	switch {
	case !s.hasAValue():
		return nil
	case s.Type == configgen.TypeList:
		return s.DefaultList
	case s.Type == configgen.TypeMap:
		return s.DefaultMap
	case s.Type == configgen.TypeBool:
		on, _ := strconv.ParseBool(s.Default)

		return on
	case s.Type == configgen.TypeInt:
		number, _ := strconv.ParseInt(s.Default, 10, 64)
		if number >= firstInexactNumber || number <= -firstInexactNumber {
			return s.Default
		}

		return number
	default:
		return s.Default
	}
}

func valueOf(name string) string {
	if templateName.MatchString(name) {
		return ".Values." + name
	}

	return fmt.Sprintf("(index .Values %q)", name)
}

func requiredValueOf(name string) string {
	return fmt.Sprintf("required %q %s", name+" has no default, set it in values", valueOf(name))
}

func isSet(name string) string {
	return fmt.Sprintf(`not (has %s (list nil ""))`, valueOf(name))
}

func (s setting) read() string {
	if s.mustBeSet() {
		return requiredValueOf(s.Name)
	}

	return valueOf(s.Name)
}

func (s setting) variable() string { return "$" + rustname.Snake(s.Name) }

func (s setting) text() string {
	switch s.Type {
	case configgen.TypeBool:
		return s.refuseUnless(`kindIs "bool" %[1]s`, "holds no boolean, write true or false without quotes") +
			fmt.Sprintf(`{{ %s | quote }}`, s.variable())
	case configgen.TypeInt:
		return s.refuseUnless(
			fmt.Sprintf(`and (regexMatch "^-?[0-9]+$" (%%[1]s | toJson | trimAll "\"")) (or (not (kindIs "float64" %%[1]s)) (and (lt %%[1]s %[1]d.0) (gt %%[1]s -%[1]d.0)))`, firstInexactNumber),
			"holds no whole number, or one from 2^53 on, which needs quotes",
		) + fmt.Sprintf(`{{ %s | toJson | trimAll "\"" | quote }}`, s.variable())
	case configgen.TypeList:
		return s.refuseUnless(`kindIs "slice" %[1]s`, "holds no list") + fmt.Sprintf(
			`{{ range %[1]s }}{{ if or (not (kindIs "string" .)) (eq (toString .) "") (contains "," (toString .)) }}{{ fail %[2]q }}{{ end }}{{ end }}{{ join "," %[1]s%[3]s }}`,
			s.variable(), s.Name+" holds an entry that is no text, is empty or has a comma, put a number in quotes", quotedForKubernetes,
		)
	case configgen.TypeMap:
		return s.refuseUnless(`kindIs "map" %[1]s`, "holds no map") + fmt.Sprintf(
			`{{ $entryList := list }}{{ range $entryName, $entryValue := %[1]s }}{{ if or (not (kindIs "string" $entryValue)) (contains "," (toString $entryValue)) (contains "," $entryName) (contains "=" $entryName) }}{{ fail %[2]q }}{{ end }}{{ $entryList = append $entryList (printf "%%s=%%s" $entryName $entryValue) }}{{ end }}{{ join "," $entryList%[3]s }}`,
			s.variable(), s.Name+" holds a name with a comma or an equals sign, or a value that is no text or has a comma, put a number in quotes", quotedForKubernetes,
		)
	default:
		return s.readText(`has (kindOf %[1]s) (list "string" "int64")`) + fmt.Sprintf(`{{ %s%s }}`, s.variable(), quotedForKubernetes)
	}
}

func (s setting) readText(condition string) string {
	return s.refuseUnless(condition, "holds no text, a number and a boolean need quotes")
}

func (s setting) refuseUnless(condition, refusal string) string {
	return fmt.Sprintf(`{{ %[1]s := %[2]s }}{{ if not (`+condition+`) }}{{ fail %[3]q }}{{ end }}`, s.variable(), s.read(), s.Name+" "+refusal)
}

func (s setting) conditions(all []setting) ([]string, error) {
	conditions := []string{}

	if s.RequiredWhen != nil {
		choice, _ := find(all, s.RequiredWhen.Key)
		if len(choice.References()) > 0 {
			return nil, refusal.At(fmt.Errorf("config key %q waits on %q, whose default names another key, the chart cannot read the choice", s.Name, choice.Name), "x-required-when", "key")
		}

		conditions = append(conditions, choice.equals(s.RequiredWhen.Equals))
	}

	switch {
	case s.mustBeSet() || s.hasAValue():
		return conditions, nil
	case s.Secret:
		return append(conditions, isSet(SecretNameKey)), nil
	default:
		return append(conditions, isSet(s.Name)), nil
	}
}

func (s setting) equals(value string) string {
	if s.Type == configgen.TypeEnum {
		return fmt.Sprintf("eq (%s | toString | lower) %q", s.read(), strings.ToLower(value))
	}

	return fmt.Sprintf("eq (%s) %q", s.read(), value)
}

func allOf(conditions []string) string {
	if len(conditions) < 2 {
		return strings.Join(conditions, "")
	}

	return "and (" + strings.Join(conditions, ") (") + ")"
}

func envEntries(settings []setting) ([]envEntry, error) {
	entries := make([]envEntry, 0, len(settings))
	mistakes := []error{}

	for _, s := range settings {
		entry, err := s.envEntry(settings)
		mistakes = append(mistakes, refusal.At(err, s.Name))
		entries = append(entries, entry)
	}

	return entries, errors.Join(mistakes...)
}

func (s setting) envEntry(all []setting) (envEntry, error) {
	if slices.Contains(keysChartGenWrites, s.Name) {
		return envEntry{}, fmt.Errorf("config key %q clashes with the values key chart-gen writes itself, rename the config key", s.Name)
	}

	if s.HoldsRecords() {
		return envEntry{}, refusal.At(fmt.Errorf("config key %q is a list of objects, which only a config file can set, and the chart sets environment variables only", s.Name), "items")
	}

	if s.Secret && s.Default != "" {
		return envEntry{}, refusal.At(fmt.Errorf("config key %q carries x-secret and a default, a secret has no default because git holds no secret", s.Name), "default")
	}

	conditions, err := s.conditions(all)
	if err != nil {
		return envEntry{}, err
	}

	entry := envEntry{Name: s.Env, When: allOf(conditions)}
	if s.Secret {
		entry.SecretKey, entry.Optional = s.Name, !s.mustBeSet()
	} else {
		entry.Value = s.text()
	}

	return entry, nil
}

func portEntries(settings []setting) ([]portEntry, error) {
	entries := []portEntry{}
	mistakes := []error{}

	for _, s := range settings {
		if s.ListenProtocol == "" {
			continue
		}

		entry, err := s.portEntry(settings)
		if err == nil && slices.ContainsFunc(entries, func(earlier portEntry) bool { return earlier.Name == entry.Name }) {
			err = fmt.Errorf("config key %q gives the port the name %q, which another address uses, rename one of them", s.Name, entry.Name)
		}

		mistakes = append(mistakes, refusal.At(err, s.Name))
		entries = append(entries, entry)
	}

	return entries, errors.Join(append(mistakes, checkHealth(settings, entries))...)
}

func checkHealth(settings []setting, ports []portEntry) error {
	health, declared := find(settings, healthchecks.Setting)

	switch at := slices.IndexFunc(ports, func(p portEntry) bool { return p.Name == healthPort }); {
	case !declared && len(ports) == 0:
		return nil
	case !declared:
		return fmt.Errorf(
			"the program listens on an address and has no setting %s, Kubernetes asks /healthz and /readyz there, so add the setting with the default %s and x-listen-protocol: TCP, and answer both paths",
			healthchecks.Setting, healthchecks.Address)
	case health.ListenProtocol != "TCP":
		return refusal.At(fmt.Errorf("config key %q needs x-listen-protocol: TCP, Kubernetes asks /healthz and /readyz over HTTP", health.Name), health.Name)
	case at >= 0 && ports[at].When != "":
		return refusal.At(fmt.Errorf("config key %q can miss its value or its switch can be off, Kubernetes asks it in each case, so give it a default and no condition", health.Name), health.Name)
	default:
		return nil
	}
}

func (s setting) portEntry(all []setting) (portEntry, error) {
	server := strings.TrimSuffix(rustname.Snake(s.Name), addressSuffix)

	name := strings.ReplaceAll(server, "_", "-")
	if len(name) > longestPortName || !portName.MatchString(name) || !aLetter.MatchString(name) {
		return portEntry{}, fmt.Errorf(
			"config key %q gives the port the name %q, Kubernetes takes at most %d lower case letters, digits and single dashes with one letter, so rename the key",
			s.Name, name, longestPortName)
	}

	if len(s.References()) > 0 {
		return portEntry{}, refusal.At(fmt.Errorf(
			"config key %q is an address on which the program listens and its default names another key, the chart cannot read the port, so write the complete address", s.Name), "default")
	}

	conditions, _ := s.conditions(all)

	if flag, declared := find(all, program.DriverEnabledKey(server)); declared && flag.Type == configgen.TypeBool {
		conditions = append(conditions, flag.read())
	}

	return portEntry{Name: name, Protocol: s.ListenProtocol, Port: s.port(), When: allOf(conditions)}, nil
}

func (s setting) port() string {
	address := s.variable()
	port, host := address+"_port", address+"_host"

	return fmt.Sprintf(
		`%s`+
			`{{ %s := %s | splitList ":" | last | atoi }}{{ if le %s 0 }}{{ fail %q }}{{ end }}`+
			`{{ %s := %s | splitList ":" | initial | join ":" }}{{ if or (hasPrefix "127." %s) (eq %s "localhost" "[::1]") }}{{ fail %q }}{{ end }}`+
			`{{ %s }}`,
		s.readText(`kindIs "string" %[1]s`),
		port, address, port, s.Name+" does not end in an integer port above zero",
		host, address, host, host, s.Name+" binds a loopback host, so nothing outside the pod reaches it",
		port,
	)
}
