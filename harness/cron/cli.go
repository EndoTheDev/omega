package cron

// cli.go: the crons subcommand. The capsule registers the name at mount
// (RegisterSubcommand: the module owns its argv), exactly like kanban
// and curator. The CLI adds no second writer: an `omega crons add` and a webui editor
// save land byte-identically in crons.yaml. Agent-home ownership: SaveJob/DeleteJob
// already refuse a wake job by name (that file belongs to another home); the CLI only
// surfaces the refusal - it never crosses homes.

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/EndoTheDev/omega/agent"
)

// cronsDoc is the command's whole description: the one line the global help shows, the
// usage, ONE example and the verbs. The help renders from it and the registry carries the
// same record, so a per-agent feature switch has one place to read.
var cronsDoc = agent.CommandDoc{
	Name:    "crons",
	Summary: "cron jobs: list, add, edit, delete (see: omega crons --help)",
	Usage: []string{
		"omega crons [list]",
		"omega crons add <name> [flags]",
		"omega crons edit <name> [flags]",
		"omega crons delete <name>",
	},
	Example: `omega crons add daily --schedule "0 9 * * *" --prompt "summarize the inbox"`,
	Verbs: []agent.VerbDoc{
		{Name: "list", Summary: "job table: name, cadence, agent, last fire, next fire", Usage: "omega crons list", Example: "omega crons list"},
		{Name: "add", Summary: "create a job", Usage: "omega crons add <name> [flags]", Example: `omega crons add daily --schedule "0 9 * * *" --prompt "summarize the inbox"`},
		{Name: "edit", Summary: "change the named job (only the flags you pass)", Usage: "omega crons edit <name> [flags]", Example: "omega crons edit daily --enabled=false"},
		{Name: "delete", Summary: "remove a job", Usage: "omega crons delete <name>", Example: "omega crons delete daily"},
	},
	Notes: []string{
		"Job flags (add/edit):",
		"  --schedule <expr>    5-field cron expression (minute hour dom month dow), kind cron",
		"  --kind <cron|interval>",
		"  --minutes <n>        interval jobs: fire every n minutes",
		"  --prompt <text>      the user message a fire sends (required)",
		"  --deliver <target>   new-session | continuous-agent | append-to-file (default new-session)",
		"  --file <path>        append-to-file target, relative to the omega home",
		"  --agent <name>       agent the fire runs as (default: the default agent)",
		"  --model <name>       per-job model override (default: the session model)",
		"  --skills <a,b>       skill names pinned into the fire prompt",
		"  --same-session       the fire writes to one chat for every fire (new-session deliver)",
		"  --max-turns <n>       per-job turn cap, 1 or more (default: the agent's own cap)",
		"  --enabled[=false]    whether the scheduler fires the job (add default: true)",
		"",
		"Writes land in the main home's crons.yaml at the yaml.Node level (comments",
		"and style survive); an agent home's wake job is owned by that home's own",
		"config/crons.yaml and is refused here.",
	},
}

// cronsHelp is the module's own help: `omega crons --help` prints it.
var cronsHelp = cronsDoc.HelpText()

// cronsSubcommand is the registration: one record, one handler.
func cronsSubcommand(p *Plugin) agent.Subcommand {
	return agent.Subcommand{CommandDoc: cronsDoc, Handler: cmdCrons(p)}
}

func cmdCrons(p *Plugin) func([]string) error {
	return func(argv []string) error {
		args, jsonMode := agent.SplitJSONFlag(argv)
		if len(args) == 0 {
			return cronsList(p, os.Stdout, jsonMode)
		}
		sub, rest := args[0], args[1:]
		if agent.IsHelpToken(sub) {
			fmt.Print(cronsHelp)
			return nil
		}
		if v, ok := cronsDoc.FindVerb(sub); ok && len(rest) > 0 && agent.IsHelpToken(rest[0]) {
			fmt.Print(cronsDoc.VerbHelpText(v))
			return nil
		}
		switch sub {
		case "list":
			if len(rest) != 0 {
				return fmt.Errorf("crons list: unexpected argument %q (list takes none, omega crons --help lists them)", rest[0])
			}
			return cronsList(p, os.Stdout, jsonMode)
		case "add":
			return cronsAdd(p, rest, jsonMode)
		case "edit":
			return cronsEdit(p, rest, jsonMode)
		case "delete":
			return cronsDelete(p, rest, jsonMode)
		default:
			fmt.Fprint(os.Stderr, cronsHelp)
			return fmt.Errorf("unknown crons subcommand %q", sub)
		}
	}
}

func (p *Plugin) cliRunner() (*Runner, error) {
	if p.runner == nil {
		return nil, fmt.Errorf("crons: no cron runner mounted")
	}
	return p.runner, nil
}

// cronsListResult is the `--json` answer of `omega crons list`.
type cronsListResult struct {
	Jobs []JobInfo `json:"jobs"`
}

func cronsList(p *Plugin, w io.Writer, jsonMode bool) error {
	r, err := p.cliRunner()
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(w, "crons list", nil, err)
		}
		return err
	}
	jobs := r.Jobs()
	if jsonMode {
		if jobs == nil {
			jobs = []JobInfo{}
		}
		return agent.AnswerJSON(w, "crons list", cronsListResult{Jobs: jobs}, nil)
	}
	if len(jobs) == 0 {
		fmt.Fprintln(w, "[cron] no cron jobs configured")
		return nil
	}
	fmt.Fprint(w, renderCronTable(jobs))
	return nil
}

type cronsFlags struct {
	kind     string
	schedule string
	minutes  int
	prompt   string
	deliver  string
	file     string
	agent    string
	model    string
	skills   string
	enabled  bool
	// SameSession and MaxTurns ride the same job the panel's editor edits: a job can keep
	// one chat across its fires, and cap its turns below the agent's own cap.
	SameSession bool
	MaxTurns    int
}

// parseCronsArgs parses the job flags and returns the positional args
// (the job name). Unknown flags and bad values error - the operator
// gets the flag name, never a silent default.
func parseCronsArgs(args []string) (*cronsFlags, []string, *flag.FlagSet, error) {
	f := &cronsFlags{enabled: true}
	fs := flag.NewFlagSet("crons", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&f.kind, "kind", "", "cron | interval")
	fs.StringVar(&f.schedule, "schedule", "", "5-field cron expression")
	fs.IntVar(&f.minutes, "minutes", 0, "interval minutes")
	fs.StringVar(&f.prompt, "prompt", "", "the user message a fire sends")
	fs.StringVar(&f.deliver, "deliver", "", "new-session | continuous-agent | append-to-file")
	fs.StringVar(&f.file, "file", "", "append-to-file target, home-relative")
	fs.StringVar(&f.agent, "agent", "", "agent the fire runs as")
	fs.StringVar(&f.model, "model", "", "per-job model override")
	fs.StringVar(&f.skills, "skills", "", "comma-separated skill names")
	fs.BoolVar(&f.enabled, "enabled", true, "whether the scheduler fires the job")
	fs.BoolVar(&f.SameSession, "same-session", false, "the fire writes to one chat for every fire (new-session deliver)")
	fs.IntVar(&f.MaxTurns, "max-turns", 0, "per-job turn cap, 1 or more (default: the agent's own cap)")
	err := fs.Parse(args)
	if err != nil {
		return nil, nil, nil, err
	}
	return f, fs.Args(), fs, nil
}

// jobName peels the one positional a job verb needs. The name comes FIRST (`crons add
// <name> [flags]`): the Go flag package stops parsing at the first non-flag argument,
// so a trailing name would silently swallow every flag after it. Leftover positionals
// are a usage error, never a guess.
func jobName(verb string, args []string) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, fmt.Errorf("usage: omega crons %s <name> [flags] (omega crons --help lists them)", verb)
	}
	if strings.HasPrefix(args[0], "-") {
		return "", nil, fmt.Errorf("usage: omega crons %s <name> [flags] - the job name comes first", verb)
	}
	return args[0], args[1:], nil
}

// splitSkills turns the --skills value into names. Empty stays nil (the
// job hunts its own procedures).
func splitSkills(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// cronsSavedResult is the `--json` answer of an add or an edit: the landed row and the
// job count the writer answered.
type cronsSavedResult struct {
	Job  *JobInfo `json:"job,omitempty"`
	Name string   `json:"name"`
	Jobs int      `json:"jobs"`
}

// cronsDeletedResult is the `--json` answer of a delete.
type cronsDeletedResult struct {
	Deleted string `json:"deleted"`
	Jobs    int    `json:"jobs"`
}

func cronsAdd(p *Plugin, args []string, jsonMode bool) error {
	r, err := p.cliRunner()
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "crons add", nil, err)
		}
		return err
	}
	name, flagArgs, err := jobName("add", args)
	if err != nil {
		return err
	}
	f, pos, _, err := parseCronsArgs(flagArgs)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("crons add: unexpected argument %q (only the name is positional)", pos[0])
	}
	if strings.TrimSpace(f.prompt) == "" {
		return fmt.Errorf("crons add %s: --prompt is required (the message a fire sends)", name)
	}
	enabled := f.enabled
	job := Job{
		Name:        name,
		Kind:        f.kind,
		Schedule:    f.schedule,
		Minutes:     f.minutes,
		Prompt:      f.prompt,
		Deliver:     f.deliver,
		File:        f.file,
		Agent:       f.agent,
		Model:       f.model,
		Skills:      splitSkills(f.skills),
		SameSession: f.SameSession,
		MaxTurns:    f.MaxTurns,
		Enabled:     &enabled,
	}
	jobs, err := r.SaveJob(job)
	if err != nil {
		err = fmt.Errorf("crons add %s: %w", name, err)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "crons add", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "crons add", savedCronResult(jobs, name), nil)
	}
	printCronsSaved(jobs, name)
	return nil
}

// cronsEdit changes the named job. The current definition is the base -
// only flags the operator actually passed are applied, so `omega crons
// edit daily --enabled=false` never rewrites the prompt or the schedule.
func cronsEdit(p *Plugin, args []string, jsonMode bool) error {
	r, err := p.cliRunner()
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "crons edit", nil, err)
		}
		return err
	}
	name, flagArgs, err := jobName("edit", args)
	if err != nil {
		return err
	}
	f, pos, fs, err := parseCronsArgs(flagArgs)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("crons edit: unexpected argument %q (only the name is positional)", pos[0])
	}
	var existing *Job
	for _, j := range r.jobsSnapshot() {
		if j.Name == name {
			job := j
			existing = &job
			break
		}
	}
	if existing == nil {
		return fmt.Errorf("crons edit: no job %q in the loaded cron set", name)
	}
	if existing.IsAgent() {
		return fmt.Errorf("crons edit: job %q belongs to agent home %s; edit %s/config/crons.yaml",
			name, existing.Agent, agent.AgentDir(r.home, existing.Agent))
	}
	job := *existing
	changed := false
	fs.Visit(func(fl *flag.Flag) {
		changed = true
		switch fl.Name {
		case "kind":
			job.Kind = f.kind
		case "schedule":
			job.Schedule = f.schedule
		case "minutes":
			job.Minutes = f.minutes
		case "prompt":
			job.Prompt = f.prompt
		case "deliver":
			job.Deliver = f.deliver
		case "file":
			job.File = f.file
		case "agent":
			job.Agent = f.agent
		case "model":
			job.Model = f.model
		case "skills":
			job.Skills = splitSkills(f.skills)
		case "enabled":
			enabled := f.enabled
			job.Enabled = &enabled
		}
	})
	if !changed {
		return fmt.Errorf("crons edit %s: nothing to change - pass at least one job flag (--help lists them)", name)
	}
	jobs, err := r.SaveJob(job)
	if err != nil {
		err = fmt.Errorf("crons edit %s: %w", name, err)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "crons edit", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "crons edit", savedCronResult(jobs, name), nil)
	}
	printCronsSaved(jobs, name)
	return nil
}

func cronsDelete(p *Plugin, args []string, jsonMode bool) error {
	r, err := p.cliRunner()
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "crons delete", nil, err)
		}
		return err
	}
	name, rest, err := jobName("delete", args)
	if err != nil {
		return err
	}
	if len(rest) != 0 {
		return fmt.Errorf("crons delete: unexpected argument %q (only the name is positional)", rest[0])
	}
	jobs, err := r.DeleteJob(name)
	if err != nil {
		err = fmt.Errorf("crons delete %s: %w", name, err)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "crons delete", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "crons delete", cronsDeletedResult{Deleted: name, Jobs: len(jobs)}, nil)
	}
	fmt.Printf("deleted job %q; %d job(s) remain\n", name, len(jobs))
	return nil
}

// savedCronResult is the add/edit answer: the landed row plus the job count.
func savedCronResult(jobs []JobInfo, name string) cronsSavedResult {
	res := cronsSavedResult{Name: name, Jobs: len(jobs)}
	for _, j := range jobs {
		if j.Name == name {
			row := j
			res.Job = &row
			break
		}
	}
	return res
}

// printCronsSaved reports the landed row (the same truth the HTTP route answers).
func printCronsSaved(jobs []JobInfo, name string) {
	for _, j := range jobs {
		if j.Name != name {
			continue
		}
		fmt.Printf("saved job %q: %s, deliver=%s, enabled=%v\n", j.Name, cadenceText(j), j.Deliver, j.Enabled)
		if j.Next != "" {
			fmt.Printf("next fire: %s\n", j.Next)
		}
		return
	}
	fmt.Printf("saved job %q\n", name)
}
