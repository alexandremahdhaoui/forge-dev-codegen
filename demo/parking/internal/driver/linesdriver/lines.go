package linesdriver

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"example.org/parking/internal/types/parkingtypes"
)

func Read(in io.Reader, sensor chan<- parkingtypes.Reading, closure chan<- parkingtypes.Closure) error {
	scanner := bufio.NewScanner(in)

	for scanner.Scan() {
		words := strings.Fields(scanner.Text())

		switch {
		case len(words) == 3 && (words[2] == "taken" || words[2] == "free"):
			sensor <- parkingtypes.Reading{Level: words[0], Place: words[1], Taken: words[2] == "taken"}
		case len(words) == 2 && (words[1] == "closed" || words[1] == "open"):
			closure <- parkingtypes.Closure{Level: words[0], Closed: words[1] == "closed"}
		default:
			return fmt.Errorf("reading %q: write for example: north 12 taken, or: north closed", scanner.Text())
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading the lines: %w", err)
	}

	return nil
}
