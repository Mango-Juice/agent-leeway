package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func cmdCompare(args []string, out, errw io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintf(out, "usage: %s compare <before.json> <after.json>\n\nCompares two `%s leak --json` files: leak per $100 of spend by cause and by habit, before -> after,\nwith both window lengths and a warning when they differ or overlap.\n", config.Name, config.Name)
		return 0
	}
	if len(args) != 2 {
		fmt.Fprintf(errw, "usage: %s compare <before.json> <after.json>   (-h for help)\n", config.Name)
		return 2
	}
	var docs [2]py.Value
	for i, p := range args {
		b, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintln(errw, err)
			return 1
		}
		if docs[i], err = py.Loads(py.DecodeBytes(b)); err != nil || docs[i].K != py.Obj {
			fmt.Fprintf(errw, "%s: not a `leak --json` file\n", p)
			return 1
		}
	}
	say(out, leak.Compare(docs[0], docs[1]))
	return 0
}
