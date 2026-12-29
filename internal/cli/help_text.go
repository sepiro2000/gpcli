package cli

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Wrap prose, but keep commands and JSON examples intact for copying.
func (p *printer) wrapped(prefix, text string) {
	const width = 94
	indent := utf8.RuneCountInString(prefix)
	column := indent
	p.WriteString(prefix)
	for _, word := range strings.Fields(text) {
		length := utf8.RuneCountInString(word)
		if column > indent && column+1+length > width {
			p.WriteByte('\n')
			p.WriteString(strings.Repeat(" ", indent))
			column = indent
		}
		if column > indent {
			p.WriteByte(' ')
			column++
		}
		p.WriteString(word)
		column += length
	}
	p.WriteByte('\n')
}

func (p *printer) help(name string, all bool) {
	if all {
		p.index()
		for _, group := range helpGroups {
			for _, id := range group.names {
				p.line("\n%s", strings.Repeat("─", 72))
				p.commandHelp(id)
			}
		}
		for _, id := range topicOrder {
			p.line("\n%s", strings.Repeat("─", 72))
			p.topicHelp(id)
		}
		return
	}
	if name == "" {
		p.index()
		return
	}
	if isTopic(name) {
		p.topicHelp(name)
		return
	}
	p.commandHelp(name)
}

func (p *printer) index() {
	p.line("gpcli %s   Google Play Console from your terminal", Version)
	p.line("\nUsage  gpcli <command> [options]")
	p.line("       gpcli help [command | topic] [--json]")
	p.line("       gpcli help --all [--json]")
	for _, group := range helpGroups {
		p.section(group.label)
		for _, id := range group.names {
			p.wrapped("  "+pad(id, 14), commands[id].Description)
		}
	}
	p.section("Quick start")
	p.line("  gpcli plan --package com.example.app --language ko-KR --title '산책 노트'")
	p.line("  gpcli plan --package com.example.app --assets store")
	p.line("  gpcli status --package com.example.app --track internal")
	p.line("  gpcli help publish --json")
	p.section("Topics  ·  gpcli help TOPIC")
	for _, id := range topicOrder {
		p.line("  %-14s%s", id, helpTopics[id].Title)
	}
	p.section("Output")
	p.wrapped("  ", "Use --json for one result on stdout, --pretty for indented JSON, or --text for terminal output. The default is text on a terminal and JSON when piped.")
	p.wrapped("  ", "Use -h or --help for command details and -v or --version for the installed version.")
	p.section("Before publishing")
	p.wrapped("  ", "Start with plan, compare with diff and check the target before publish. "+safetyNote)
}

func pad(text string, width int) string {
	return text + strings.Repeat(" ", max(1, width-utf8.RuneCountInString(text)))
}

func (p *printer) topicHelp(id string) {
	topic := helpTopics[id]
	p.line("gpcli help %s  ·  %s", id, topic.Title)
	for _, section := range topic.Sections {
		p.section(section.Title)
		for _, text := range section.Lines {
			if strings.HasPrefix(text, "gpcli ") || strings.HasPrefix(text, "{") {
				p.line("  %s", text)
			} else {
				p.wrapped("  ", text)
			}
		}
	}
}

func (p *printer) commandHelp(id string) {
	m := info(id, true)
	p.line("gpcli %s  ·  %s", id, m.Description)
	p.section("Usage")
	for _, line := range m.Usage {
		p.line("  %s", line)
	}
	p.section("Effects")
	p.wrapped("  ", m.Effect)
	if len(m.Required) > 0 {
		p.line("  Required flags  --%s", strings.Join(m.Required, ", --"))
	}
	p.section("Examples")
	for _, ex := range m.Examples {
		mark := ""
		if ex.Write {
			mark = "[remote write] "
		}
		p.line("  %s%s", mark, ex.Purpose)
		p.line("    %s", ex.Command)
	}
	p.section("Rules")
	for _, rule := range m.Rules {
		p.wrapped("  • ", rule)
	}
	for _, group := range flagGroups {
		printed := false
		for _, key := range group.keys {
			if !slices.Contains(m.Flags, key) && !slices.Contains(globalFlags, key) {
				continue
			}
			if !printed {
				p.section(group.label)
				printed = true
			}
			f := option(id, key)
			label := "--" + key
			if f.Alias != "" {
				label = f.Alias + ", " + label
			}
			if f.Value != "" {
				label += " " + f.Value
			}
			desc := f.Description
			if f.Required {
				desc = "Required. " + desc
			} else if f.RequiredForWrite {
				desc = "Required for writes. " + desc
			}
			if len(f.Choices) > 0 && key == "type" {
				desc += " Choices include " + strings.Join(f.Choices, ", ") + "."
			}
			p.wrapped("  "+pad(label, 30), desc)
		}
	}
	p.section("JSON result  ·  data")
	if len(m.States) > 0 {
		p.line("  %-24s%s", "state", strings.Join(m.States, ", "))
	}
	for _, key := range sorted(m.Output) {
		p.wrapped("  "+pad(key, 24), m.Output[key])
	}
	p.wrapped("  ", "On failure read error.code, error.hint and error.details. Run gpcli help errors for exit codes and recovery.")
	if m.Effects.Network != "never" {
		p.section("Authentication")
		p.wrapped("  ", authNote)
	}
	p.section("See also  ·  gpcli help TOPIC")
	p.line("  %s", strings.Join(m.See, "   "))
}
