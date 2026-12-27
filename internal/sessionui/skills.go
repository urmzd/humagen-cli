package sessionui

import (
	"regexp"
	"strings"
)

// skillCommand is a slash command that names a skill at the start of a
// message: a skill's name, up to a space or the punctuation a sentence puts
// after a word. A path is not one, and neither is a repository's repo:<name>,
// which the server leaves unanswered when it cannot run it.
var skillCommand = regexp.MustCompile(`^/([a-z][a-z0-9]*(?:-[a-z0-9]+)*)(?:[.,;:!?)]?(?:\s|$))`)

// NamesSkill is the skill a message starts with as a slash command, such as
// review in "/review the launch". The server decides whether it has one.
func NamesSkill(text string) (string, bool) {
	m := skillCommand.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// SkillShown is a person's message as the terminal shows it: a skill it
// starts with is a slash command, though the server keeps it as $<name>. The
// console shows it so too.
func SkillShown(text string) string {
	if rest, ok := strings.CutPrefix(text, "$"); ok {
		if _, ok := NamesSkill("/" + rest); ok {
			return "/" + rest
		}
	}
	return text
}

// isCommand reports whether a word is one of the terminal's own commands.
// They win over a skill of the same name.
func isCommand(word string) bool {
	for _, c := range commands {
		if c.name == word {
			return true
		}
	}
	return word == "/exit"
}

// firstWord is a line up to its first space.
func firstWord(line string) string {
	word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
	word, _, _ = strings.Cut(word, "\n")
	return word
}

// unknownCommand reports whether a line starts with a slash and is nothing
// the terminal or the server can read: no command, no skill's name, and no
// path, which is part of what a person says.
func unknownCommand(line string) bool {
	word := firstWord(line)
	if !strings.HasPrefix(word, "/") || isCommand(word) {
		return false
	}
	_, skill := NamesSkill(line)
	return !skill && !strings.Contains(word[1:], "/")
}
