package cmd

import (
	"bytes"
	"errors"
	"gnote/config"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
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

func assertTicketFiles(t *testing.T, folder, ticket string) {
	t.Helper()
	want := []string{ticket + ".md", "Investigation.md", "TODO.md"}
	slices.Sort(want)
	if got := fileNames(t, folder); !slices.Equal(got, want) {
		t.Errorf("expected files %v, got %v", want, got)
	}
}

// readNote splits a ticket's main note into its parsed YAML header and its body.
func readNote(t *testing.T, folder, ticket string) (map[string]any, string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, ticket+".md"))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(content), "---\n", 3)
	if len(parts) != 3 {
		t.Fatalf("expected front matter in %q", content)
	}
	header := map[string]any{}
	if err := yaml.Unmarshal([]byte(parts[1]), &header); err != nil {
		t.Fatalf("invalid front matter %q: %v", parts[1], err)
	}
	return header, parts[2]
}

func TestTicketFlagsCreateProjectWithoutPrompting(t *testing.T) {
	testCases := []struct {
		name   string
		ticket string
		tag    []string
		tags   []any
		link   string
	}{
		{
			name:   "with a tag",
			ticket: "ABC-123 Short title",
			tag:    []string{"--tag", "My Tag"},
			tags:   []any{"My_Tag"},
			link:   "[[My Tag]]",
		},
		{
			name:   "without a tag",
			ticket: "ABC-123 Short title",
			tags:   []any{},
			link:   "",
		},
		{
			name:   "colon in ticket, apostrophe in tag",
			ticket: "ABC-1 Fix: crash",
			tag:    []string{"--tag", "O'Brien"},
			tags:   []any{"O'Brien"},
			link:   "[[O'Brien]]",
		},
		{
			name:   "hash in ticket, quotes in tag",
			ticket: "ABC-2 Fix #42",
			tag:    []string{"--tag", `team "A"`},
			tags:   []any{`team_"A"`},
			link:   `[[team "A"]]`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			folder := filepath.Join(useTempVault(t), tc.ticket)
			form := &fakeForm{}

			result := runTicket(form, append([]string{"--ticket", tc.ticket}, tc.tag...)...)

			if result.err != nil {
				t.Fatal(result.err)
			}
			if form.calls != 0 {
				t.Error("expected no prompt")
			}
			if result.stdout != folder+"\n" {
				t.Errorf("expected folder path on stdout, got %q", result.stdout)
			}
			assertTicketFiles(t, folder, tc.ticket)

			header, body := readNote(t, folder, tc.ticket)
			want := map[string]any{"id": tc.ticket, "aliases": []any{}, "tags": tc.tags, "link": tc.link}
			if !reflect.DeepEqual(header, want) {
				t.Errorf("expected front matter %#v, got %#v", want, header)
			}
			if heading := "# [[" + tc.ticket + "]]\n"; !strings.Contains(body, heading) {
				t.Errorf("expected %q in %q", heading, body)
			}
		})
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestTicketFailsWhenThePathCannotBePrinted(t *testing.T) {
	useTempVault(t)
	command := newTicketCmd(&fakeForm{})
	command.SetOut(brokenWriter{})
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{"--ticket", "ABC-123"})

	err := command.Execute()

	if err == nil || !strings.Contains(err.Error(), "broken pipe") {
		t.Errorf("expected the write error, got %v", err)
	}
}

func TestTicketWithoutFlagsUsesTheForm(t *testing.T) {
	folder := filepath.Join(useTempVault(t), "ABC-123")
	form := &fakeForm{ticketArgs: TicketArgs{Ticket: "ABC-123"}}

	result := runTicket(form)

	if result.err != nil {
		t.Fatal(result.err)
	}
	if form.calls != 1 {
		t.Errorf("expected the form once, got %d", form.calls)
	}
	assertTicketFiles(t, folder, "ABC-123")
}

func TestTicketRejectsBadFlagsWithoutPrompting(t *testing.T) {
	testCases := []struct {
		name    string
		args    []string
		message string
	}{
		{"empty ticket", []string{"--ticket", ""}, "must not be empty"},
		{"blank ticket", []string{"--ticket", "  "}, "must not be empty"},
		{"path in ticket", []string{"--ticket", "ABC/123"}, "path separator"},
		{"tag alone", []string{"--tag", "My Tag"}, "--tag requires --ticket"},
		{"unquoted title", []string{"--ticket", "ABC-123", "Short", "title"}, "unknown command"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			projects := useTempVault(t)
			form := &fakeForm{ticketArgs: TicketArgs{Ticket: "ABC-123"}}

			result := runTicket(form, tc.args...)

			if result.err == nil || !strings.Contains(result.err.Error(), tc.message) {
				t.Errorf("expected error containing %q, got %v", tc.message, result.err)
			}
			if form.calls != 0 {
				t.Error("expected no fallback to the form")
			}
			if names := fileNames(t, projects); len(names) != 0 {
				t.Errorf("expected nothing to be created, got %v", names)
			}
		})
	}
}

func TestTicketRejectsUnusableNames(t *testing.T) {
	testCases := []struct {
		ticket  string
		message string
	}{
		{"", "must not be empty"},
		{"   ", "must not be empty"},
		{".", "must not be"},
		{"..", "must not be"},
		{"ABC/123", "path separator"},
		{`ABC\123`, "path separator"},
		{"../ABC-123", "path separator"},
		{"TODO", "is reserved"},
		{"todo", "is reserved"},
		{"Investigation", "is reserved"},
		{"INVESTIGATION", "is reserved"},
	}

	for _, tc := range testCases {
		t.Run(tc.ticket, func(t *testing.T) {
			projects := useTempVault(t)

			result := runTicket(&fakeForm{ticketArgs: TicketArgs{Ticket: tc.ticket}})

			assertFailedOnce(t, result, tc.message)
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
			name: "file path cannot be checked",
			arrange: func(t *testing.T) UserInputCollector {
				useTempVault(t)
				// Fits the 255 byte name limit as a folder, but not once ".md" is added.
				return &fakeForm{ticketArgs: TicketArgs{Ticket: strings.Repeat("a", 253)}}
			},
			message: "creating project files: stat ",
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
