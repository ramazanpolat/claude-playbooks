package cmd

import (
	"path/filepath"
	"regexp"
	"testing"
)

// A dry run judges failover, label_vars, model_picker_defaults and the
// sandbox by what earlier statements of the file would leave, so it
// reports what the run then does.
func TestDryRunSeesPlannedProperties(t *testing.T) {
	counts := regexp.MustCompile(`[0-9]+ created, [0-9]+ changed, [0-9]+ unchanged`)
	for name, tc := range map[string]struct{ file, want string }{
		"failover set at creation": {
			"CREATE PLAYBOOK n SET launcher = '', failover = 'on';\nALTER PLAYBOOK n SET failover = 'on';\n",
			"1 created, 0 changed, 1 unchanged"},
		"both, created twice": {
			"CREATE OR ALTER PLAYBOOK n SET launcher = '', failover = 'on', label_vars = ['A_B'];\nCREATE OR ALTER PLAYBOOK n SET launcher = '', failover = 'on', label_vars = ['A_B'];\n",
			"1 created, 0 changed, 1 unchanged"},
		"label_vars set, then IF UNSET": {
			"ALTER PLAYBOOK p SET label_vars = ['A_B'];\nALTER PLAYBOOK p SET IF UNSET label_vars = ['C_D'];\n",
			"0 created, 1 changed, 1 unchanged"},
		"label_vars set at creation, then IF UNSET": {
			"CREATE PLAYBOOK n SET launcher = '', label_vars = ['A_B'];\nALTER PLAYBOOK n SET IF UNSET label_vars = ['C_D'];\n",
			"1 created, 0 changed, 1 unchanged"},
		"label_vars reset, then IF UNSET": {
			"ALTER PLAYBOOK has RESET label_vars;\nALTER PLAYBOOK has SET IF UNSET label_vars = ['C_D'];\n",
			"0 created, 2 changed, 0 unchanged"},
		"set, then renamed": {
			"ALTER PLAYBOOK p SET failover = 'on';\nALTER PLAYBOOK p RENAME TO q;\nALTER PLAYBOOK q SET failover = 'on';\n",
			"0 created, 2 changed, 1 unchanged"},
		"on disk, then renamed": {
			"ALTER PLAYBOOK has RENAME TO q;\nALTER PLAYBOOK q SET failover = 'on', label_vars = ['A_B'];\n",
			"0 created, 1 changed, 1 unchanged"},
		"model_picker_defaults, dropped and created between": {
			"ALTER PLAYBOOK p SET model_picker_defaults = 'excluded';\nDROP PLAYBOOK p;\nCREATE PLAYBOOK p SET launcher = '';\nALTER PLAYBOOK p SET model_picker_defaults = 'excluded';\n",
			"1 created, 2 changed, 0 unchanged"},
		"model_picker_defaults, renamed between": {
			"ALTER PLAYBOOK p SET model_picker_defaults = 'excluded';\nALTER PLAYBOOK p RENAME TO q;\nALTER PLAYBOOK q SET model_picker_defaults = 'excluded';\n",
			"0 created, 2 changed, 1 unchanged"},
		"model_picker_defaults and sandbox on disk, then renamed": {
			"ALTER PLAYBOOK has RENAME TO q;\nALTER PLAYBOOK q SET model_picker_defaults = 'excluded', sandbox.host = 'me@box';\n",
			"0 created, 1 changed, 1 unchanged"},
		"model_picker_defaults on disk, dropped and created": {
			"DROP PLAYBOOK has;\nCREATE PLAYBOOK has SET launcher = '';\nALTER PLAYBOOK has SET model_picker_defaults = 'excluded';\n",
			"1 created, 1 changed, 0 unchanged"},
		"dropped, then created again": {
			"DROP PLAYBOOK has;\nCREATE PLAYBOOK has SET launcher = '';\nALTER PLAYBOOK has SET IF UNSET label_vars = ['C_D'];\nALTER PLAYBOOK has SET failover = 'on';\n",
			"1 created, 2 changed, 0 unchanged"},
	} {
		t.Run(name, func(t *testing.T) {
			sandboxDefaultRoot(t)
			t.Setenv("CPB_LAUNCHER_RECEIPT", filepath.Join(t.TempDir(), "launchers"))
			mustStmt(t, "CREATE PLAYBOOK p SET launcher = ''")
			mustStmt(t, "CREATE PLAYBOOK has SET launcher = ''")
			if _, err := quotedStmt(t, "ALTER PLAYBOOK has SET failover = 'on', label_vars = ['A_B'], model_picker_defaults = 'excluded', sandbox.host = 'me@box'"); err != nil {
				t.Fatal(err)
			}
			f := writePlaybookFile(t, tc.file)
			for _, args := range [][]string{{"--dry-run", "--yes"}, {"--yes"}} {
				if out, err := apply(t, f, args...); err != nil || counts.FindString(out) != tc.want {
					t.Errorf("APPLY %v: %v, want %s:\n%s", args, err, tc.want, out)
				}
			}
		})
	}
}
