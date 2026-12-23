package tui

import "testing"

func TestGoldenScreens(t *testing.T) {
	menuThen := func(label string, keys ...string) func(*harness) {
		return func(hs *harness) { hs.on(kPlaybook, "alpha").choose(label); hs.keys(keys...) }
	}
	keys := func(ks ...string) func(*harness) { return func(hs *harness) { hs.keys(ks...) } }
	screens := []struct {
		name string
		do   func(*harness)
	}{
		{"sessions", keys()},
		{"sessions-by-folder", keys("g", "g", "g")},
		{"playbooks", keys("2")},
		{"accounts", keys("3", "down")},
		{"envs", keys("4", "down")},
		{"defaults", keys("5")},
		{"page-playbook", func(hs *harness) { hs.on(kPlaybook, "router").keys("o") }},
		{"page-account", func(hs *harness) { hs.on(kAccount, "work").keys("o") }},
		{"showcreate", func(hs *harness) { hs.on(kPlaybook, "router").keys("c") }},
		{"finder", keys("f")},
		{"finder-typed", func(hs *harness) { hs.keys("f"); hs.typed("alpha acc") }},
		{"help", keys("?")},
		{"menu", func(hs *harness) { hs.on(kPlaybook, "alpha").keys("enter") }},
		{"edit-accounts", menuThen("Accounts", "down", "down")},
		{"edit-model", menuThen("Model")},
		{"edit-settings", menuThen("Settings", "down")},
		{"edit-variable", func(hs *harness) { hs.on(kEnv, "proxy").choose("Variables"); hs.keys("enter") }},
		{"new-account", keys("3", "n")},
		{"plan", menuThen("Accounts", "down", "space", "enter")},
		{"plan-drop", func(hs *harness) {
			hs.r.plan = planOf("DROP", "PLAYBOOK", "{\"kind\":\"playbook\",\"name\":\"alpha\"}", "dropped",
				"{\"type\":\"delete\",\"what\":\"playbook\",\"path\":\"/home/me/.claude-playbooks/alpha\",\"bytes\":48211233}", "")
			hs.on(kPlaybook, "alpha").choose("Drop it")
		}},
		{"plan-refused", func(hs *harness) {
			hs.r.plan = planOf("DROP", "ENV", "{\"kind\":\"env\",\"name\":\"proxy\"}", "refused", "", "env set \"proxy\" is used by router")
			hs.on(kEnv, "proxy").choose("Drop it")
		}},
		{"log", func(hs *harness) { hs.keys("y"); hs.keys("6") }},
	}
	for _, size := range []struct {
		name string
		w, h int
	}{{"80x24", 80, 24}, {"120x40", 120, 40}} {
		for _, s := range screens {
			hs := newHarness(t, size.w, size.h)
			s.do(hs)
			hs.fits(s.name)
			golden(t, s.name+"-"+size.name, hs.view())
		}
	}
}
