package cmd

import (
	"errors"
	"fmt"
	"gnote/config"
	"io/fs"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type TicketArgs struct {
	Ticket   string
	Tag      string
	Link     string
	Estimate int
}

type noteFrontMatter struct {
	ID      string   `yaml:"id"`
	Aliases []string `yaml:"aliases"`
	Tags    []string `yaml:"tags"`
	Link    string   `yaml:"link"`
}

// FrontMatter renders the YAML header of the ticket's main note.
func (t TicketArgs) FrontMatter() (string, error) {
	header := noteFrontMatter{ID: t.Ticket, Aliases: []string{}, Tags: []string{}}
	if strings.TrimSpace(t.Link) != "" {
		header.Tags = []string{t.Tag}
		header.Link = fmt.Sprintf("[[%s]]", t.Link)
	}
	encoded, err := yaml.Marshal(header)
	return string(encoded), err
}

// UserInputCollector interface
type UserInputCollector interface {
	Collect() (TicketArgs, error)
}

func newTicketArgs(ticket, link string, estimate int) TicketArgs {
	tag := strings.ReplaceAll(link, " ", "_")
	return TicketArgs{Ticket: ticket, Tag: tag, Link: link, Estimate: estimate}
}

// FlagInputCollector takes ticket details from command line flags
type FlagInputCollector struct {
	Ticket string
	Tag    string
}

func (f *FlagInputCollector) Collect() (TicketArgs, error) {
	return newTicketArgs(f.Ticket, f.Tag, 0), nil
}

// HuhInputCollector concrete implementation
type HuhInputCollector struct{}

func (h *HuhInputCollector) Collect() (TicketArgs, error) {
	var (
		ticket   string
		link     string
		estimate int
	)
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("What is the ticket number?").
				Value(&ticket),
			huh.NewInput().
				Title("What Tag should this ticket use?").
				Value(&link),
			huh.NewSelect[int]().
				Title("How much work will this take?").
				Options(
					huh.NewOption("None", 0),
					huh.NewOption("A little", 1),
					huh.NewOption("A lot", 3),
				).
				Value(&estimate),
		),
	)
	err := form.Run()
	if err != nil {
		return TicketArgs{}, err
	}
	return newTicketArgs(ticket, link, estimate), nil
}

// FileGenerator interface
type FileGenerator interface {
	Generate(ticketArgs TicketArgs, cfg *config.Config) error
}

type TemplateInfo struct {
	template *template.Template
}

// TodoFileGenerator concrete implementation
type TodoFileGenerator struct{ TemplateInfo }

func (g *TodoFileGenerator) Generate(ticketArgs TicketArgs, cfg *config.Config) error {
	projectPath := fmt.Sprintf("%s/%s/%s", cfg.VaultPath, cfg.ProjectsPath, ticketArgs.Ticket)
	todoPath := fmt.Sprintf("%s/TODO.md", projectPath)
	return writeProjectFile(g.template, ticketArgs, todoPath)
}

// DescFileGenerator concrete implementation
type DescFileGenerator struct{ TemplateInfo }

func (g *DescFileGenerator) Generate(ticketArgs TicketArgs, cfg *config.Config) error {
	projectPath := fmt.Sprintf("%s/%s/%s", cfg.VaultPath, cfg.ProjectsPath, ticketArgs.Ticket)
	descPath := fmt.Sprintf("%s/%s.md", projectPath, ticketArgs.Ticket)
	return writeProjectFile(g.template, ticketArgs, descPath)
}

// DescFileGenerator concrete implementation
type InvestigationFileGenerator struct{ TemplateInfo }

func (g *InvestigationFileGenerator) Generate(ticketArgs TicketArgs, cfg *config.Config) error {
	projectPath := fmt.Sprintf("%s/%s/%s", cfg.VaultPath, cfg.ProjectsPath, ticketArgs.Ticket)
	investigationPath := fmt.Sprintf("%s/Investigation.md", projectPath)
	return writeProjectFile(g.template, ticketArgs, investigationPath)
}

// DescFileGenerator concrete implementation
type EstimateFileGenerator struct{ TemplateInfo }

func (g *EstimateFileGenerator) Generate(ticketArgs TicketArgs, cfg *config.Config) error {
	timeNow := time.Now()
	dueDate := timeNow.AddDate(0, 0, ticketArgs.Estimate)
	formattedDueDate := fmt.Sprintf("%s, %d %s %d\n", dueDate.Weekday(), dueDate.Day(), dueDate.Month().String(), dueDate.Year())
	projectPath := fmt.Sprintf("%s/%s/%s", cfg.VaultPath, cfg.ProjectsPath, ticketArgs.Ticket)
	estimatePath := fmt.Sprintf("%s/%s.md", projectPath, strings.TrimRight(formattedDueDate, " \t\n"))
	return writeProjectFile(g.template, ticketArgs, estimatePath)
}

// ProjectCreator struct
type ProjectCreator struct {
	cfg            *config.Config
	fileGenerators []FileGenerator
}

func NewProjectCreator(cfg *config.Config, fileGenerators []FileGenerator) *ProjectCreator {
	return &ProjectCreator{cfg: cfg, fileGenerators: fileGenerators}
}

// CreateProject creates the ticket's folder and files and returns the folder path.
func (pc *ProjectCreator) CreateProject(ticketArgs TicketArgs) (string, error) {
	if err := validateTicketName(ticketArgs.Ticket); err != nil {
		return "", err
	}

	projectPath := fmt.Sprintf("%s/%s/%s", pc.cfg.VaultPath, pc.cfg.ProjectsPath, ticketArgs.Ticket)
	if err := createProjectFolder(projectPath); err != nil {
		return "", err
	}

	for _, generator := range pc.fileGenerators {
		if err := generator.Generate(ticketArgs, pc.cfg); err != nil {
			return "", fmt.Errorf("creating project files: %w", err)
		}
	}

	return projectPath, nil
}

// validateTicketName rejects names that cannot hold a ticket folder and its files.
func validateTicketName(ticket string) error {
	switch {
	case strings.TrimSpace(ticket) == "":
		return errors.New("ticket must not be empty")
	case ticket == "." || ticket == "..":
		return fmt.Errorf("ticket must not be %q", ticket)
	case strings.ContainsAny(ticket, `/\`):
		return fmt.Errorf("ticket %q must not contain a path separator", ticket)
	case strings.EqualFold(ticket, "TODO") || strings.EqualFold(ticket, "Investigation"):
		return fmt.Errorf("ticket %q is reserved: its note would collide with a generated file", ticket)
	}
	return nil
}

func chooseCollector(cmd *cobra.Command, fromFlags, fromForm UserInputCollector) (UserInputCollector, error) {
	switch {
	case cmd.Flags().Changed("ticket"):
		return fromFlags, nil
	case cmd.Flags().Changed("tag"):
		return nil, errors.New("--tag requires --ticket")
	default:
		return fromForm, nil
	}
}

func newTicketCmd(formCollector UserInputCollector) *cobra.Command {
	flagCollector := &FlagInputCollector{}
	command := &cobra.Command{
		Use:   "ticket",
		Short: "Create a new project folder populated with default files",
		Long: `Create a project folder in your projects directory containing:
  1. <ticket>.md, the ticket description
  2. TODO.md
  3. Investigation.md

Without flags, an interactive form asks for the details. With --ticket, the
folder is created without prompting; --tag is optional.

The ticket is used as the folder name, so it cannot contain "/" or "\", and
it cannot be "TODO" or "Investigation" (any case), which name generated files.
The tag is used as typed for the link, with spaces replaced by underscores
for the tag. On success the path of the new folder is printed. An existing
folder is never changed.`,
		Example: `  gnote ticket
  gnote ticket --ticket "ABC-123 Short title" --tag "My Tag"`,
		// Rejects the leftover words of an unquoted --ticket value.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Errors from here on are not usage mistakes.
			cmd.SilenceUsage = true

			collector, err := chooseCollector(cmd, flagCollector, formCollector)
			if err != nil {
				return err
			}
			cfg, err := config.ReadConfig()
			if err != nil {
				return fmt.Errorf("reading config: %w", err)
			}
			ticketArgs, err := collector.Collect()
			if err != nil {
				return fmt.Errorf("collecting ticket details: %w", err)
			}

			todoGenerator := &TodoFileGenerator{TemplateInfo{todoTemplate()}}
			descGenerator := &DescFileGenerator{TemplateInfo{descTemplate()}}
			// estimateGenerator := &EstimateFileGenerator{TemplateInfo{estimateTemplate()}}
			investigationGenerator := &InvestigationFileGenerator{TemplateInfo{investigationTemplate()}}

			creator := NewProjectCreator(cfg, []FileGenerator{descGenerator, todoGenerator, investigationGenerator})

			projectPath, err := creator.CreateProject(ticketArgs)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), projectPath); err != nil {
				return fmt.Errorf("printing project path: %w", err)
			}
			return nil
		},
	}
	command.Flags().StringVar(&flagCollector.Ticket, "ticket", "", "ticket name, used as the folder name; skips the form")
	command.Flags().StringVar(&flagCollector.Tag, "tag", "", "tag and link for the ticket (requires --ticket)")
	return command
}

func init() {
	rootCmd.AddCommand(newTicketCmd(&HuhInputCollector{}))
}

func investigationTemplate() *template.Template {
	const tmpl = `# [[{{.Ticket}}]] - Investigation

## What is the problem you are trying to solve? (5Why)

## Related Code (filenames, or snippets)

## Which docs have you consulted?

## Describe this change from First Principals

### Core Components

### Key Considerations

`
	return template.Must(template.New("DescTemplate").Parse(tmpl))
}

func estimateTemplate() *template.Template {
	const tmpl = `# [[{{.Ticket}}]] - Estimate: {{.Estimate}}/3

## If this ticket was not completed by the date estimated, please describe why.

### Were there interruptions?:

### Was there something that you did not understand?: 

### Does the code require a refactor before continuing?: 

### Do you need help from another team member?: 

`
	return template.Must(template.New("DescTemplate").Parse(tmpl))
}

func descTemplate() *template.Template {
	const tmpl = `---
{{.FrontMatter}}---

# [[{{.Ticket}}]]

## Branch

gb/your-branch-name-here

## Description

`
	return template.Must(template.New("DescTemplate").Parse(tmpl))
}

func todoTemplate() *template.Template {
	const todoTemplate = `# [[{{.Ticket}}]] - TODO

## TODO

  - [ ] Describe work to be done
  - [ ] Investigate
  - [ ] Make a feature branch

`
	return template.Must(template.New("TodoTemplate").Parse(todoTemplate))
}

func writeProjectFile(ticketT *template.Template, ticketArgs TicketArgs, fpath string) error {
	_, err := os.Stat(fpath)
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	file, err := os.Create(fpath)
	if err != nil {
		return err
	}
	return errors.Join(ticketT.Execute(file, ticketArgs), file.Close())
}

func createProjectFolder(projectPath string) error {
	err := os.Mkdir(projectPath, os.ModePerm)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("project already exists, nothing changed: %s", projectPath)
	}
	return err
}
