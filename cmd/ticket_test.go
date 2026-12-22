package cmd

import (
	"bytes"
	"errors"
	"gnote/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeForm struct {
	ticketArgs TicketArgs
	err        error
	calls      int
}

func (f *fakeForm) Collect() (TicketArgs, error) {
	f.calls++
	return f.ticketArgs, f.err
}

type ticketResult struct {
	stdout string
	stderr string
	err    error
}

// useTempVault points config at a throwaway vault and returns its projects folder.
func useTempVault(t *testing.T) string {
	t.Helper()
	cfg := &config.Config{VaultPath: t.TempDir(), ProjectsPath: "projects"}
	projects := filepath.Join(cfg.VaultPath, cfg.ProjectsPath)
	if err := os.Mkdir(projects, 0o755); err != nil {
		t.Fatal(err)
	}
	mockConfig(t, func() (*config.Config, error) { return cfg, nil })
	return projects
}

func mockConfig(t *testing.T, mock func() (*config.Config, error)) {
	t.Helper()
	previous := config.ReadConfigMock
	config.ReadConfigMock = mock
	t.Cleanup(func() { config.ReadConfigMock = previous })
}

func runTicket(form UserInputCollector, args ...string) ticketResult {
	var stdout, stderr bytes.Buffer
	command := newTicketCmd(form)
	command.SetOut(&stdout)
	command.SetErr(&stderr)
	// Cobra reads os.Args when given a nil slice.
	command.SetArgs(append([]string{}, args...))
	err := command.Execute()
	return ticketResult{stdout.String(), stderr.String(), err}
}

func fileNames(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func assertFailedOnce(t *testing.T, result ticketResult, message string) {
	t.Helper()
	if result.err == nil {
		t.Fatalf("expected an error containing %q", message)
	}
	if count := strings.Count(result.stderr, message); count != 1 {
		t.Errorf("expected %q once on stderr, got %d in %q", message, count, result.stderr)
	}
	if result.stdout != "" {
		t.Errorf("expected nothing on stdout, got %q", result.stdout)
	}
}

func TestTicketRejectsNamesThatAreNotASingleFolder(t *testing.T) {
	for _, ticket := range []string{"", "   ", ".", "..", "ABC/123", `ABC\123`, "../ABC-123"} {
		t.Run(ticket, func(t *testing.T) {
			projects := useTempVault(t)

			result := runTicket(&fakeForm{ticketArgs: TicketArgs{Ticket: ticket}})

			assertFailedOnce(t, result, "ticket")
			if names := fileNames(t, projects); len(names) != 0 {
				t.Errorf("expected nothing to be created, got %v", names)
			}
		})
	}
}

func TestTicketLeavesExistingFolderUntouched(t *testing.T) {
	projects := useTempVault(t)
	existing := filepath.Join(projects, "ABC-123")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(existing, "TODO.md")
	if err := os.WriteFile(notes, []byte("my notes"), 0o644); err != nil {
		t.Fatal(err)
	}

	result := runTicket(&fakeForm{ticketArgs: TicketArgs{Ticket: "ABC-123"}})

	assertFailedOnce(t, result, "already exists")
	if names := fileNames(t, existing); len(names) != 1 {
		t.Errorf("expected only the original file, got %v", names)
	}
	if content, _ := os.ReadFile(notes); string(content) != "my notes" {
		t.Errorf("expected original content, got %q", content)
	}
}

func TestTicketReportsRuntimeFailuresWithoutUsage(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(t *testing.T) UserInputCollector
		message string
	}{
		{
			name: "config cannot be read",
			arrange: func(t *testing.T) UserInputCollector {
				mockConfig(t, func() (*config.Config, error) { return nil, errors.New("no config") })
				return &fakeForm{}
			},
			message: "no config",
		},
		{
			name: "form fails",
			arrange: func(t *testing.T) UserInputCollector {
				useTempVault(t)
				return &fakeForm{err: errors.New("form aborted")}
			},
			message: "form aborted",
		},
		{
			name: "file cannot be created",
			arrange: func(t *testing.T) UserInputCollector {
				useTempVault(t)
				// Fits the 255 byte name limit as a folder, but not once ".md" is added.
				return &fakeForm{ticketArgs: TicketArgs{Ticket: strings.Repeat("a", 253)}}
			},
			message: "creating project files",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := runTicket(tc.arrange(t))

			assertFailedOnce(t, result, tc.message)
			if strings.Contains(result.stderr, "Usage:") {
				t.Errorf("expected no usage text, got %q", result.stderr)
			}
		})
	}
}
