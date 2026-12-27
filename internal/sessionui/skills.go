package sessionui

import (
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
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

// skillItems are the skills whose slash command starts with prefix, the one
// typed in full first. A skill with the name of a command is left out: the
// command would run instead.
func skillItems(skills []Skill, prefix string) []menuItem {
	var out []menuItem
	for _, s := range skills {
		name := "/" + s.Name
		if _, ok := NamesSkill(name); !ok || isCommand(name) || !strings.HasPrefix(name, prefix) {
			continue
		}
		it := menuItem{label: name, does: strings.TrimSuffix(oneLine(s.Description), "."), value: name, skill: true}
		if name == prefix {
			out = append([]menuItem{it}, out...)
			continue
		}
		out = append(out, it)
	}
	return out
}

// takes is what the skill in the input says to write after its name, until
// something is written there.
func (m *model) takes() string {
	name, ok := strings.CutPrefix(m.input.Value(), "/")
	if !ok || m.menu.open() || isCommand("/"+strings.TrimSpace(name)) || m.skillsOf != m.project() {
		return ""
	}
	for _, s := range m.skills {
		if s.Name == strings.TrimSpace(name) {
			return oneLine(s.Hint)
		}
	}
	return ""
}

// project is the project of the open session, or the one a new session goes
// in.
func (m *model) project() string {
	if m.sessionID == "" {
		return m.o.Backend.Target().Project
	}
	return m.tr.session.Project
}

// readSkills reads the skills of the project a message is posted in.
func (m *model) readSkills() tea.Cmd {
	project := m.project()
	return m.serverCommand(false, func(backend Backend) tea.Msg {
		skills, err := backend.Skills(m.ctx, project)
		return skillsMsg{project: project, skills: skills, err: err}
	})
}

// slashItems are the commands and skills that start with prefix. Skills read
// for another project are not offered.
func (m *model) slashItems(prefix string) []menuItem {
	items := commandItems(prefix)
	if m.skillsOf != m.project() {
		return items
	}
	return append(items, skillItems(m.skills, prefix)...)
}

// showSkills takes the skills the server listed. An open menu gets them with
// its selection kept.
func (m *model) showSkills(msg skillsMsg) {
	if msg.err != nil {
		m.notice = "Could not list skills: " + msg.err.Error()
		return
	}
	if msg.project != m.project() {
		return
	}
	m.skills, m.skillsOf = msg.skills, msg.project
	if m.menu.kind != menuCommands {
		return
	}
	was, _ := m.menu.selected()
	m.menu = menu{kind: menuCommands, items: m.slashItems(m.input.Value())}
	for i, it := range m.menu.items {
		if it.value == was.value {
			m.menu.sel = i
		}
	}
}
