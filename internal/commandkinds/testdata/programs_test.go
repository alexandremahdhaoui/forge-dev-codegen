package cases_test

import (
	"context"
	"strings"
	"testing"

	"example.org/cases/everything/internal/adapter/runadapter"
	"example.org/cases/everything/internal/types/runtypes"
)

func TestASignalWithoutANameIsShownWithItsNumberOnly(t *testing.T) {
	s := newSandbox(t)
	s.run(`printf '#!/bin/sh\nkill -34 $$\n' > program && chmod +x program`)

	reads := runadapter.NewSampleReads(runtypes.SampleSettings{Program: s.path("program")})

	answer, err := reads.ReadOutputOfProgram(context.Background(), runtypes.ReadProgramOutput{})
	if err == nil || !strings.HasSuffix(err.Error(), "/program ended with signal: 34") {
		t.Errorf("a program that ends with signal 34 gives %+v with the error %v", answer, err)
	}
}

func TestTheProgramThatStartsIsTheProgramThatTheCheckFoundInThePathOfTheCaller(t *testing.T) {
	for _, program := range []string{"uname", "only-for-the-caller"} {
		t.Run(program, func(t *testing.T) {
			s := newSandbox(t)
			s.run("mkdir directory")
			s.run(`printf '#!/bin/sh\necho caller > "${0%%/*}/said"\necho caller\n' > directory/` + program)
			s.run("chmod +x directory/" + program)

			settings := runtypes.SampleSettings{Program: program}
			environment := []runtypes.Variable{{Name: "PATH", Value: s.path("directory")}}

			answer, err := runadapter.NewSampleReads(settings).ReadOutputOfProgram(context.Background(), runtypes.ReadProgramOutput{Environment: environment})
			if err != nil || string(answer.Stdout) != "caller\n" {
				t.Errorf("reading the output gives %+v with the error %v", answer, err)
			}

			s.run("rm -f directory/said")

			changes := runtypes.NewSampleChanges(settings)
			changes.RunProgramProgram(runtypes.RunProgram{Environment: environment})

			run := runadapter.New(s.path("state"))
			defer run.Release()

			checked, err := run.Check(context.Background(), changes.List())
			if err != nil {
				t.Fatal(err)
			}

			if _, err := checked.Perform(context.Background()); err != nil {
				t.Errorf("starting the program gives %v", err)
			}

			s.prints("cat directory/said 2> /dev/null || echo never", "caller")
		})
	}
}
