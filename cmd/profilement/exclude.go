package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/profilement-app/cli/internal/config"
)

// excludeCommand shows, extends or shortens the exclude setting: names and packages scans never offer (one's own
// labels, libraries that say nothing about a project). It is kept in the configuration on this computer, never sent.
func excludeCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("exclude", flag.ContinueOnError)
	remove := flags.Bool("remove", false, "take the given entries off the list")
	asJSON := flags.Bool("json", false, "print the list as JSON")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	settings, err := config.Load()

	if err != nil {
		return err
	}

	entries := flags.Args()

	if len(entries) > 0 {
		for _, entry := range entries {
			entry = strings.TrimSpace(entry)
			at := slices.IndexFunc(settings.Exclude, func(existing string) bool { return strings.EqualFold(existing, entry) })

			switch {
			case entry == "" || entry == "*":
				return fmt.Errorf("%q would leave out nothing or everything", entry)
			case *remove && at < 0:
				return fmt.Errorf("%q is not on the exclude list", entry)
			case *remove:
				settings.Exclude = slices.Delete(settings.Exclude, at, at+1)
			case at < 0:
				settings.Exclude = append(settings.Exclude, entry)
			}
		}

		if err := settings.Save(); err != nil {
			return err
		}
	} else if *remove {
		return fmt.Errorf("--remove needs the entries to take off")
	}

	if *asJSON {
		return printJSON(out, append([]string{}, settings.Exclude...))
	}

	if len(settings.Exclude) == 0 {
		fmt.Fprintln(out, "Nothing is excluded: scans offer every term they find.")

		return nil
	}

	fmt.Fprintf(out, "Scans leave out names and packages like these (\"*\" at the end: anything starting so):\n  %s\n", strings.Join(settings.Exclude, "\n  "))

	return nil
}
