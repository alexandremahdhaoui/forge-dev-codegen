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

package reconcilergo

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const (
	kindLabels = "labels"
	kindObject = "object"
	kindValue  = "value"
)

type Finding struct {
	File   string
	Line   int
	Column int
	Reason string
	Repair string
}

func (f Finding) String() string {
	return f.Place() + ": " + f.Message()
}

func (f Finding) Place() string { return fmt.Sprintf("%s:%d:%d", f.File, f.Line, f.Column) }

func (f Finding) Message() string { return f.Reason + ". Repair: " + f.Repair }

type watch struct{ Name, Type string }

type managed struct {
	Kind       string
	Object     string
	APIVersion string
	Type       string
	Patterns   []string
	node       *yaml.Node
}

type reconciler struct {
	Object  string
	Name    string
	Watches []watch
	Manages []managed
	node    *yaml.Node
}

type checker struct {
	file       string
	findings   []Finding
	misspelled map[*yaml.Node]bool
}

var (
	goTypeName      = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	inputName       = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	builtinVersion  = regexp.MustCompile(`^([a-z0-9]+(\.[a-z0-9.]+\.k8s\.io|\.k8s\.io)?/)?v[0-9]+((alpha|beta)[0-9]+)?$`)
	usedInputNames  = []string{"log", "reconcile", "start"}
	reconcilersOnly = []string{"reconcilers"}

	kindsOutsideOfNamespaces = []string{
		"CSIDriver", "CSINode", "CertificateSigningRequest", "ClusterRole", "ClusterRoleBinding", "ClusterTrustBundle",
		"ComponentStatus", "DeviceClass", "DeviceTaintRule", "FlowSchema", "IPAddress", "IngressClass",
		"MutatingAdmissionPolicy", "MutatingAdmissionPolicyBinding", "MutatingWebhookConfiguration", "Namespace", "Node",
		"PersistentVolume", "PriorityClass", "PriorityLevelConfiguration", "ResourcePoolStatusRequest", "ResourceSlice",
		"RuntimeClass", "ServiceCIDR", "StorageClass", "StorageVersion", "StorageVersionMigration",
		"ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding", "ValidatingWebhookConfiguration",
		"VolumeAttachment", "VolumeAttributesClass",
	}
)

func Check(file string, document []byte) ([]reconciler, []Finding) {
	c := &checker{file: file, misspelled: map[*yaml.Node]bool{}}
	reconcilers := c.read(document)

	return reconcilers, c.findings
}

func (c *checker) report(n *yaml.Node, reason, repair string) {
	c.findings = append(c.findings, Finding{File: c.file, Line: max(n.Line, 1), Column: max(n.Column, 1), Reason: reason, Repair: repair})
}

func (c *checker) reportMissing(n *yaml.Node, reason, repair string) {
	if !c.misspelled[n] {
		c.report(n, reason, repair)
	}
}

func (c *checker) read(document []byte) []reconciler {
	start := &yaml.Node{}

	if err := configgen.RefuseASecondDocument(document); err != nil && len(strings.TrimSpace(string(document))) > 0 {
		root := yaml.Node{}
		if syntax := yaml.Unmarshal(document, &root); syntax != nil {
			c.report(start, "the document is no YAML, "+syntax.Error(), "correct the text at this line")
		} else {
			c.report(start, err.Error(), "keep one document")
		}

		return nil
	}

	root := yaml.Node{}
	if err := yaml.Unmarshal(document, &root); err != nil || len(root.Content) == 0 {
		c.report(start, "reconcilers is missing", "write the key reconcilers with one entry for each reconciler")
		return nil
	}

	fields := c.fields(root.Content[0], reconcilersOnly...)
	if fields["reconcilers"] == nil {
		c.reportMissing(root.Content[0], "reconcilers is missing", "write the key reconcilers with one entry for each reconciler")
		return nil
	}

	var all []reconciler

	for _, item := range c.entries("reconcilers", fields["reconcilers"]) {
		r, complete := c.reconciler(item)
		if !complete {
			continue
		}

		c.checkAgainst(all, r)
		all = append(all, r)
	}

	return all
}

func (c *checker) checkAgainst(earlier []reconciler, r reconciler) {
	for _, other := range earlier {
		if strings.EqualFold(other.Object+other.Name, r.Object+r.Name) {
			c.report(r.node, fmt.Sprintf("%s already has a reconciler in line %d", r.Object+r.Name, other.node.Line), "move the entries of manages into one reconciler")
			return
		}

		if (other.Object == "") != (r.Object == "") {
			c.report(r.node, "either all reconcilers have object or all have name", "move one of the two forms into a program of its own")
			return
		}
	}
}

func (c *checker) fields(n *yaml.Node, known ...string) map[string]*yaml.Node {
	held := map[string]*yaml.Node{}

	if n.Kind != yaml.MappingNode {
		c.misspelled[n] = true
		c.report(n, "this place needs the keys "+strings.Join(known, ", "), "write one key on each line")
		return held
	}

	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i]
		if !slices.Contains(known, key.Value) {
			c.misspelled[n] = true
			c.report(key, fmt.Sprintf("the key %s is unknown here", key.Value), "use one of "+strings.Join(known, ", "))
		}

		if held[key.Value] != nil {
			c.report(key, fmt.Sprintf("the key %s is written twice", key.Value), "keep one of the two lines")
		}

		held[key.Value] = n.Content[i+1]
	}

	return held
}

func (c *checker) entries(key string, n *yaml.Node) []*yaml.Node {
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		c.report(n, key+" needs a list with at least one entry", "start each entry on its own line with a hyphen")
		return nil
	}

	return n.Content
}

func (c *checker) typeName(n *yaml.Node) string {
	if n.Kind != yaml.ScalarNode || !goTypeName.MatchString(n.Value) {
		c.report(n, n.Value+" is no name of a Go type", "start the name with an upper case letter and use letters and digits")
		return ""
	}

	return n.Value
}

func (c *checker) reconciler(n *yaml.Node) (reconciler, bool) {
	before := len(c.findings)
	fields := c.fields(n, "object", "name", "watches", "manages")

	if len(c.findings) > before && len(fields) == 0 {
		return reconciler{}, false
	}

	if fields["manages"] == nil {
		c.reportMissing(n, "a reconciler needs manages", "list under manages what the program writes")
		return reconciler{}, false
	}

	if (fields["object"] == nil) == (fields["name"] == nil) {
		report := c.report
		if fields["object"] == nil {
			report = c.reportMissing
		}

		report(n, "a reconciler needs either object or name", "write object for a Kubernetes object, and name in a program without Kubernetes")

		return reconciler{}, false
	}

	r := reconciler{node: n}
	kinds := []string{kindLabels, kindObject}

	if fields["object"] != nil {
		r.Object = c.typeName(fields["object"])

		if fields["watches"] != nil {
			c.report(fields["watches"], "a reconciler of a Kubernetes object needs no watches, because manages already says what to watch", "remove watches")
		}
	} else {
		r.Name = c.typeName(fields["name"])
		r.Watches = c.watches(n, fields["watches"], r.Name)
		kinds = []string{kindValue}
	}

	for _, item := range c.entries("manages", fields["manages"]) {
		if m, complete := c.managed(item, kinds); complete {
			c.checkManagedTwice(r.Manages, m)
			r.Manages = append(r.Manages, m)
		}
	}

	return r, len(c.findings) == before
}

func (c *checker) checkManagedTwice(earlier []managed, m managed) {
	for _, other := range earlier {
		if other.Kind == kindValue {
			c.report(m.node, "a reconciler with name manages one value", "write a second reconciler for the second value")
			return
		}

		if other.Kind == m.Kind && other.Object == m.Object {
			c.report(m.node, fmt.Sprintf("manages holds %s twice", strings.TrimSpace(m.Kind+" "+m.Object)), "merge both entries")
			return
		}
	}
}

func (c *checker) watches(n, list *yaml.Node, reconciler string) []watch {
	if list == nil {
		c.reportMissing(n, "a program without Kubernetes needs watches, or nothing starts a run after the first one", "write watches with the name and the type of each input")
		return nil
	}

	var all []watch

	for _, item := range c.entries("watches", list) {
		fields := c.fields(item, "name", "type")
		if fields["name"] == nil || fields["type"] == nil {
			c.reportMissing(item, "an entry of watches needs name and type", "write both keys")
			continue
		}

		name := fields["name"]

		switch {
		case !inputName.MatchString(name.Value):
			c.report(name, name.Value+" is no name of an input", "start the name with a lower case letter and use letters and digits")
		case slices.Contains(usedInputNames, name.Value):
			c.report(name, "the generated code already uses the name "+name.Value, "choose another name for the input")
		case title(name.Value) == reconciler:
			c.report(name, "the input "+name.Value+" has the name of its reconciler", "choose another name for the input")
		case slices.ContainsFunc(all, func(other watch) bool { return other.Name == name.Value }):
			c.report(name, fmt.Sprintf("watches holds %s twice", name.Value), "give each input its own name")
		}

		all = append(all, watch{Name: name.Value, Type: c.typeName(fields["type"])})
	}

	return all
}

func (c *checker) managed(n *yaml.Node, allowed []string) (managed, bool) {
	kind := kindOf(n)
	if kind == nil {
		c.report(n, "an entry of manages needs kind", "write "+kindsInWords(allowed))
		return managed{}, false
	}

	keys := map[string][]string{
		kindLabels: {"kind", "owns"},
		kindObject: {"kind", "apiVersion", "object"},
		kindValue:  {"kind", "type"},
	}[kind.Value]

	if keys == nil {
		c.report(kind, fmt.Sprintf("the kind %s is unknown", kind.Value), "write "+kindsInWords(allowed))
		return managed{}, false
	}

	if !slices.Contains(allowed, kind.Value) {
		c.report(kind, fmt.Sprintf("the kind %s does not fit here", kind.Value), "write "+kindsInWords(allowed))
		return managed{}, false
	}

	before := len(c.findings)
	m := managed{Kind: kind.Value, node: n}
	fields := c.fields(n, keys...)

	switch kind.Value {
	case kindLabels:
		c.readLabels(&m, n, fields)
	case kindObject:
		c.readObject(&m, n, fields)
	case kindValue:
		c.readValue(&m, n, fields)
	}

	return m, len(c.findings) == before
}

func kindOf(n *yaml.Node) *yaml.Node {
	if n.Kind != yaml.MappingNode {
		return nil
	}

	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "kind" {
			return n.Content[i+1]
		}
	}

	return nil
}

func kindsInWords(kinds []string) string {
	return "kind: " + strings.Join(kinds, " or kind: ")
}

func (c *checker) readLabels(m *managed, n *yaml.Node, fields map[string]*yaml.Node) {
	if fields["owns"] == nil {
		c.reportMissing(n, "the kind labels needs owns, or the program would own no label", "write owns with one pattern on each line")
		return
	}

	var checked []patternCheck

	for _, item := range c.entries("owns", fields["owns"]) {
		pattern := c.fields(item, "pattern")["pattern"]
		if pattern == nil {
			c.reportMissing(item, "an entry of owns needs pattern", "write pattern with a regular expression")
			continue
		}

		m.Patterns = append(m.Patterns, pattern.Value)

		if check, right := c.checkPattern(pattern); right && check.addsLabelsTo(checked) {
			checked = append(checked, check)
		}
	}
}

func (c *checker) readObject(m *managed, n *yaml.Node, fields map[string]*yaml.Node) {
	if fields["object"] == nil || fields["apiVersion"] == nil {
		c.reportMissing(n, "the kind object needs apiVersion and object, because one name can exist in two API groups", "write for example apiVersion: apps/v1 and object: Deployment")
		return
	}

	version := fields["apiVersion"]
	if !builtinVersion.MatchString(version.Value) {
		c.report(version, version.Value+" is no API version of Kubernetes itself", "write for example v1 or apps/v1")
	}

	m.APIVersion, m.Object = version.Value, c.typeName(fields["object"])

	if slices.Contains(kindsOutsideOfNamespaces, m.Object) {
		c.report(fields["object"], fmt.Sprintf("a %s stands outside of every namespace, and its owner stands inside of one", m.Object), "remove the entry, because Kubernetes allows no such owner")
	}
}

func (c *checker) readValue(m *managed, n *yaml.Node, fields map[string]*yaml.Node) {
	if fields["type"] == nil {
		c.reportMissing(n, "the kind value needs type", "write the Go type that your function returns")
		return
	}

	m.Type = c.typeName(fields["type"])
}
