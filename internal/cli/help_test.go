package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestHelpIsAnOfflineCommandContract(t *testing.T) {
	h := newHarness(t)
	t.Setenv("GPCLI_ACCESS_TOKEN", "")
	all := h.ok("help", "--all", "--json")
	match(t, len(nested(all, "commands")), len(commands))
	match(t, len(nested(all, "topics")), len(helpTopics))
	var groups []string
	for _, group := range flagGroups {
		groups = append(groups, group.keys...)
	}
	match(t, ordered(groups), sorted(descriptions))
	match(t, ordered(topicOrder), sorted(helpTopics))
	for _, id := range sorted(commands) {
		detail := h.ok("help", id, "--json")
		if id != "help" {
			match(t, h.ok(id, "--help", "--json"), detail)
		}
		cmd := nested(nested(detail, "commands"), id)
		match(t, cmd, nested(nested(all, "commands"), id))
		if len(items(cmd, "synopsis")) == 0 || len(items(cmd, "examples")) == 0 || len(nested(cmd, "resultFields")) == 0 || len(items(cmd, "rules")) == 0 || str(cmd, "behavior") == "" {
			t.Fatalf("%s lacks detailed help", id)
		}
		for _, topic := range items(cmd, "seeAlso") {
			if _, err := parse([]string{"help", topic.(string)}); err != nil {
				t.Fatalf("bad cross reference %s => %v", id, topic)
			}
		}
		valid := slices.Concat(commands[id].Flags, globalFlags)
		for _, k := range valid {
			opts := nested(nested(detail, "options"), "--"+k)
			if len(opts) == 0 || str(opts, "description") == "" {
				t.Fatalf("missing option %s --%s", id, k)
			}
			if !slices.Contains(globalFlags, k) {
				match(t, opts, nested(nested(nested(all, "commandOptions"), id), "--"+k))
			}
			match(t, opts["required"], slices.Contains(requiredFlags[id], k))
			if opts["type"] == "string" && opts["valueName"] == nil {
				t.Fatalf("missing value label for %s --%s", id, k)
			}
			for _, other := range items(opts, "requires") {
				if !slices.Contains(valid, other.(string)) {
					t.Fatalf("unknown required %s --%v", id, other)
				}
			}
			for _, other := range items(opts, "conflictsWith") {
				peer := nested(nested(detail, "options"), "--"+other.(string))
				if !slices.Contains(items(peer, "conflictsWith"), any(k)) {
					t.Fatalf("asymmetric conflict %s --%s --%v", id, k, other)
				}
			}
		}
	}
	rc, txt, _ := h.invoke(t.Context(), "", true, "help", "--all")
	match(t, rc, 0)
	contains(t, txt, "--expect-diff", "[remote write]", "--user-fraction", "--file", "OUTCOME_UNKNOWN", "gpcli help images")
	match(t, nested(h.failure(2, "USAGE", "publish", "--bad"), "details")["helpArgv"], []any{"help", "publish", "--json"})
	h.failure(2, "USAGE", "help", "version", "--all")
	for _, name := range topicOrder {
		topic := nested(nested(h.ok("help", name, "--json"), "topics"), name)
		if len(items(topic, "sections")) == 0 {
			t.Fatal("empty topic", name)
		}
		rc, txt, _ := h.invoke(t.Context(), "", true, "help", name)
		match(t, rc, 0)
		contains(t, txt, str(topic, "title"))
	}
}

func TestEveryHelpExampleParses(t *testing.T) {
	h := newHarness(t)
	for _, name := range sorted(commands) {
		for _, ex := range info(name, true).Examples {
			o, err := parse(ex.Args)
			if err != nil || o.command != name {
				t.Fatalf("invalid example %q (%v)", ex.Command, err)
			}
			for k := range o.flags {
				spec := option(name, k)
				if spec.RequiredForWrite && o.has("dry-run") {
					t.Fatal("write flag in dry-run", ex.Command)
				}
				for _, dep := range spec.Requires {
					if !o.has(dep) {
						t.Fatal("missing dependency", dep, ex.Command)
					}
				}
				for _, conflict := range spec.Conflicts {
					if o.has(conflict) {
						t.Fatal("conflict", conflict, ex.Command)
					}
				}
			}
			for _, k := range commands[name].Flags {
				if option(name, k).RequiredForWrite && ex.Write && !o.has(k) {
					t.Fatal("missing authorization", ex.Command)
				}
			}
			if ex.Write && name != "validate" && !o.has("confirm") {
				t.Fatal("missing write guard", ex.Command)
			}
			if name == "publish" && o.flags["track"] == "production" && ex.Write && !o.has("allow-production") {
				t.Fatal("missing production guard")
			}
			if name == "publish" && o.flags["type"] == "phoneScreenshots" && !o.has("allow-replace") {
				t.Fatal("missing replacement guard")
			}
		}
	}
	for _, topic := range helpTopics {
		for _, section := range topic.Sections {
			for _, line := range section.Lines {
				if strings.HasPrefix(line, "gpcli ") && strings.Contains(line, " --") {
					args := strings.Fields(line)[1:]
					if _, err := parse(args); err != nil {
						t.Fatalf("bad topic example %s (%v)", line, err)
					}
				}
				if !strings.HasPrefix(line, "{") {
					continue
				}
				switch {
				case strings.Contains(line, `"ok":`):
					h.app.In = strings.NewReader(line)
					if _, err := h.app.readJSON("-"); err != nil {
						t.Fatal(err)
					}
				case strings.Contains(line, `"schemaVersion"`):
					h.app.In = strings.NewReader(line)
					if _, err := h.app.loadManifest("-"); err != nil {
						t.Fatal(err)
					}
				default:
					h.run(line, 0, "compose", "--brief", "-")
				}
			}
		}
	}
}
