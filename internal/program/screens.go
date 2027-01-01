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

package program

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Screen struct {
	cellmanifest.Driver
	Ports       []Port
	Controllers []Controller
	Traits      []string
	Input       []wire.Parameter
}

func (c Command) ControllersOfTheScreen() []Controller {
	if c.Screen == nil {
		return nil
	}

	return c.Screen.Controllers
}

func (c Command) directoriesOfTheScreen() []string {
	if c.Screen == nil {
		return nil
	}

	return c.Screen.Screen.Directories
}

func (c Command) IsOnlyAScreen() bool { return c.Screen != nil && c.Shown.Calls == "" }

func (p *planner) addScreens() error {
	mistakes := []error{}

	for _, name := range sortedKeys(p.Merged.Drivers) {
		driver := p.Merged.Drivers[name].Driver
		if driver.Screen == nil {
			continue
		}

		if err := p.addScreen(driver); err != nil {
			mistakes = append(mistakes, fmt.Errorf("wiring driver %q: %w", name, err))
		}
	}

	return errors.Join(mistakes...)
}

func (p *planner) addScreen(driver cellmanifest.Driver) error {
	name := driver.Screen.Command
	at := slices.IndexFunc(p.Commands, func(c Command) bool { return c.Name == name })

	switch {
	case at == -1:
		for _, other := range p.Commands {
			if strings.HasPrefix(name, other.Name+" ") || strings.HasPrefix(other.Name, name+" ") {
				return fmt.Errorf("the command %s and the command %s begin with the same word, so the second word of one could also be an argument of the other, rename one of them", name, other.Name)
			}
		}

		at = len(p.Commands)
		p.Commands = append(p.Commands, Command{Name: name, About: "Open the screen"})
	case p.Commands[at].Screen != nil:
		return fmt.Errorf("the command %s opens the screen of the driver %s already, choose another command", name, p.Commands[at].Screen.Name)
	case !p.Commands[at].Asks():
		return fmt.Errorf("the command %s of cli.yaml has no flag --force to run without the screen, call a method with changes: true there or choose another command", name)
	}

	if err := p.Spec.RefuseAFailureAfterTheAnswer(driver.Calls); err != nil {
		return err
	}

	changesOf := map[string]bool{}

	for _, call := range driver.Calls {
		controller, method, err := p.Spec.Call(call)
		if err != nil {
			return err
		}

		trait := Controller{Controller: controller}.Trait()
		changesOf[trait] = changesOf[trait] || method.Changes
	}

	screen := &Screen{Driver: driver, Controllers: p.controllersFor(changesOf)}

	var err error
	if screen.Traits, err = p.Spec.Traits(slices.DeleteFunc(slices.Clone(driver.Calls), func(call string) bool { return call == driver.Screen.Apply })); err != nil {
		return err
	}

	ports, keys, err := p.portsOf(screen.Controllers)
	if err != nil {
		return err
	}

	screen.Ports = ports
	p.Commands[at].Screen = screen

	for _, key := range keys {
		p.addKeyOfACommand(key, name)
	}

	return nil
}

func (p *planner) addInputOfTheScreen(c *Command) error {
	if c.Screen == nil {
		return nil
	}

	start := c.Screen.Screen.Start
	c.Screen.Input = slices.DeleteFunc(slices.Clone(c.Input), wire.Parameter.IsForce)

	_, method, err := p.Spec.Call(start)
	if err != nil {
		return err
	}

	if _, err := wire.Parameters(p.Spec, "", method.Input, c.Screen.Input); err != nil {
		return fmt.Errorf("the screen starts with %s: %w", start, err)
	}

	return nil
}
