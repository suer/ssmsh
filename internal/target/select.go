package target

import (
	"fmt"
	"os"
	"strings"

	"github.com/manifoldco/promptui"
	"golang.org/x/term"
)

type AmbiguousError struct {
	Name       string
	Candidates []Candidate
}

func (e *AmbiguousError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "multiple targets matched %q:\n", e.Name)
	for _, c := range e.Candidates {
		fmt.Fprintf(&b, "  %s (%s, launched %s)\n", c.Name, c.Label(), c.LaunchedAt())
	}
	return b.String()
}

var isInteractiveTerminal = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func InteractiveSelector() Selector {
	return func(name string, candidates []Candidate) (Candidate, error) {
		if !isInteractiveTerminal() {
			return Candidate{}, &AmbiguousError{Name: name, Candidates: candidates}
		}

		searcher := func(input string, index int) bool {
			c := candidates[index]
			target := strings.ToLower(c.Name + " " + c.Label())
			return strings.Contains(target, strings.ToLower(input))
		}

		prompt := promptui.Select{
			Label: fmt.Sprintf("Multiple targets matched %q (%d)", name, len(candidates)),
			Items: candidates,
			Templates: &promptui.SelectTemplates{
				Label:    "{{ . }}",
				Active:   "\U0001F449 {{ .Name | cyan }} ({{ .Label }}, launched {{ .LaunchedAt }})",
				Inactive: "  {{ .Name }} ({{ .Label }}, launched {{ .LaunchedAt }})",
				Selected: "Selected: {{ .Name }} ({{ .Label }}, launched {{ .LaunchedAt }})",
			},
			Searcher: searcher,
			Size:     10,
		}

		idx, _, err := prompt.Run()
		if err != nil {
			return Candidate{}, fmt.Errorf("selection cancelled: %w", err)
		}
		return candidates[idx], nil
	}
}
