// Package cli is the anvil command line. With no arguments it opens the
// persistent session. Subcommands are the non-interactive shortcuts.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/eddy-moreno/anvil-cli/internal/app"
	"github.com/eddy-moreno/anvil-cli/internal/build"
	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/cursor"
	"github.com/eddy-moreno/anvil-cli/internal/editor"
	"github.com/eddy-moreno/anvil-cli/internal/fai"
	"github.com/eddy-moreno/anvil-cli/internal/model"
	"github.com/eddy-moreno/anvil-cli/internal/secrets"
	"github.com/eddy-moreno/anvil-cli/internal/sources"
	"github.com/eddy-moreno/anvil-cli/internal/store"
	"github.com/eddy-moreno/anvil-cli/internal/triage"
	"github.com/eddy-moreno/anvil-cli/internal/tui"
)

// Options injects I/O and fakes. Zero values use the real terminal and credential store.
type Options struct {
	In       io.Reader
	Out      io.Writer
	Err      io.Writer
	Ring     secrets.Ring
	Editor   func(path string) error
	Password func() (string, error)
	RunTUI   func(*app.App) error
	Now      func() time.Time
}

// Execute runs anvil with args (not including the program name).
func Execute(args []string, o Options) error {
	if o.In == nil {
		o.In = os.Stdin
	}
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.Err == nil {
		o.Err = os.Stderr
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.RunTUI == nil {
		o.RunTUI = func(a *app.App) error {
			return tui.Run(a, a.DryRun, tui.Options{Now: a.Now})
		}
	}

	var configDir string
	var dry bool
	root := &cobra.Command{
		Use:           "anvil",
		Short:         "IT operations inbox for Jira, Asana, Gmail, and Google Chat",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(configDir, dry, false)
			if err != nil {
				return err
			}
			return o.RunTUI(a)
		},
	}
	root.PersistentFlags().BoolVar(&dry, "dry-run", false, "do not write, send, or transition anything")
	root.PersistentFlags().StringVar(&configDir, "config-dir", "", "config directory (default: the anvil folder in the user config dir)")
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetIn(o.In)
	root.SetOut(o.Out)
	root.SetErr(o.Err)
	root.SetArgs(args)

	root.AddCommand(o.menuCmd(&configDir, &dry))
	root.AddCommand(o.listCmd(&configDir, &dry))
	root.AddCommand(o.triageCmd(&configDir, &dry))
	root.AddCommand(o.showCmd(&configDir, &dry))
	root.AddCommand(o.solveCmd(&configDir, &dry))
	root.AddCommand(o.statusCmd(&configDir, &dry))
	root.AddCommand(o.doctorCmd(&configDir, &dry))
	root.AddCommand(o.askCmd(&configDir, &dry))
	root.AddCommand(o.authCmd(&configDir, &dry))
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), build.Version)
		},
	})
	return root.Execute()
}

func (o Options) build(dir string, dry, yes bool) (*app.App, error) {
	if dir == "" {
		var err error
		dir, err = config.Dir()
		if err != nil {
			return nil, err
		}
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	st, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	if cfg.URLWarning != "" {
		fmt.Fprintln(o.Err, cfg.URLWarning)
	}
	return &app.App{
		Config:    cfg,
		Store:     st,
		Ring:      o.Ring,
		In:        o.In,
		Out:       o.Out,
		Err:       o.Err,
		Editor:    o.Editor,
		Now:       o.Now,
		DryRun:    dry,
		AssumeYes: yes,
	}, nil
}

func (o Options) menuCmd(dir *string, dry *bool) *cobra.Command {
	return &cobra.Command{
		Use:   "menu",
		Short: "Open the interactive session",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			return o.RunTUI(a)
		},
	}
}

func (o Options) listCmd(dir *string, dry *bool) *cobra.Command {
	var source, status, priority, category string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List requests from every source",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			items, warns, err := a.List(context.Background(), model.Filter{
				Source: source, Status: status, Priority: priority, Category: category,
			})
			for _, w := range warns {
				fmt.Fprintln(a.Err, "warning:", w)
			}
			if err != nil {
				return err
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No requests matched.")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "id\tsource\ttitle\trequester\tage\tpriority\tcategory\tstatus")
			for _, it := range items {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					it.ID, it.Source, it.Title, it.Requester, model.Age(it.CreatedAt, a.Now()),
					dash(it.Priority), dash(it.Category), it.Status)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&source, "source", "", "jira, asana, gmail, gchat (comma separates several)")
	cmd.Flags().StringVar(&status, "status", "", "pending, needs-revision, or completed")
	cmd.Flags().StringVar(&priority, "priority", "", "P1, P2, P3, P4, or unset")
	cmd.Flags().StringVar(&category, "category", "", "onboarding/offboarding, access, hardware, software/install, network, AI tooling, or other")
	return cmd
}

func (o Options) showCmd(dir *string, dry *bool) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Show one request and its thread",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			it, err := a.Get(context.Background(), args[0])
			if err != nil {
				return err
			}
			printItem(cmd.OutOrStdout(), it, a.Now())
			return nil
		},
	}
}

func (o Options) triageCmd(dir *string, dry *bool) *cobra.Command {
	var yes bool
	var id string
	cmd := &cobra.Command{
		Use:   "triage",
		Short: "Suggest a priority and category for untriaged requests",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(*dir, *dry, yes)
			if err != nil {
				return err
			}
			items, warns, err := a.List(context.Background(), model.Filter{})
			for _, w := range warns {
				fmt.Fprintln(a.Err, "warning:", w)
			}
			if err != nil {
				return err
			}
			n := 0
			for _, it := range items {
				if !model.Untriaged(it) || (id != "" && it.ID != id) {
					continue
				}
				n++
				interactive := isTerminal(o.In)
				if !a.AssumeYes && !interactive {
					fmt.Fprintf(cmd.OutOrStdout(), "%s  %s\n", it.ID, it.Title)
					fmt.Fprintln(cmd.OutOrStdout(), "Pass --yes to accept, or run anvil with no arguments to triage interactively.")
					continue
				}
				sug, err := a.Suggest(context.Background(), it)
				if err != nil && (errors.Is(err, model.ErrAgentChat) || fai.AgentChatDown(err)) {
					fmt.Fprintf(cmd.OutOrStdout(), "%s  %s\n", it.ID, it.Title)
					if !interactive {
						fmt.Fprintln(cmd.OutOrStdout(), "FoundryAI is down. Run anvil with no arguments to set a priority.")
						continue
					}
					fmt.Fprintln(cmd.OutOrStdout(), "FoundryAI is down. Enter a priority and category.")
					if err := o.saveManual(cmd, a, it.ID); err != nil {
						return err
					}
					continue
				}
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s  %s\n  suggested %s  %s\n  %s\n", it.ID, it.Title, sug.Priority, sug.Category, sug.Reason)
				if a.DryRun {
					continue
				}
				choice := "a"
				if !a.AssumeYes {
					fmt.Fprint(cmd.OutOrStdout(), "Accept [a], override [o], skip [s]? ")
					line, err := readCmdLine(o.In)
					if err != nil {
						return err
					}
					choice = strings.ToLower(strings.TrimSpace(line))
				}
				switch choice {
				case "a", "y", "yes":
					if err := a.SaveTriage(context.Background(), it.ID, sug); err != nil {
						return err
					}
					fmt.Fprintln(cmd.OutOrStdout(), "Saved.")
				case "o":
					if err := o.saveManual(cmd, a, it.ID); err != nil {
						return err
					}
				default:
					fmt.Fprintln(cmd.OutOrStdout(), "Skipped.")
				}
			}
			if n == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "Nothing needs triage.")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "accept every suggestion")
	cmd.Flags().StringVar(&id, "id", "", "triage one id")
	return cmd
}

func (o Options) solveCmd(dir *string, dry *bool) *cobra.Command {
	var yes bool
	var bodyFile string
	cmd := &cobra.Command{
		Use:   "solve <id>",
		Short: "Draft a reply, edit it, and send it after confirmation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := o.build(*dir, *dry, yes)
			if err != nil {
				return err
			}
			it, err := a.Get(context.Background(), args[0])
			if err != nil {
				return err
			}
			if it.Mine {
				fmt.Fprintln(cmd.OutOrStdout(), "This request is from you. No reply was prepared.")
				return nil
			}
			if model.LastCommentIsMine(it) {
				fmt.Fprintln(cmd.OutOrStdout(), "The last comment is yours. No reply was prepared.")
				return nil
			}
			supplied := strings.TrimSpace(bodyFile) != ""
			var body string
			if supplied {
				b, err := os.ReadFile(bodyFile)
				if err != nil {
					return err
				}
				body = string(b)
			} else {
				draft, err := a.Draft(context.Background(), it)
				if err != nil {
					if errors.Is(err, model.ErrCursor) {
						fmt.Fprintln(cmd.OutOrStdout(), cursor.Notice(err, false))
					} else if errors.Is(err, model.ErrAgentChat) {
						fmt.Fprintln(cmd.OutOrStdout(), "FoundryAI can't draft replies from this connection right now. Edit the greeting, then confirm to send.")
					} else {
						fmt.Fprintln(cmd.OutOrStdout(), "Couldn't draft a reply. Starting from a greeting you can edit.")
					}
					if strings.TrimSpace(draft) == "" {
						draft = triage.Holding(it)
					}
				}
				body = draft
			}
			if a.DryRun {
				fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would send this reply to %s\n\n%s\n", it.ID, body)
				return nil
			}
			editorRan := false
			if !supplied || a.Editor != nil || isTerminal(o.In) {
				path, err := editor.WriteDraft(body)
				if err != nil {
					return err
				}
				defer os.Remove(path)
				if a.Editor != nil {
					editorRan = true
					if err := a.Editor(path); err != nil {
						return err
					}
				} else if isTerminal(o.In) {
					editorRan = true
					ec, err := editor.Command(path)
					if err != nil {
						return err
					}
					ec.Stdin, ec.Stdout, ec.Stderr = os.Stdin, os.Stdout, os.Stderr
					if err := ec.Run(); err != nil {
						return err
					}
				}
				body, err = editor.ReadDraft(path)
				if err != nil {
					return err
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s\n\n", strings.TrimRight(body, "\n"))
			// A pipe, including Git Bash mintty, is not a terminal. An unseen
			// AI draft is not sent from there, even with --yes.
			if !editorRan && !isTerminal(o.In) {
				if !supplied {
					fmt.Fprintln(cmd.OutOrStdout(), "Not sent. Stdin is not a terminal, so an unseen draft was not sent. Pass --body-file and --yes.")
					return nil
				}
				if !a.AssumeYes {
					fmt.Fprintln(cmd.OutOrStdout(), "Not sent. Pass --yes to send the reply in --body-file.")
					return nil
				}
			}
			if !a.AssumeYes {
				ok, err := a.Confirm("Send this reply? [y/N] ")
				if err != nil {
					return err
				}
				if !ok {
					fmt.Fprintln(cmd.OutOrStdout(), "Not sent.")
					return nil
				}
			}
			if err := a.Send(context.Background(), it, body); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Sent the reply to %s.\n", it.ID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "send the reply without the y/N prompt")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "send this file instead of an unseen AI draft")
	return cmd
}

func (o Options) saveManual(cmd *cobra.Command, a *app.App, id string) error {
	if a.DryRun {
		fmt.Fprintln(cmd.OutOrStdout(), "dry-run: would save a manual priority.")
		return nil
	}
	fmt.Fprint(cmd.OutOrStdout(), "priority [P1 P2 P3 P4]: ")
	pri, err := readCmdLine(o.In)
	if err != nil {
		return err
	}
	fmt.Fprint(cmd.OutOrStdout(), "category: ")
	cat, err := readCmdLine(o.In)
	if err != nil {
		return err
	}
	over := model.NormalizeSuggestion(model.Suggestion{Priority: pri, Category: cat, Reason: "override"})
	if err := a.SaveTriage(context.Background(), id, over); err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Saved.")
	return nil
}

func (o Options) statusCmd(dir *string, dry *bool) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "status <id> <pending|needs-revision|completed>",
		Short: "Set local status and optionally update the source",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := model.ParseStatus(args[1])
			if err != nil {
				return err
			}
			a, err := o.build(*dir, *dry, yes)
			if err != nil {
				return err
			}
			if a.DryRun {
				fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would set %s to %s\n", args[0], st)
				return nil
			}
			it, err := a.Get(context.Background(), args[0])
			if err != nil {
				return err
			}
			remote := a.AssumeYes
			if !remote {
				ok, err := a.Confirm("Also update the source? [y/N] ")
				if err != nil {
					return err
				}
				remote = ok
			}
			err = a.SetStatus(context.Background(), it, st, remote)
			switch {
			case err == nil && remote:
				fmt.Fprintf(cmd.OutOrStdout(), "Saved %s and updated %s.\n", st, it.Source)
			case err == nil:
				fmt.Fprintf(cmd.OutOrStdout(), "Saved %s locally. Left the source unchanged.\n", st)
			case errors.Is(err, sources.ErrRemoteUnsupported):
				fmt.Fprintln(cmd.OutOrStdout(), "Saved locally. This source has no remote status.")
			default:
				return err
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "also update the source")
	return cmd
}

func (o Options) askCmd(dir *string, dry *bool) *cobra.Command {
	return &cobra.Command{
		Use:   "ask [question]",
		Short: "Ask Cursor a general question. Nothing is sent to a source",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			q := strings.TrimSpace(strings.Join(args, " "))
			if q == "" {
				return errors.New("ask needs a question")
			}
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			text, err := a.Ask(context.Background(), q)
			if text != "" {
				fmt.Fprintln(cmd.OutOrStdout(), text)
			}
			return err
		},
	}
}

func (o Options) doctorCmd(dir *string, dry *bool) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the FoundryAI token, whoami, tools/list, and the Cursor CLI",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			text, err := a.Doctor(context.Background())
			fmt.Fprint(cmd.OutOrStdout(), text)
			return err
		},
	}
}

func (o Options) authCmd(dir *string, dry *bool) *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Store or remove the FoundryAI token"}
	cmd.AddCommand(&cobra.Command{
		Use:   "login",
		Short: "Save a personal access token in the OS credential store",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			var pw string
			if o.Password != nil {
				pw, err = o.Password()
			} else {
				pw, err = readSecret(o.In, cmd.OutOrStdout())
			}
			if err != nil {
				return err
			}
			if a.DryRun {
				fmt.Fprintln(cmd.OutOrStdout(), "dry-run: would store the FoundryAI token.")
				return nil
			}
			if err := a.SaveToken(pw); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Stored the FoundryAI token in the OS credential store (anvil:fai-token).")
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "logout",
		Short: "Remove the token from the OS credential store",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := o.build(*dir, *dry, false)
			if err != nil {
				return err
			}
			if a.DryRun {
				fmt.Fprintln(cmd.OutOrStdout(), "dry-run: would remove the FoundryAI token.")
				return nil
			}
			if err := a.DeleteToken(); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Removed the token from the OS credential store.")
			return nil
		},
	})
	return cmd
}

func printItem(w io.Writer, it model.Item, now time.Time) {
	fmt.Fprintf(w, "id:        %s\n", it.ID)
	fmt.Fprintf(w, "source:    %s\n", it.Source)
	fmt.Fprintf(w, "title:     %s\n", it.Title)
	fmt.Fprintf(w, "requester: %s\n", dash(it.Requester))
	fmt.Fprintf(w, "age:       %s\n", model.Age(it.CreatedAt, now))
	fmt.Fprintf(w, "priority:  %s\n", dash(it.Priority))
	fmt.Fprintf(w, "category:  %s\n", dash(it.Category))
	fmt.Fprintf(w, "status:    %s\n", it.Status)
	if it.NativeStatus != "" {
		fmt.Fprintf(w, "native:    %s\n", it.NativeStatus)
	}
	if it.URL != "" {
		fmt.Fprintf(w, "url:       %s\n", it.URL)
	}
	fmt.Fprintf(w, "\n%s\n", it.Body)
	fmt.Fprintln(w, "\n-- thread --")
	if len(it.Thread) == 0 {
		fmt.Fprintln(w, "(no messages)")
		return
	}
	for _, n := range it.Thread {
		when := ""
		if !n.At.IsZero() {
			when = n.At.UTC().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "[%s] %s\n%s\n\n", when, n.Author, n.Body)
	}
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// isTerminal is false for a pipe. Git Bash mintty on Windows presents stdin
// as a pipe, so it is not treated as a console.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func readCmdLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if buf[0] == '\n' {
				break
			}
			b.WriteByte(buf[0])
		}
		if err != nil {
			if b.Len() > 0 {
				return strings.TrimRight(b.String(), "\r"), nil
			}
			return "", err
		}
	}
	return strings.TrimRight(b.String(), "\r"), nil
}

func readSecret(in io.Reader, out io.Writer) (string, error) {
	f, ok := in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return "", fmt.Errorf("auth login needs an interactive terminal; set %s for this session", secrets.EnvVar)
	}
	fmt.Fprint(out, "FoundryAI personal access token: ")
	pw, err := term.ReadPassword(int(f.Fd()))
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	return string(pw), nil
}
