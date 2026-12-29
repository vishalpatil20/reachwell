package capture

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ErrNoInput means the answer stream ended before a question was answered. That
// is what happens when the command is run from a script without --yes, and it
// is reported rather than guessed at.
var ErrNoInput = errors.New("stdin ended before the question was answered")

const maxAttempts = 20

// Prompter asks the questions only the operator can answer. Questions go to out
// (stderr in the CLI) so stdout stays clean for results and --json.
type Prompter struct {
	in  *bufio.Reader
	out io.Writer
}

// NewPrompter reads answers from in and writes questions to out.
func NewPrompter(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{in: bufio.NewReader(in), out: out}
}

// Ask prints the question with its default and returns the answer, using def
// when the line is empty.
func (p *Prompter) Ask(label, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(p.out, "       %s [%s]: ", label, def)
	} else {
		fmt.Fprintf(p.out, "       %s: ", label)
	}
	line, err := p.readLine()
	if err != nil {
		return "", err
	}
	if line == "" {
		return def, nil
	}
	return line, nil
}

// AskValid repeats the question until validate accepts the answer, printing why
// it was rejected. A wrong --why or a page URL on the wrong host costs one more
// line here instead of the whole run.
func (p *Prompter) AskValid(label, def string, validate func(string) error) (string, error) {
	for attempt := 0; attempt < maxAttempts; attempt++ {
		got, err := p.Ask(label, def)
		if err != nil {
			return "", err
		}
		if verr := validate(got); verr != nil {
			fmt.Fprintf(p.out, "       %v\n", verr)
			continue
		}
		return got, nil
	}
	return "", fmt.Errorf("gave up after %d tries at %q", maxAttempts, label)
}

// Choose shows n numbered options and returns the 0-based index chosen, using
// def when the answer is empty.
func (p *Prompter) Choose(label string, n, def int) (int, error) {
	if n < 1 {
		return 0, fmt.Errorf("no options to choose from")
	}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		fmt.Fprintf(p.out, "       %s [%d]: ", label, def+1)
		line, err := p.readLine()
		if err != nil {
			return 0, err
		}
		if line == "" {
			return def, nil
		}
		num, convErr := strconv.Atoi(line)
		if convErr != nil || num < 1 || num > n {
			fmt.Fprintf(p.out, "       enter a number between 1 and %d\n", n)
			continue
		}
		return num - 1, nil
	}
	return 0, fmt.Errorf("gave up after %d tries at %q", maxAttempts, label)
}

// Confirm asks a yes/no question with a default.
func (p *Prompter) Confirm(label string, def bool) (bool, error) {
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		fmt.Fprintf(p.out, "       %s [%s]: ", label, hint)
		line, err := p.readLine()
		if err != nil {
			return false, err
		}
		switch strings.ToLower(line) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Fprintf(p.out, "       answer y or n\n")
	}
	return false, fmt.Errorf("gave up after %d tries at %q", maxAttempts, label)
}

// readLine returns one trimmed line of input. A last line without a trailing
// newline still counts as an answer.
func (p *Prompter) readLine() (string, error) {
	line, err := p.in.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) && line == "" {
			return "", ErrNoInput
		}
		if !errors.Is(err, io.EOF) {
			return "", err
		}
	}
	return strings.TrimSpace(line), nil
}
