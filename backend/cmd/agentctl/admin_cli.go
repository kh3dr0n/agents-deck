package main

// The CLI side of the management API (/admin/v1): everything Settings does
// can be done from a terminal too.
//
//	agentctl system [--json]
//	agentctl settings [<key> <value>]
//	agentctl devices rename <id> <name>
//	agentctl diagnostics
//	agentctl cpu [--top] | cpu limit <n> [--for 3h] | cpu limit schedule | cpu schedule

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/brushknight/agents-deck/backend/internal/admin"
	"github.com/brushknight/agents-deck/backend/internal/cpuguard"
	"github.com/brushknight/agents-deck/backend/internal/proc"
)

// errOld: the service runs but has no management API (an older version).
var errOld = errors.New("the running service is too old for this: update it (agentctl install restarts it with this agentctl)")

// adminCall is call() for /admin/v1, with a clearer word for a 404 from an
// older service.
func adminCall(method, path string, in, out any) error {
	err := call(method, path, in, out)
	if err != nil && err.Error() == "" { // a 404 without our JSON error: no /admin/v1 there
		return errOld
	}
	return err
}

func systemCmd(args []string) error {
	fs := flag.NewFlagSet("system", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print it as JSON")
	_ = fs.Parse(args)
	var s admin.System
	if err := adminCall("GET", "/admin/v1/system", nil, &s); err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(s, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("agents deck %s, %s, installed as %s, running since %s\n", s.Version, s.Platform, s.Install, s.Started.Local().Format("2 Jan 15:04"))
	fmt.Printf("devices:  %d seen lately of %d paired\n", s.Devices.Online, s.Devices.Total)
	if c := s.CPU; c != nil {
		line := fmt.Sprintf("%.0f%%, calm (limit %d%%)", c.Percent, c.Limit)
		switch {
		case !c.Available:
			line = "not measured: " + c.Why
		case c.Busy:
			line = fmt.Sprintf("%.0f%%, busy since %s (limit %d%%)", c.Percent, c.Since.Local().Format("15:04"), c.Limit)
			if c.Held > 0 {
				line += fmt.Sprintf(", %d queued prompt(s) held", c.Held)
			}
			if len(c.Slowed) > 0 {
				line += fmt.Sprintf(", %d agent(s) slowed", len(c.Slowed))
			}
		}
		fmt.Printf("cpu:      %s\n", line)
	}
	return nil
}

// settingsCmd shows every setting, or changes one.
func settingsCmd(args []string) error {
	const usage = "usage: agentctl settings [start-at-login on|off | notifications off|attention|finished | sound on|off |\n" +
		"                         restore ask|auto | sessions pick|auto | network on|off]"
	if len(args) == 0 {
		var s admin.Settings
		if err := adminCall("GET", "/admin/v1/settings", nil, &s); err != nil {
			return err
		}
		login := "not available here"
		if s.StartAtLogin != nil {
			login = onOff(*s.StartAtLogin)
			if s.LoginNote != "" {
				login += " (" + s.LoginNote + ")"
			}
		}
		net := onOff(s.Network)
		if s.Network != s.NetworkRunning {
			net += " (applies when the service restarts)"
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintf(tw, "start-at-login\t%s\n", login)
		fmt.Fprintf(tw, "notifications\t%s\n", s.Notifications)
		fmt.Fprintf(tw, "sound\t%s\n", onOff(s.Sound))
		fmt.Fprintf(tw, "restore\t%s\n", s.Restore)
		fmt.Fprintf(tw, "sessions\t%s\n", s.Sessions)
		fmt.Fprintf(tw, "network\t%s\n", net)
		if g := s.CPUGuard; g.On {
			fmt.Fprintf(tw, "cpu guard\tover %d%% for %s, hold queued prompts %s, slow the heaviest agent %s\t(Settings, Agents)\n", g.Limit, g.For, onOff(g.Hold), onOff(g.Slow))
		} else {
			fmt.Fprintf(tw, "cpu guard\toff\t(Settings, Agents)\n")
		}
		return tw.Flush()
	}
	if len(args) != 2 {
		return errors.New(usage)
	}
	on := map[string]bool{"on": true, "yes": true, "true": true, "off": false, "no": false, "false": false}
	body := map[string]any{}
	switch args[0] {
	case "start-at-login", "network", "sound":
		v, ok := on[args[1]]
		if !ok {
			return errors.New(usage)
		}
		body[map[string]string{"start-at-login": "startAtLogin", "network": "network", "sound": "sound"}[args[0]]] = v
	case "notifications", "restore", "sessions":
		body[args[0]] = args[1]
	default:
		return errors.New(usage)
	}
	var res struct {
		Message       string
		RestartNeeded bool
	}
	if err := adminCall("PATCH", "/admin/v1/settings", body, &res); err != nil {
		return err
	}
	fmt.Printf("%s = %s\n", args[0], args[1])
	if res.Message != "" {
		fmt.Println(res.Message)
	}
	if res.RestartNeeded {
		fmt.Println("it applies when the service restarts (agentctl install restarts it)")
	}
	return nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// portRef turns a port's path or id into its id.
func followJob(job admin.Job) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	last := ""
	tty := isTerminal()
	for {
		line := job.Message
		if job.Total > 0 && (job.Stage == "write" || job.Stage == "verify") {
			line = fmt.Sprintf("%-28s %3d%%  %.1f / %.1f MB", job.Message, job.Percent, float64(job.Done)/(1<<20), float64(job.Total)/(1<<20))
		}
		if line != last {
			if tty {
				fmt.Printf("\r\033[K%s", line)
			} else {
				fmt.Println(line)
			}
			last = line
		}
		if job.State != admin.JobRunning {
			break
		}
		select {
		case <-ctx.Done():
			_ = call("POST", "/admin/v1/jobs/"+job.ID+"/cancel", nil, nil)
			stop()
			ctx = context.Background()
		case <-time.After(300 * time.Millisecond):
		}
		if err := call("GET", "/admin/v1/jobs/"+job.ID, nil, &job); err != nil {
			if tty {
				fmt.Println()
			}
			return err
		}
	}
	if tty {
		fmt.Println()
	}
	switch job.State {
	case admin.JobDone:
		for _, s := range job.Steps {
			fmt.Println("  " + s)
		}
		return nil
	case admin.JobCancelled:
		return errors.New("stopped")
	}
	if job.BootHelp {
		return fmt.Errorf("%s\n(hold BOOT, press and release RST, let go of BOOT, then run it again)", job.Error)
	}
	return errors.New(job.Error)
}

func isTerminal() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// devicesAdminCmd: agentctl devices rename <id> <name> | update <id> [--version v].
func devicesAdminCmd(args []string) error {
	switch {
	case args[0] == "rename" && len(args) >= 3:
		name := strings.Join(args[2:], " ")
		if err := adminCall("POST", "/admin/v1/devices/"+url.PathEscape(args[1])+"/rename", map[string]string{"name": name}, nil); err != nil {
			return err
		}
		fmt.Printf("%s is now called %q (its id stays %s)\n", args[1], name, args[1])
		return nil
	}
	return errors.New("usage: agentctl devices rename <name> <new name>")
}

func diagnosticsCmd(args []string) error {
	var d admin.Diagnostics
	if err := adminCall("GET", "/admin/v1/diagnostics", nil, &d); err != nil {
		return err
	}
	fmt.Print(d.Report)
	return nil
}

// cpuCmd: agentctl cpu [--top] [--json], how much CPU the service and its
// helpers use (the budget: under 2% of one core, idle), how busy the whole
// machine is, and with --top who uses it.
func cpuCmd(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "limit":
			return cpuLimitCmd(args[1:])
		case "schedule":
			return cpuScheduleCmd(args[1:])
		}
	}
	fs := flag.NewFlagSet("cpu", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print it as JSON")
	withTop := fs.Bool("top", false, "also list the biggest users of the machine's CPU (runs ps once)")
	_ = fs.Parse(args)
	path := "/admin/v1/cpu"
	if *withTop {
		path += "?top=15"
	}
	var r proc.CPUReport
	if err := adminCall("GET", path, nil, &r); err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("budget: %.0f%% of one core, idle\n", r.Budget)
	for _, s := range []struct {
		name string
		span *proc.CPUSpan
	}{{"last minute", r.Last1}, {"last 10 min", r.Last10}, {"last hour", r.Last60}, {"since start", r.Since}} {
		if s.span == nil {
			continue
		}
		fmt.Printf("%-12s %5.1f%%  (service %.1f%%, helpers %.1f%%)\n", s.name, s.span.Percent, s.span.Service, s.span.Children)
	}
	top := r.Last10
	if top == nil {
		top = r.Since
	}
	if top != nil && len(top.Helpers) > 0 {
		fmt.Printf("\nhelpers over the %.0f min:\n", top.Minutes)
		for _, h := range top.Helpers {
			fmt.Printf("  %-14s %5.1f%%  %d runs\n", h.Program, h.Percent, h.Runs)
		}
	}
	if m := r.Machine; m != nil {
		fmt.Println()
		var s admin.System
		if err := adminCall("GET", "/admin/v1/system", nil, &s); err == nil && s.CPU != nil {
			fmt.Printf("limit:   %s\n", limitLine(s.CPU))
		}
		if !m.Available {
			fmt.Printf("machine: not measured (%s)\n", m.Why)
		} else {
			line := fmt.Sprintf("machine: %.0f%% busy now (100%% = all %d cores)", m.Now, m.Cores)
			for _, a := range []struct {
				name string
				avg  *float64
			}{{"1 min", m.Last1}, {"2 min", m.Last2}, {"10 min", m.Last10}} {
				if a.avg != nil {
					line += fmt.Sprintf(", %s %.0f%%", a.name, *a.avg)
				}
			}
			fmt.Println(line)
		}
	}
	if t := r.Top; t != nil {
		fmt.Println()
		if !t.Available {
			fmt.Printf("biggest users: not available (%s)\n", t.Why)
			return nil
		}
		fmt.Println("biggest users, in % of the whole machine:")
		for _, u := range t.Users {
			fmt.Printf("  %5.1f%%  %-8s %s (%d processes)\n", u.Percent, u.Kind, clip(oneLine(u.Name), 40), u.Processes)
			if len(u.Commands) > 0 {
				var cmds []string
				for _, c := range u.Commands {
					cmds = append(cmds, fmt.Sprintf("%s %.0f%%", clip(oneLine(c.Name), 24), c.Percent))
				}
				fmt.Printf("  %6s  %-8s %s\n", "", "", strings.Join(cmds, ", "))
			}
		}
	}
	return nil
}

// limitLine is the CPU guard's limit now and where it comes from: "60% from
// the schedule (Mon 09:00-18:00), until 18:00, then 80%".
func limitLine(c *cpuguard.State) string {
	line := fmt.Sprintf("%d%%", c.Limit)
	switch c.LimitFrom {
	case cpuguard.FromSchedule:
		line += fmt.Sprintf(" from the schedule (%s)", c.Block)
	case cpuguard.FromOverride:
		line += " picked by hand"
		if c.By != "" {
			line += " in " + c.By
		}
		if c.SetAt != nil {
			line += " at " + when(*c.SetAt)
		}
	default:
		if c.Scheduled {
			line += ", your limit outside the schedule"
		}
	}
	if c.Until != nil {
		line += fmt.Sprintf(", until %s, then %d%%", when(*c.Until), c.Next)
	}
	if c.LimitFrom == cpuguard.FromOverride {
		line += " (agentctl cpu limit schedule: back to the schedule)"
	}
	return line
}

// when is a time soon in words: "18:00" today, else "Tue 09:00".
func when(t time.Time) string {
	t = t.Local()
	if y, m, d := t.Date(); y == time.Now().Year() && m == time.Now().Month() && d == time.Now().Day() {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// cpuLimitCmd: agentctl cpu limit <60..95> [--for 3h] picks the CPU guard's
// limit by hand: with the schedule on, until its next change (or for the
// time given); with it off, as the plain limit (or for the time given).
// agentctl cpu limit schedule goes back to the schedule.
func cpuLimitCmd(args []string) error {
	const usage = "usage: agentctl cpu limit <60 to 95, in fives> [--for 3h] | agentctl cpu limit schedule"
	if len(args) == 0 {
		return errors.New(usage)
	}
	var body map[string]any
	if args[0] == "schedule" {
		if len(args) != 1 {
			return errors.New(usage)
		}
		body = map[string]any{"override": nil}
	} else {
		n, err := strconv.Atoi(strings.TrimSuffix(args[0], "%"))
		if err != nil {
			return errors.New(usage)
		}
		if err := cpuguard.CheckLimit(n); err != nil {
			return fmt.Errorf("the limit %v", err)
		}
		fs := flag.NewFlagSet("cpu limit", flag.ExitOnError)
		dur := fs.Duration("for", 0, "how long, such as 90m or 3h (at most a week); without it, until the schedule's next change")
		_ = fs.Parse(args[1:])
		if fs.NArg() > 0 {
			return errors.New(usage)
		}
		o := map[string]any{"limit": n, "by": "agentctl"}
		if *dur > 0 {
			if *dur > cpuguard.MaxOverride {
				return errors.New("--for: at most a week (168h)")
			}
			o["until"] = time.Now().Add(*dur).Truncate(time.Minute).Format(time.RFC3339)
		}
		body = map[string]any{"override": o}
	}
	if err := adminCall("PATCH", "/admin/v1/settings", map[string]any{"cpuGuard": body}, nil); err != nil {
		return err
	}
	var s admin.System
	if err := adminCall("GET", "/admin/v1/system", nil, &s); err != nil {
		return err
	}
	if s.CPU == nil {
		fmt.Println("limit set; the CPU guard is off (Settings, Agents, When the Mac is busy)")
		return nil
	}
	fmt.Printf("limit: %s\n", limitLine(s.CPU))
	return nil
}

// cpuScheduleCmd: agentctl cpu schedule prints the week's schedule.
func cpuScheduleCmd(args []string) error {
	if len(args) > 0 {
		return errors.New("usage: agentctl cpu schedule (change it in Settings, Agents, When the Mac is busy)")
	}
	var set admin.Settings
	if err := adminCall("GET", "/admin/v1/settings", nil, &set); err != nil {
		return err
	}
	fmt.Print(scheduleText(set.CPUGuard))
	var s admin.System
	if err := adminCall("GET", "/admin/v1/system", nil, &s); err == nil && s.CPU != nil {
		fmt.Printf("\nnow: %s\n", limitLine(s.CPU))
	}
	return nil
}

// scheduleText is the schedule, a block a line, in the order of the week.
func scheduleText(g cpuguard.Setting) string {
	var b strings.Builder
	switch {
	case !g.On:
		b.WriteString("the CPU guard is off\n")
	case !g.Schedule.On:
		fmt.Fprintf(&b, "no schedule: the limit is %d%% all week\n", g.Limit)
	default:
		b.WriteString("schedule (every week, on this computer's clock):\n")
	}
	blocks := slices.Clone(g.Schedule.Blocks)
	sort.SliceStable(blocks, func(i, j int) bool { return blocks[i].Start() < blocks[j].Start() })
	tw := tabwriter.NewWriter(&b, 0, 2, 2, ' ', 0)
	for _, bl := range blocks {
		fmt.Fprintf(tw, "  %s\t%s-%s\t%d%%\n", bl.DaysLabel(), bl.From, bl.To, bl.Limit)
	}
	if g.Schedule.On {
		fmt.Fprintf(tw, "  the rest of the week\t\t%d%%\n", g.Limit)
	} else if len(blocks) > 0 {
		fmt.Fprintf(tw, "  (kept, not followed: Follow a schedule is off)\n")
	}
	_ = tw.Flush()
	return b.String()
}

