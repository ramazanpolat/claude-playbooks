package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ramazanpolat/claude-playbooks/internal/account"
	"github.com/ramazanpolat/claude-playbooks/internal/config"
)

// The model rule of account failover (SPEC.md, "Account failover"): a
// session is never moved to an account where its model is not usable, and
// never goes on with another model than its own. Which models an account has
// is what the person said (an account's models, DEFAULTS' machine_models for
// the machine's own login); cpb asks no provider.

// sessionModel is the session's model now: that of its last answer since the
// launch, else the one the launch named, else that of its last answer from
// before. "" when none is known, or it has no model id's shape.
func sessionModel(transcript string, since time.Time, launched string) string {
	model, at := lastAnswer(transcript)
	if launched != "" && !at.After(since) {
		model = launched
	}
	if !validModel.MatchString(model) {
		return ""
	}
	return model
}

// lastAnswer is the model of a transcript's last answer, and when it was
// written (zero when the line does not say). The whole file is read: a
// large record after it leaves no answer in the file's tail. A line Claude
// Code writes itself (model <synthetic>, or an API error) and a subagent's
// are no answers of the session.
func lastAnswer(transcript string) (model string, at time.Time) {
	f, err := os.Open(transcript)
	if err != nil {
		return "", time.Time{}
	}
	defer f.Close()
	// Lines of any length: Claude Code may write a whole request as one.
	for r := bufio.NewReader(f); ; {
		b, rerr := r.ReadBytes('\n')
		var line struct {
			Type       json.RawMessage `json:"type"`
			IsAPIError json.RawMessage `json:"isApiErrorMessage"`
			Sidechain  json.RawMessage `json:"isSidechain"`
			Timestamp  json.RawMessage `json:"timestamp"`
			Message    json.RawMessage `json:"message"`
		}
		if json.Unmarshal(b, &line) == nil && rawString(line.Type) == "assistant" &&
			string(line.IsAPIError) != "true" && string(line.Sidechain) != "true" {
			var msg struct {
				Model json.RawMessage `json:"model"`
			}
			if json.Unmarshal(line.Message, &msg) == nil {
				if m := rawString(msg.Model); m != "" && !strings.HasPrefix(m, "<") {
					model = m
					at, _ = time.Parse(time.RFC3339Nano, rawString(line.Timestamp))
				}
			}
		}
		if rerr != nil {
			return model, at
		}
	}
}

// launchedModel is the --model of a launch's claude arguments, the last one;
// "" for none.
func launchedModel(args []string) string {
	model := ""
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		switch {
		case flag == "--model" && inline:
			model = value
		case flag == "--model" && i+1 < len(args):
			i++
			model = args[i]
		case carriedClaudeFlags[flag] && !inline:
			i++ // its value
		}
	}
	return model
}

// accountModels is the models list of a listed account, nil when it has
// none: the machine's own login has no account to keep it.
func accountModels(name string, machine []string) ([]string, error) {
	if name == account.Machine {
		return machine, nil
	}
	a, err := account.Must(account.Dir(config.ResolvePlaybooksDir()), name)
	if err != nil {
		return nil, err
	}
	return a.Models, nil
}

// modelRefusal says why a session on model may not move to an account by its
// list, "" when it may.
func modelRefusal(name string, machine []string, model string) string {
	list, err := accountModels(name, machine)
	switch {
	case err != nil:
		return name + ": " + firstLine(err.Error())
	case list == nil:
		return name + ": which models it has is not known (" + setModelsStatement(name) + ")"
	case !account.ModelIn(list, model):
		return name + " cannot use it"
	}
	return ""
}

// setModelsStatement is the statement that says which models an account has.
func setModelsStatement(name string) string {
	if name == account.Machine {
		return "ALTER DEFAULTS SET machine_models = ['<model>', ...]"
	}
	return "ALTER ACCOUNT " + name + " SET models = ['<model>', ...]"
}

// modelsNotKnown is the accounts of names that have no models list. One that
// cannot be read is not among them: a launch on it says so itself.
func modelsNotKnown(names, machine []string) []string {
	out := []string{}
	for _, n := range names {
		if list, err := accountModels(n, machine); err == nil && list == nil {
			out = append(out, n)
		}
	}
	return out
}

// modelsNotKnownLine says that no session moves to the accounts with no
// list, and what gives them one; "" when there are none.
func modelsNotKnownLine(names []string) string {
	if len(names) == 0 {
		return ""
	}
	how := make([]string, len(names))
	for i, n := range names {
		how[i] = setModelsStatement(n)
	}
	return fmt.Sprintf("no session moves to %s while its models are not known: %s", strings.Join(names, " or "), strings.Join(how, "; "))
}
