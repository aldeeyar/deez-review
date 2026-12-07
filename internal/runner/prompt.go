package runner

import (
	"fmt"
	"strings"

	"github.com/aldeeyar/deez-review/internal/store"
)

// ReviewPrompt is the prompt for the initial review.
func ReviewPrompt(branchRef, baseRef, description, language string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review branch %[1]s against %[2]s. Get the change with: git diff %[2]s...%[1]s and git log --oneline %[2]s..%[1]s.\n", branchRef, baseRef)
	fmt.Fprintf(&b, "If the branch is not checked out, read file contents with git show %s:<path> instead of the working tree. Do not check out or modify anything.\n", branchRef)
	if description != "" {
		b.WriteString("\nTask description (what the change is supposed to do). Also check that the change matches it, and report anything missing or beyond it:\n")
		b.WriteString("<task>\n" + description + "\n</task>\n")
	}
	fmt.Fprintf(&b, "\nWrite the whole report in %s (keep code, identifiers, file paths and severity tags as is).", languageOr(language))
	return b.String()
}

// FollowupPrompt starts a fresh session for a question when the original
// review session is gone: it carries the review context inline.
func FollowupPrompt(m *store.Meta, report, question string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Earlier you reviewed branch %s against %s in this repository. The original session is no longer available, so its context is below.\n", m.Branch, m.Base)
	fmt.Fprintf(&b, "You can look at the change again with git diff, git log and git show (try origin/%s and %s). Do not check out or modify anything.\n", m.Branch, m.Branch)
	if m.Description != "" {
		b.WriteString("\n<task>\n" + m.Description + "\n</task>\n")
	}
	b.WriteString("\n<review_report>\n" + report + "\n</review_report>\n")
	fmt.Fprintf(&b, "\nAnswer the user's question about this review in %s.\n\n<question>\n%s\n</question>", languageOr(m.Language), question)
	return b.String()
}

func languageOr(lang string) string {
	if lang == "" {
		return "English" // reviews saved before languages were configurable
	}
	return lang
}
