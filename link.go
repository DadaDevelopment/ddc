package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dada-tuda/ddc/internal/cliapp"
)

const linkUsage = "usage: ddc link <port|host:port> --name <name> [--project <p>] [--service]\n" +
	"       ddc link list\n" +
	"       ddc link rm <name>\n\n" +
	"  --service   keep the link working in the background and after a reboot\n" +
	"  --project   the project that holds the link\n\n" +
	"On a computer without a browser set DDC_TOKEN, or open the printed address on any other device."

func wantsHelp(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return a == "-h" || a == "--help" })
}

// parseLinkArgs reads everything after `ddc link`.
func parseLinkArgs(args []string) (cliapp.LinkOptions, error) {
	opts := cliapp.LinkOptions{Action: "connect"}
	var positional []string
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; arg {
		case "--name", "--project":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("%s requires a value", arg)
			}
			i++
			if arg == "--name" {
				opts.Name = args[i]
			} else {
				opts.Project = args[i]
			}
		case "--service":
			opts.Service = true
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, fmt.Errorf("unknown flag %q", arg)
			}
			positional = append(positional, arg)
		}
	}
	switch {
	case len(positional) == 1 && positional[0] == "list":
		opts.Action = "list"
	case len(positional) == 2 && (positional[0] == "rm" || positional[0] == "run"):
		opts.Action, opts.Name = positional[0], positional[1]
	case len(positional) == 1 && opts.Name != "":
		opts.Target = positional[0]
	default:
		return opts, fmt.Errorf("%s", linkUsage)
	}
	return opts, nil
}
