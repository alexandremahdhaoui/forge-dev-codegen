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

package labelkeys

import (
	"encoding/binary"
	"errors"
	"fmt"
	"regexp/syntax"
	"slices"
	"strings"
)

const (
	letters      = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ-_./"
	domainLimit  = 253
	nameLimit    = 63
	statesLimit  = 5000
	visitedLimit = 5000000
	domainPart   = `[a-z0-9]([-a-z0-9]*[a-z0-9])?`
	validKey     = `^(` + domainPart + `(\.` + domainPart + `)*/)?[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$`
)

var ErrTooLarge = errors.New("the automaton of the pattern is too large to decide")

type state struct {
	threads  []uint32
	start    bool
	accepted bool
	dead     bool
	next     [len(letters)]int32
}

type Keys struct {
	program *syntax.Prog
	states  []*state
	known   map[string]int32
}

func Matching(expression string) (*Keys, error) {
	parsed, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		return nil, fmt.Errorf("parsing %q: %w", expression, err)
	}
	program, err := syntax.Compile(parsed.Simplify())
	if err != nil {
		return nil, fmt.Errorf("compiling %q: %w", expression, err)
	}
	k := &Keys{program: program, known: map[string]int32{}}
	k.add([]uint32{uint32(program.Start)}, true)
	return k, nil
}

func (k *Keys) add(threads []uint32, start bool) int32 {
	slices.Sort(threads)
	threads = slices.Compact(threads)
	name := []byte{0}
	if start {
		name[0] = 1
	}
	for _, thread := range threads {
		name = binary.AppendUvarint(name, uint64(thread))
	}
	if id, found := k.known[string(name)]; found {
		return id
	}
	s := &state{threads: threads, start: start, dead: len(threads) == 0}
	for i := range s.next {
		s.next[i] = -1
	}
	for _, pc := range k.follow(s, true) {
		s.accepted = s.accepted || k.program.Inst[pc].Op == syntax.InstMatch
	}
	id := int32(len(k.states))
	k.states = append(k.states, s)
	k.known[string(name)] = id
	return id
}

func (k *Keys) follow(s *state, end bool) []uint32 {
	var holds syntax.EmptyOp
	if s.start {
		holds |= syntax.EmptyBeginText | syntax.EmptyBeginLine
	}
	if end {
		holds |= syntax.EmptyEndText | syntax.EmptyEndLine
	}
	var reached []uint32
	seen := map[uint32]bool{}
	todo := slices.Clone(s.threads)
	for len(todo) > 0 {
		pc := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[pc] {
			continue
		}
		seen[pc] = true
		switch inst := k.program.Inst[pc]; inst.Op {
		case syntax.InstAlt, syntax.InstAltMatch:
			todo = append(todo, inst.Out, inst.Arg)
		case syntax.InstCapture, syntax.InstNop:
			todo = append(todo, inst.Out)
		case syntax.InstEmptyWidth:
			if syntax.EmptyOp(inst.Arg)&^holds == 0 {
				todo = append(todo, inst.Out)
			}
		case syntax.InstFail:
		case syntax.InstMatch, syntax.InstRune, syntax.InstRune1, syntax.InstRuneAny, syntax.InstRuneAnyNotNL:
			reached = append(reached, pc)
		}
	}
	return reached
}

func (k *Keys) step(id int32, letter int) (int32, error) {
	s := k.states[id]
	if s.next[letter] >= 0 {
		return s.next[letter], nil
	}
	if len(k.states) > statesLimit {
		return 0, ErrTooLarge
	}
	var threads []uint32
	for _, pc := range k.follow(s, false) {
		inst := &k.program.Inst[pc]
		if inst.Op != syntax.InstMatch && inst.MatchRune(rune(letters[letter])) {
			threads = append(threads, inst.Out)
		}
	}
	s.next[letter] = k.add(threads, false)
	return s.next[letter], nil
}

type position struct {
	key, in, notIn int32
	other          int32
	length         int16
	slash          bool
}

type visit struct {
	position
	from   int
	letter byte
}

func Example(in, alsoIn, notIn *Keys) (string, bool, error) {
	valid, err := Matching(validKey)
	if err != nil {
		return "", false, err
	}
	visits := []visit{{from: -1}}
	seen := map[position]bool{visits[0].position: true}
	for i := 0; i < len(visits); i++ {
		if len(visits) > visitedLimit {
			return "", false, ErrTooLarge
		}
		at := visits[i].position
		accepted := valid.states[at.key].accepted && in.states[at.in].accepted && at.length <= nameLimit
		if alsoIn != nil {
			accepted = accepted && alsoIn.states[at.other].accepted
		}
		if notIn != nil {
			accepted = accepted && !notIn.states[at.notIn].accepted
		}
		if accepted {
			return text(visits, i), true, nil
		}
		for letter := range len(letters) {
			next := at
			next.length++
			if letters[letter] == '/' {
				next.slash, next.length = true, 0
			}
			if at.slash && next.length > nameLimit || !at.slash && at.length >= domainLimit && !next.slash {
				continue
			}
			if next.key, err = valid.step(at.key, letter); err != nil {
				return "", false, err
			}
			if next.in, err = in.step(at.in, letter); err != nil {
				return "", false, err
			}
			if valid.states[next.key].dead || in.states[next.in].dead {
				continue
			}
			if alsoIn != nil {
				if next.other, err = alsoIn.step(at.other, letter); err != nil {
					return "", false, err
				}
				if alsoIn.states[next.other].dead {
					continue
				}
			}
			if notIn != nil {
				if next.notIn, err = notIn.step(at.notIn, letter); err != nil {
					return "", false, err
				}
			}
			if !seen[next] {
				seen[next] = true
				visits = append(visits, visit{next, i, letters[letter]})
			}
		}
	}
	return "", false, nil
}

func text(visits []visit, at int) string {
	var out []byte
	for ; visits[at].from >= 0; at = visits[at].from {
		out = append(out, visits[at].letter)
	}
	slices.Reverse(out)
	return string(out)
}

func Domain(key string) string {
	domain, _, found := strings.Cut(key, "/")
	if !found {
		return ""
	}
	return domain
}
