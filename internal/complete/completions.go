package complete

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

//go:embed bash.sh
var bashScript string

//go:embed zsh.sh
var zshScript string

// Command is `qits completions`.
var Command = handwritten.Command{
	Command: index.Command{
		Command: "completions",
		Summary: "Print the script that completes qits commands with TAB, for bash or zsh.",
		Notes: []string{
			"For every new shell, put the line `source <(qits completions)` into ~/.bashrc or ~/.zshrc, behind the line that puts qits on PATH. In zsh it may stand before or after compinit; without compinit it starts it.",
			"TAB completes commands, options and their values. Values such as projects, repositories and work items come from the platform, when you are signed in. A list is kept for 30 seconds, and TAB waits at most 1.5 seconds for one.",
			"The script asks the installed qits on each TAB. So after an update it knows the new commands, and the script stays the same.",
			"Without a shell it takes the one that runs it. Aliases of qits work too; in bash, define them before this line.",
		},
		Examples:  []string{"source <(qits completions)", "qits completions zsh > ~/.qits-completions.zsh"},
		ExitCodes: []string{"Printed.", "The script cannot be written.", "Used wrongly, or it cannot tell which shell runs it: name it."},
		NoOutput:  true,
		Args: []index.Arg{{Key: "shell", Position: 1, Type: "string", Label: "shell", Enum: []any{"bash", "zsh"},
			Description: "bash or zsh. Default: the shell that runs qits."}},
	},
	NoMCP: "is for a person's shell",
	NoTUI: "is for a person's shell",
	Reads: true,
	Run: func(_ context.Context, call *handwritten.Call) error {
		shell := call.Text("shell")
		if shell == "" {
			shell = caller(os.Getppid())
		}
		script := map[string]string{"bash": bashScript, "zsh": zshScript}[shell]
		if script == "" {
			return failure.Usagef("Cannot tell which shell runs this. Name it: qits completions bash, or qits completions zsh.")
		}
		_, err := io.WriteString(call.Out, script)
		return err
	},
}

// caller is the shell this process belongs to, or "". $SHELL is only the
// login shell, so it does not count.
func caller(process int) string {
	name, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", process))
	for _, shell := range []string{"bash", "zsh"} {
		if text := strings.TrimSpace(string(name)); text == shell || strings.HasPrefix(text, shell+"-") { // zsh-5.9
			return shell
		}
	}
	return ""
}
