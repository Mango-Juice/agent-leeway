package logs

import (
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// call adds a tool call as the model wrote it and returns its index. When the commands it ran have records of their
// own, the call is only a wrapper.
func (r *codexReader) call(p py.Value, ts int64) int {
	name, input := p.Get("name").Or(p.Get("type")), p.Get("input")
	if p.Get("type").S == "function_call" {
		input = p.Get("arguments")
	}
	args, text := input.S, argTextRaw(input.S)
	if input.K != py.Str {
		args, text = py.Dumps(input.Or(py.String(""))), argText(input)
	}
	r.setup.mentions(text, runDirs(input)...)
	c := Call{TS: ts, CallID: FromValue(p.Get("call_id")), Name: FromValue(name), Kind: "tool", Target: FromValue(name)}
	switch {
	case name.S == "apply_patch" || name.S == "exec" && strings.Contains(py.Head(args, 200), "*** Begin Patch"):
		c.Kind = "edit"
		if m := patchFileRE.FindStringSubmatch(args); m != nil {
			c.Path = Some(strings.Clone(py.Strip(m[1]))) // not the whole patch kept alive
		}
		c.Target = Some("edit:" + c.Path.S)
	case inStrs(name, "exec_command", "shell", "local_shell") && !r.facts.hasItems:
		cmd := args
		if j, err := py.Loads(args); err == nil && j.K == py.Obj {
			cmd = joinCmd(j.Get("cmd").Or(j.Get("command")))
		}
		c.Kind, c.Target = "exec", Some("cmd:"+H(cmd))
		if m := codexReadRE.FindStringSubmatch(cmd); m != nil {
			c.Kind, c.Path = "read", Some(strings.Clone(m[1]))
		}
		if strings.Contains(cmd, "git commit") {
			c.Kind = "commit"
		}
	case inStrs(name, "exec", "exec_command", "shell"):
		c.Kind = "wrapper"
	case inStrs(name, "spawn_agent", "send_message", "wait_agent", "followup_task", "wait"):
		c.Kind = "agent"
	}
	return r.addCall(c, -1)
}

// output reads a call's output: its size and whether it failed.
func (r *codexReader) output(c *Call, text string) {
	c.OutChars = py.Len(text)
	if m := exitRE.FindStringSubmatch(py.Head(text, 600)); m != nil {
		code, ok := py.ParseInt(m[1])
		c.Failed = TriOf(!ok || code != 0) // a code too large to read is not 0 either
	} else if strings.HasPrefix(text, "Script failed") || strings.HasPrefix(text, "aborted") {
		c.Failed = TriTrue
	} else if c.Failed == TriNone && c.Kind != "wrapper" {
		c.Failed = TriFalse
	}
}

// item reads one finished item: a command, a file change, an MCP call or a message.
func (r *codexReader) item(it py.Value, ts int64) {
	c := Call{TS: ts, CallID: FromValue(it.Get("id"))}
	switch it.Get("type").S {
	case "CommandExecution":
		cmd, out := joinCmd(it.Get("command")), textOf(it.Get("aggregated_output"))
		r.setup.mentions(argText(it.Get("command")), py.PyStr(it.Get("cwd")))
		c.Kind, c.Path = classifyCmd(it.Get("parsed_cmd").A)
		if strings.Contains(cmd, "git commit") {
			c.Kind = "commit"
		}
		c.Name, c.Target = Some("command"), Some("cmd:"+H(cmd))
		if c.Kind == "read" {
			c.Target = Some("read:" + H(cmd))
		}
		exit := it.Get("exit_code")
		c.Failed = TriOf(!exit.IsNull() && !exit.NumEq0())
		c.OutChars = py.Len(out)
		c.Cwd, c.HasCwd = FromValue(it.Get("cwd")), true
		r.addCall(c, r.lastStep())
	case "FileChange":
		c.Name, c.Kind, c.Failed = Some("file_change"), "edit_record", TriOf(it.Get("status").S != "completed")
		changes := it.Get("changes")
		paths := pyStrs(changes.A)
		if changes.K == py.Obj {
			paths = changes.O.Keys
		}
		for _, p := range paths {
			c.Target, c.Path = Some("edit:"+p), Some(p)
			r.addCall(c, r.lastStep())
		}
	case "McpToolCall":
		r.setup.mentions(argText(it.Get("arguments")))
		c.Name = Some("mcp:" + py.PyStr(it.Get("server")) + "." + py.PyStr(it.Get("tool")))
		c.Kind, c.Target = "mcp", Some("mcp:"+callKey(it.Get("arguments")))
		if res := it.Get("result"); res.K == py.Obj || !res.Truthy() {
			c.Failed = TriOf(res.Get("isError").Truthy())
			c.OutChars = py.Len(outText(res.Get("content")))
		}
		r.addCall(c, r.lastStep())
	}
}

// classifyCmd maps a Codex parsed_cmd list to (kind, path).
func classifyCmd(parsed []py.Value) (string, NS) {
	all := func(kinds ...string) bool {
		return !slices.ContainsFunc(parsed, func(p py.Value) bool { return !inStrs(p.Get("type"), kinds...) })
	}
	switch {
	case len(parsed) == 0:
	case all("read"):
		return "read", FromValue(parsed[0].Get("path").Or(parsed[0].Get("name")))
	case all("search", "list_files"):
		return "search", NS{}
	}
	return "exec", NS{}
}

func joinCmd(cmd py.Value) string {
	if cmd.K == py.Arr {
		return strings.Join(pyStrs(cmd.A), " ")
	}
	return py.PyStr(cmd)
}

func pyStrs(vs []py.Value) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = py.PyStr(v)
	}
	return out
}

// textOf is c.get('text', ”) used as text: a string, "" when missing or falsy, else its str().
func textOf(v py.Value) string {
	if v.Truthy() {
		return py.PyStr(v)
	}
	return ""
}
