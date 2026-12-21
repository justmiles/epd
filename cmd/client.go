package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/justmiles/epd/lib/client"
	"github.com/spf13/cobra"
)

// The REST client commands. None of them touch the panel hardware: they
// talk to `epd serve` over HTTP.

// remote holds the connection flags shared by the client commands.
type remote struct {
	server string
	token  string
}

func (r *remote) client() *client.Client { return client.New(r.server, r.token) }

func addClientCommands(root *cobra.Command) {
	r := &remote{}
	pf := root.PersistentFlags()
	pf.StringVar(&r.server, "server", envDefault("EPD_SERVER", "http://localhost:8080"),
		"base URL of the epd server (env: EPD_SERVER)")
	pf.StringVar(&r.token, "token", envDefault("EPD_API_TOKEN", ""),
		"API bearer token, if the server requires one (env: EPD_API_TOKEN)")

	root.AddCommand(
		newPushCmd(r), newImageCmd(r), newClearCmd(r), newScreenCmd(r),
		newHistoryCmd(r), newReshowCmd(r), newBaselineCmd(r), newProviderCmd(r),
		newScheduleCmd(r), newSettingsCmd(r),
	)
}

// readInput reads a file, or stdin when path is "" or "-".
func readInput(cmd *cobra.Command, path string) (string, error) {
	if path == "" || path == "-" {
		b, err := io.ReadAll(cmd.InOrStdin())
		return string(b), err
	}
	b, err := os.ReadFile(path)
	return string(b), err
}

func optionalArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

// printStatus prints a one-line summary of what the panel shows.
func printStatus(w io.Writer, st *client.Status) {
	var b strings.Builder
	b.WriteString("showing " + st.Kind)
	if st.Title != "" {
		fmt.Fprintf(&b, " %q", st.Title)
	}
	if st.Kind == "baseline" && st.Baseline != nil {
		b.WriteString(" " + st.Baseline.Name)
	}
	if st.HistoryID != "" {
		b.WriteString(", history " + st.HistoryID)
	}
	if st.ExpiresAt != nil {
		b.WriteString(", until " + st.ExpiresAt.Format(time.RFC3339))
	}
	fmt.Fprintln(w, b.String())
}

func printJSON(w io.Writer, raw []byte) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}

func writePNG(w io.Writer, path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(w, "wrote %s\n", path)
	return nil
}

func newPushCmd(r *remote) *cobra.Command {
	var in client.MarkdownPush
	cmd := &cobra.Command{
		Use:   "push [file.md|-]",
		Short: "Show a Markdown template (file, or stdin when omitted or -)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tpl, err := readInput(cmd, optionalArg(args))
			if err != nil {
				return err
			}
			in.Template = tpl
			st, err := r.client().PushMarkdown(context.Background(), in)
			if err != nil {
				return err
			}
			printStatus(cmd.OutOrStdout(), st)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&in.Title, "title", "", "title recorded in history")
	f.StringVar(&in.Source, "source", "cli", "source recorded in history")
	f.StringVar(&in.TTL, "ttl", "", "show for this long (e.g. 10m), then return to the baseline; default: the server default_ttl; \"none\" keeps it until replaced")
	f.StringVar(&in.Refresh, "refresh", "", "panel refresh: auto (default), partial or full")
	return cmd
}

func newImageCmd(r *remote) *cobra.Command {
	var in client.ImagePush
	cmd := &cobra.Command{
		Use:   "image <file|https-url>",
		Short: "Show an image (local file, or a URL the server fetches)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.HasPrefix(args[0], "http://") || strings.HasPrefix(args[0], "https://") {
				in.URL = args[0]
			} else {
				data, err := os.ReadFile(args[0])
				if err != nil {
					return err
				}
				in.PNG = data
			}
			st, err := r.client().PushImage(context.Background(), in)
			if err != nil {
				return err
			}
			printStatus(cmd.OutOrStdout(), st)
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&in.NoDither, "no-dither", false, "threshold to black and white instead of dithering")
	f.StringVar(&in.Title, "title", "", "title recorded in history")
	f.StringVar(&in.Source, "source", "cli", "source recorded in history")
	f.StringVar(&in.TTL, "ttl", "", "show for this long (e.g. 10m), then return to the baseline; default: the server default_ttl; \"none\" keeps it until replaced")
	f.StringVar(&in.Refresh, "refresh", "", "panel refresh: auto (default), partial or full")
	return cmd
}

func newClearCmd(r *remote) *cobra.Command {
	return &cobra.Command{
		Use:   "clear",
		Short: "Blank the panel until something else is shown",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := r.client().Clear(context.Background(), "cli")
			if err != nil {
				return err
			}
			printStatus(cmd.OutOrStdout(), st)
			return nil
		},
	}
}

func newScreenCmd(r *remote) *cobra.Command {
	screen := &cobra.Command{Use: "screen", Short: "Inspect what the panel shows"}
	var out string
	get := &cobra.Command{
		Use:   "get",
		Short: "Print the screen status; -o also saves the current frame as PNG",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, w := r.client(), cmd.OutOrStdout()
			st, err := c.Status(context.Background())
			if err != nil {
				return err
			}
			printStatus(w, st)
			fmt.Fprintf(w, "panel %dx%d\n", st.Panel.Width, st.Panel.Height)
			if b := st.Baseline; b != nil {
				line := "baseline " + b.Name
				if b.Error != "" {
					line += ", error: " + b.Error
				}
				fmt.Fprintln(w, line)
			}
			if s := st.Schedule; s != nil {
				line := "schedule selects " + s.Baseline
				if s.ManualHold {
					line += " (manual hold)"
				}
				if s.NextChange != nil {
					line += ", next change " + s.NextChange.Format(time.RFC3339)
				}
				fmt.Fprintln(w, line)
			}
			if out == "" {
				return nil
			}
			frame, err := c.Display(context.Background())
			if err != nil {
				return err
			}
			return writePNG(w, out, frame)
		},
	}
	get.Flags().StringVarP(&out, "output", "o", "", "write the current frame to this PNG file")
	screen.AddCommand(get)
	return screen
}

func newHistoryCmd(r *remote) *cobra.Command {
	return &cobra.Command{
		Use:   "history",
		Short: "List recently shown screens, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := r.client().History(context.Background())
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tTIME\tKIND\tTITLE\tSOURCE")
			for _, e := range entries {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.ID, e.Time.Format(time.RFC3339), e.Kind, e.Title, e.Source)
			}
			return tw.Flush()
		},
	}
}

func newReshowCmd(r *remote) *cobra.Command {
	var ttl string
	cmd := &cobra.Command{
		Use:   "reshow <history-id>",
		Short: "Show a history entry again, unchanged",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := r.client().Reshow(context.Background(), args[0], ttl)
			if err != nil {
				return err
			}
			printStatus(cmd.OutOrStdout(), st)
			return nil
		},
	}
	cmd.Flags().StringVar(&ttl, "ttl", "", "show for this long (e.g. 10m), then return to the baseline; default: the server default_ttl; \"none\" keeps it until replaced")
	return cmd
}

func printWarnings(w io.Writer, warnings []string) {
	for _, s := range warnings {
		fmt.Fprintln(w, "warning:", s)
	}
}

func newBaselineCmd(r *remote) *cobra.Command {
	bl := &cobra.Command{Use: "baseline", Short: "Manage baselines (the default screens)"}

	save := &cobra.Command{
		Use:   "save <name> [file.md|-]",
		Short: "Validate and store a baseline template (stdin when the file is omitted or -)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			tpl, err := readInput(cmd, optionalArg(args[1:]))
			if err != nil {
				return err
			}
			res, err := r.client().SaveBaseline(context.Background(), args[0], tpl)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "saved baseline %s\n", res.Baseline.Name)
			printWarnings(w, res.Warnings)
			return nil
		},
	}

	activate := &cobra.Command{
		Use:   "activate <name>",
		Short: "Render and show a saved baseline",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := r.client().ActivateBaseline(context.Background(), args[0])
			if err != nil {
				return err
			}
			printStatus(cmd.OutOrStdout(), st)
			return nil
		},
	}

	printList := func(w io.Writer, list *client.BaselineList) error {
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ACTIVE\tNAME\tSAVED")
		for _, b := range list.Baselines {
			mark := ""
			if b.Active {
				mark = "*"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", mark, b.Name, b.SavedAt.Format(time.RFC3339))
		}
		return tw.Flush()
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List saved baselines (* = active)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := r.client().Baselines(context.Background())
			if err != nil {
				return err
			}
			return printList(cmd.OutOrStdout(), res)
		},
	}

	del := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a saved baseline",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := r.client().DeleteBaseline(context.Background(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "deleted baseline %s\n", args[0])
			return nil
		},
	}

	var previewOut string
	preview := &cobra.Command{
		Use:   "preview [file.md|-]",
		Short: "Render a template with live data without showing it; -o saves the render",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tpl, err := readInput(cmd, optionalArg(args))
			if err != nil {
				return err
			}
			res, err := r.client().PreviewBaseline(context.Background(), tpl)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if res.OverflowPx > 0 {
				fmt.Fprintf(w, "overflow %d px: too tall for the panel\n", res.OverflowPx)
			} else {
				fmt.Fprintln(w, "fits the panel")
			}
			printWarnings(w, res.Warnings)
			if previewOut != "" {
				return writePNG(w, previewOut, res.PNG)
			}
			return nil
		},
	}
	preview.Flags().StringVarP(&previewOut, "output", "o", "", "write the render (natural height) to this PNG file")

	bl.AddCommand(save, activate, list, del, preview)
	return bl
}

func newProviderCmd(r *remote) *cobra.Command {
	pr := &cobra.Command{Use: "provider", Short: "Manage data providers for templates"}

	var (
		typ     string
		config  string
		secrets []string
	)
	set := &cobra.Command{
		Use:   "set <name> --type <type> [--config JSON|@file] [--secret NAME=VALUE ...]",
		Short: "Create or replace a provider instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := client.ProviderSet{Name: args[0], Type: typ}
			if config != "" {
				raw := config
				if strings.HasPrefix(raw, "@") {
					b, err := os.ReadFile(raw[1:])
					if err != nil {
						return err
					}
					raw = string(b)
				}
				if !json.Valid([]byte(raw)) {
					return fmt.Errorf("--config is not valid JSON")
				}
				in.Config = json.RawMessage(raw)
			}
			for _, s := range secrets {
				name, value, ok := strings.Cut(s, "=")
				if !ok || name == "" {
					return fmt.Errorf("--secret %q: want NAME=VALUE (an empty VALUE deletes the secret)", s)
				}
				if in.Secrets == nil {
					in.Secrets = map[string]*string{}
				}
				v := value
				in.Secrets[name] = &v
			}
			p, err := r.client().SetProvider(context.Background(), in)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "set provider %s (%s)\n", p.Name, p.Type)
			return nil
		},
	}
	f := set.Flags()
	f.StringVar(&typ, "type", "", "provider type, e.g. http_json or weather (see provider list)")
	f.StringVar(&config, "config", "", "type-specific config as JSON, or @file to read it from a file")
	f.StringArrayVar(&secrets, "secret", nil, "secret NAME=VALUE, referenced in config as ${secrets.NAME} (repeatable)")

	list := &cobra.Command{
		Use:   "list",
		Short: "List provider instances and available types",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := r.client().Providers(context.Background())
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tTYPE\tSTATE\tSECRETS")
			for _, p := range res.Providers {
				state := "ok"
				switch {
				case p.Error != "":
					state = "error: " + p.Error
				case p.Stale:
					state = "stale"
				case p.FetchedAt == nil:
					state = "not fetched"
				}
				var names []string
				for n := range p.Secrets {
					names = append(names, n)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Name, p.Type, state, strings.Join(sorted(names), ","))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			fmt.Fprintf(w, "types: %s\n", strings.Join(res.Types, ", "))
			return nil
		},
	}

	del := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a provider instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := r.client().DeleteProvider(context.Background(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "deleted provider %s\n", args[0])
			return nil
		},
	}

	data := &cobra.Command{
		Use:   "data <name>",
		Short: "Print a provider's current data (JSON), as templates see it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := r.client().ProviderData(context.Background(), args[0])
			if err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), raw)
		},
	}

	pr.AddCommand(set, list, del, data)
	return pr
}

func newScheduleCmd(r *remote) *cobra.Command {
	sc := &cobra.Command{Use: "schedule", Short: "Manage the baseline schedule"}
	set := &cobra.Command{
		Use:   "set [file.json|-]",
		Short: `Replace the schedule from JSON {"rules":[{"baseline","days","start","end"}],"default"} (stdin when omitted or -)`,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			doc, err := readInput(cmd, optionalArg(args))
			if err != nil {
				return err
			}
			if !json.Valid([]byte(doc)) {
				return fmt.Errorf("schedule is not valid JSON")
			}
			raw, err := r.client().SetSchedule(context.Background(), json.RawMessage(doc))
			if err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), raw)
		},
	}
	get := &cobra.Command{
		Use:   "get",
		Short: "Print the schedule and its state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := r.client().Schedule(context.Background())
			if err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), raw)
		},
	}
	sc.AddCommand(set, get)
	return sc
}

func newSettingsCmd(r *remote) *cobra.Command {
	st := &cobra.Command{Use: "settings", Short: "View or change server settings"}
	get := &cobra.Command{
		Use:   "get",
		Short: "Print the server settings",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := r.client().Settings(context.Background())
			if err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), raw)
		},
	}
	set := &cobra.Command{
		Use:   "set <key=value>...",
		Short: "Change settings, e.g. timezone=America/Chicago default_ttl=15m render_interval=15m refresh.full_every=10",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			change, err := parseSettings(args)
			if err != nil {
				return err
			}
			raw, err := r.client().SetSettings(context.Background(), change)
			if err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), raw)
		},
	}
	st.AddCommand(get, set)
	return st
}

// parseSettings turns key=value pairs into a nested settings change.
// Dotted keys nest (refresh.full_every=10); values that parse as JSON
// numbers or booleans are sent as such, anything else as a string.
func parseSettings(args []string) (map[string]any, error) {
	change := map[string]any{}
	for _, a := range args {
		key, value, ok := strings.Cut(a, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("%q: want key=value", a)
		}
		var v any = value
		var parsed any
		if json.Unmarshal([]byte(value), &parsed) == nil {
			switch parsed.(type) {
			case float64, bool:
				v = parsed
			}
		}
		m := change
		parts := strings.Split(key, ".")
		for _, p := range parts[:len(parts)-1] {
			next, ok := m[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				m[p] = next
			}
			m = next
		}
		m[parts[len(parts)-1]] = v
	}
	return change, nil
}

func sorted(s []string) []string {
	sort.Strings(s)
	return s
}
