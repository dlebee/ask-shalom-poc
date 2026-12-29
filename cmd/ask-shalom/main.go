// Command ask-shalom is the Ask Shalom client: target refs, agents, a terminal chat with Shalom, and
// the MCP server.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/dlebee/ask-shalom-poc/config"
	askmcp "github.com/dlebee/ask-shalom-poc/mcp"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/memory"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
	"github.com/dlebee/ask-shalom-poc/shalom/ollama"
	"github.com/dlebee/ask-shalom-poc/shalom/router"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
	"github.com/dlebee/ask-shalom-poc/target"
)

const version = "0.0.1-poc"

const usage = `ask-shalom: talk to coding agents on your targets.

  ask-shalom targets add NAME --platform P [--config FILE] [--context CTX]
  ask-shalom targets list | install NAME | remove NAME
  ask-shalom agents list [--target T]
  ask-shalom agents sessions AGENT | wait AGENT
  ask-shalom agents create NAME --program claude|grok [--namespace NS] [--model M] [--role TEXT] [--target T] [--repo URL] [--cpu N] [--memory 8Gi] [--disk 50Gi] [--auto-approve]
  ask-shalom agents resize AGENT [--cpu N] [--memory 8Gi] [--disk 50Gi] [--interrupt] [--target T]
  ask-shalom agents delete AGENT
  ask-shalom tool NAME [JSON_ARGS]          call one tool directly
  ask-shalom chat [--model M] [--timing] [--once TEXT] [--forget]
  ask-shalom bench [--model M] [--runs N]   routing accuracy and time on the fake target
  ask-shalom mcp [--http ADDR]              serve MCP on stdio (or streamable HTTP)

Models (--model): ollama[:TAG] (default ollama:` + ollama.DefaultModel + `), claude[:MODEL], cursor[:MODEL].
Targets live in ` + "`ask-shalom targets list`" + `'s file; ASK_SHALOM_CONFIG overrides its path.
`

func main() {
	log.SetFlags(0)
	log.SetPrefix("ask-shalom: ")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "targets":
		err = targetsCmd(ctx, os.Args[2:])
	case "agents":
		err = agentsCmd(ctx, os.Args[2:])
	case "tool":
		err = toolCmd(ctx, os.Args[2:])
	case "chat":
		err = chatCmd(ctx, os.Args[2:])
	case "bench":
		err = benchCmd(ctx, os.Args[2:])
	case "mcp":
		err = mcpCmd(ctx, os.Args[2:])
	case "version":
		fmt.Println(version)
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("unknown command %q\n\n%s", os.Args[1], usage)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// parse lets flags come after positional arguments too.
func parse(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			os.Exit(2)
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func toolSet() (*tools.Set, error) {
	f, err := config.Load()
	if err != nil {
		return nil, err
	}
	if len(f.Targets) == 0 {
		p, _ := config.Path()
		return nil, fmt.Errorf("no targets in %s; add one, e.g. `ask-shalom targets add demo --platform fake`", p)
	}
	return tools.New(f.Targets), nil
}

func call(ctx context.Context, set *tools.Set, name string, args map[string]any) (string, error) {
	t, ok := set.Lookup(name)
	if !ok {
		return "", fmt.Errorf("no tool %s", name)
	}
	return t.Call(ctx, args)
}

// --- targets ---

func targetsCmd(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("targets add|list|install|remove")
	}
	f, err := config.Load()
	if err != nil {
		return err
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("targets add", flag.ExitOnError)
		platform := fs.String("platform", "", "kevaso, kubernetes or fake")
		cfg := fs.String("config", "", "kvo config or kubeconfig path (fake: optional state file)")
		kctx := fs.String("context", "", "context in that config")
		pos := parse(fs, args[1:])
		if len(pos) != 1 || *platform == "" {
			return errors.New("targets add NAME --platform P [--config FILE] [--context CTX]")
		}
		c := *cfg
		if c != "" {
			if abs, err := filepath.Abs(expand(c)); err == nil {
				c = abs
			}
		}
		r := target.Ref{Name: pos[0], Platform: *platform, Config: c, Context: *kctx}
		t, err := target.Open(ctx, r)
		if err != nil {
			return fmt.Errorf("%w (this build knows the platforms imported in cmd/ask-shalom/platforms.go)", err)
		}
		h, herr := t.Health(ctx)
		f.Put(r)
		if err := f.Save(); err != nil {
			return err
		}
		p, _ := config.Path()
		fmt.Printf("Added %s (%s) to %s.\n", r.Name, r.Platform, p)
		if herr != nil {
			fmt.Printf("It does not answer yet: %v\n", herr)
		} else {
			fmt.Printf("Reachable=%v definition=%v controller=%s\n", h.Reachable, h.DefinitionInstalled, h.ControllerState)
		}
		return nil
	case "install":
		if len(args) != 2 {
			return errors.New("targets install NAME")
		}
		r, ok := f.Get(args[1])
		if !ok {
			return fmt.Errorf("no target %q", args[1])
		}
		t, err := target.Open(ctx, r)
		if err != nil {
			return err
		}
		start := time.Now()
		if err := t.InstallDefinition(ctx); err != nil {
			return err
		}
		h, err := t.Health(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("Installed on %s in %s: definition=%v controller=%s\n", r.Name, time.Since(start).Round(time.Millisecond), h.DefinitionInstalled, h.ControllerState)
		return nil
	case "list":
		set, err := toolSet()
		if err != nil {
			return err
		}
		out, err := call(ctx, set, "list_targets", nil)
		if err != nil {
			return err
		}
		var rows []struct {
			target.Ref
			Health *target.Health `json:"health"`
			Error  string         `json:"error"`
		}
		json.Unmarshal([]byte(out), &rows)
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tPLATFORM\tCONTEXT\tCONFIG\tSTATE")
		for _, r := range rows {
			st := r.Error
			if r.Health != nil && r.Error == "" {
				st = fmt.Sprintf("reachable=%v controller=%s", r.Health.Reachable, r.Health.ControllerState)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.Name, r.Platform, r.Context, r.Config, st)
		}
		return w.Flush()
	case "remove", "rm":
		if len(args) != 2 {
			return errors.New("targets remove NAME")
		}
		if !f.Remove(args[1]) {
			return fmt.Errorf("no target %s", args[1])
		}
		return f.Save()
	}
	return fmt.Errorf("unknown: targets %s", args[0])
}

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, p[2:])
	}
	return p
}

// --- agents ---

func agentsCmd(ctx context.Context, args []string) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	set, err := toolSet()
	if err != nil {
		return err
	}
	defer set.Close()
	fs := flag.NewFlagSet("agents "+args[0], flag.ExitOnError)
	tgt := fs.String("target", "", "target name")
	ns := fs.String("namespace", "", "namespace")
	program := fs.String("program", "", "claude or grok")
	model := fs.String("model", "", "program model")
	role := fs.String("role", "", "what the agent is for")
	repo := fs.String("repo", "", "public https git URL cloned into the workspace")
	cpu := fs.String("cpu", "", "CPUs, such as 4")
	memory := fs.String("memory", "", "memory, such as 8Gi")
	disk := fs.String("disk", "", "disk size, such as 50Gi")
	interrupt := fs.Bool("interrupt", false, "resize even while a session works")
	auto := fs.Bool("auto-approve", false, "run the agent's commands without asking")
	pos := parse(fs, args[1:])
	switch args[0] {
	case "list", "ls":
		out, err := call(ctx, set, "list_agents", map[string]any{"target": *tgt, "namespace": *ns})
		if err != nil {
			return err
		}
		var res struct {
			Agents      []tools.AgentRow `json:"agents"`
			Unreachable []string         `json:"unreachable"`
		}
		json.Unmarshal([]byte(out), &res)
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "TARGET\tNAMESPACE\tNAME\tPROGRAM\tPHASE\tSESSIONS\tROLE")
		for _, a := range res.Agents {
			var ss []string
			for _, s := range a.Sessions {
				ss = append(ss, s.Name+"="+string(s.State))
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", a.Target, a.Namespace, a.Name, a.Program, a.Phase, strings.Join(ss, ","), a.Role)
		}
		w.Flush()
		for _, u := range res.Unreachable {
			fmt.Fprintln(os.Stderr, "unreachable:", u)
		}
		return nil
	case "wait":
		// Wait until an agent is Ready (or Failed), printing each change of phase.
		if len(pos) != 1 {
			return errors.New("agents wait AGENT [--target T]")
		}
		start, last := time.Now(), ""
		for {
			out, err := call(ctx, set, "list_agents", map[string]any{"target": *tgt})
			if err != nil {
				return err
			}
			var res struct {
				Agents []tools.AgentRow `json:"agents"`
			}
			json.Unmarshal([]byte(out), &res)
			for _, a := range res.Agents {
				if a.Name != pos[0] && a.Namespace+"/"+a.Name != pos[0] {
					continue
				}
				now := string(a.Phase)
				if a.Message != "" {
					now += ": " + a.Message
				}
				if now != last {
					fmt.Printf("  %6.1fs %s %s\n", time.Since(start).Seconds(), pos[0], now)
					last = now
				}
				switch a.Phase {
				case "Ready":
					return nil
				case "Failed":
					return fmt.Errorf("%s failed: %s", pos[0], a.Message)
				}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
	case "sessions":
		if len(pos) != 1 {
			return errors.New("agents sessions AGENT")
		}
		out, err := call(ctx, set, "list_sessions", map[string]any{"agent": pos[0], "target": *tgt})
		if err != nil {
			return err
		}
		fmt.Println(pretty(out))
		return nil
	case "create":
		if len(pos) != 1 || *program == "" {
			return errors.New("agents create NAME --program claude|grok")
		}
		out, err := call(ctx, set, "create_agent", map[string]any{"name": pos[0], "program": *program, "namespace": *ns, "model": *model, "role": *role, "target": *tgt, "repo": *repo, "autoApprove": *auto, "cpu": *cpu, "memory": *memory, "disk": *disk, "useDefaults": true})
		if err != nil {
			return err
		}
		fmt.Println(out)
		return nil
	case "resize":
		if len(pos) != 1 {
			return errors.New("agents resize AGENT --cpu N --memory 8Gi --disk 50Gi")
		}
		out, err := call(ctx, set, "resize_agent", map[string]any{"agent": pos[0], "target": *tgt, "cpu": *cpu, "memory": *memory, "disk": *disk, "interrupt": *interrupt})
		if err != nil {
			return err
		}
		fmt.Println(out)
		return nil
	case "delete", "rm":
		if len(pos) != 1 {
			return errors.New("agents delete AGENT")
		}
		out, err := call(ctx, set, "delete_agent", map[string]any{"agent": pos[0], "target": *tgt})
		if err != nil {
			return err
		}
		fmt.Println(out)
		return nil
	}
	return fmt.Errorf("unknown: agents %s", args[0])
}

func pretty(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func toolCmd(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New("tool NAME [JSON_ARGS]")
	}
	set, err := toolSet()
	if err != nil {
		return err
	}
	defer set.Close()
	a := map[string]any{}
	if len(args) > 1 {
		if err := json.Unmarshal([]byte(args[1]), &a); err != nil {
			return fmt.Errorf("arguments: %w", err)
		}
	}
	t0 := time.Now()
	out, err := call(ctx, set, args[0], a)
	if err != nil {
		return err
	}
	fmt.Println(pretty(out))
	fmt.Fprintf(os.Stderr, "(%s)\n", time.Since(t0).Round(time.Millisecond))
	return nil
}

// --- models ---

func newModel(spec string) (shalom.Model, func(), error) { return models.New(spec) }

func defaultModel() string { return models.Default() }

// --- chat ---

func chatCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("chat", flag.ExitOnError)
	modelSpec := fs.String("model", defaultModel(), "Shalom's model")
	timing := fs.Bool("timing", false, "print routing and tool times")
	once := fs.String("once", "", "ask one thing and exit")
	forget := fs.Bool("forget", false, "clear this device's conversation first")
	ephemeral := fs.Bool("no-memory", false, "do not read or write this device's conversation")
	parse(fs, args)
	set, err := toolSet()
	if err != nil {
		return err
	}
	defer set.Close()
	model, done, err := newModel(*modelSpec)
	if err != nil {
		return err
	}
	defer done()
	var mem *memory.File
	if *ephemeral {
		mem = memory.InMemory()
	} else {
		dir, err := config.Dir()
		if err != nil {
			return err
		}
		mem, err = memory.Open(filepath.Join(dir, "memory"), memory.DeviceID())
		if err != nil {
			return err
		}
		if *forget {
			mem.Clear()
		}
	}
	set.OnShow = func(t string, a target.AgentRef, p sessionPane) {
		fmt.Printf("  [pane %s/%s/%s: %s, %s]\n", t, a.Name, p.Name, p.State, p.Message)
	}
	r := router.New(model, set, mem)
	if w, ok := model.(interface{ Warm(context.Context) error }); ok {
		go w.Warm(ctx)
	}
	askOne := func(text string) {
		rep, err := r.Ask(ctx, text)
		if err != nil {
			fmt.Println("shalom: error:", err)
			return
		}
		fmt.Println("shalom:", rep.Text)
		if *timing {
			for _, s := range rep.Steps {
				if s.Tool == "" {
					fmt.Printf("  · reply (model %s)\n", ms(s.ModelTime))
					continue
				}
				a, _ := json.Marshal(s.Args)
				res := s.Result
				if s.Error != "" {
					res = "ERROR " + s.Error
				}
				fmt.Printf("  · %s %s (model %s, tool %s) → %s\n", s.Tool, a, ms(s.ModelTime), ms(s.ToolTime), clip(res, 160))
			}
			fmt.Printf("  routing %s · total %s · model %s\n", ms(rep.Routing), ms(rep.Total), model.Name())
		}
	}
	if *once != "" {
		askOne(*once)
		return nil
	}
	fmt.Printf("Shalom (%s). Say what you want done; Ctrl-D to leave.\n", model.Name())
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("you: ")
		if !in.Scan() {
			fmt.Println()
			return nil
		}
		text := strings.TrimSpace(in.Text())
		if text == "" {
			continue
		}
		askOne(text)
		if ctx.Err() != nil {
			return nil
		}
	}
}

func ms(d time.Duration) string { return d.Round(time.Millisecond).String() }

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// --- mcp ---

func mcpCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	httpAddr := fs.String("http", "", "serve streamable HTTP on this address (e.g. 127.0.0.1:7718) instead of stdio")
	logFile := fs.String("log", "", "write logs to this file (stdio mode keeps stdout for MCP)")
	parse(fs, args)
	if *logFile != "" {
		lf, err := os.OpenFile(*logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer lf.Close()
		log.SetOutput(lf)
		log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	} else if *httpAddr == "" {
		log.SetOutput(io.Discard)
	}
	set, err := toolSet()
	if err != nil {
		return err
	}
	defer set.Close()
	s := askmcp.New(set, version)
	if *httpAddr != "" {
		return askmcp.ServeHTTP(ctx, s, *httpAddr)
	}
	return askmcp.ServeStdio(ctx, s)
}
