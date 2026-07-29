package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"gnote/config"
	"os/exec"

	"github.com/spf13/cobra"
)

type DayArgs struct {
	Day                  string
	ShowTimesheet        bool
	ShowWorkingWednesday bool
	ShowExpenseTodo      bool
	YesterdayGoals       string
}

type Editor interface {
	OpenFile(string) error
}

type NvimEditor struct{}

func (n NvimEditor) OpenFile(filePath string) error {
	vim := exec.Command("zsh", "-c", fmt.Sprintf("nvim %s", filePath))
	vim.Stdin = os.Stdin
	vim.Stdout = os.Stdout
	vim.Stderr = os.Stderr
	err := vim.Start()
	if err != nil {
		return fmt.Errorf("Vim failed to start correctly: %w", err)
	}
	err = vim.Wait()
	if err != nil {
		return fmt.Errorf("Vim failed to exit correctly: %w", err)
	}
	return nil
}

var dayCmd = &cobra.Command{
	Use:   "day",
	Short: "Create a new DevLog for the current day.",
	Run: func(cmd *cobra.Command, args []string) {
		timeNow := time.Now()

		cfg, err := config.ReadConfig()
		if err != nil {
			fmt.Printf("Failed to read config: %s\n", err)
			os.Exit(1)
		}

		yesterdayGoals := readYesterdayGoals(cfg, timeNow)
		dayArgs := buildDayArgs(timeNow, yesterdayGoals)

		filePath, err := createDayFile(dayArgs, timeNow)
		if err != nil {
			fmt.Printf("Failed to create day file: %s\n", err)
			os.Exit(1)
		}

		editor := NvimEditor{}
		if err := editor.OpenFile(filePath); err != nil {
			fmt.Printf("Failed to open file in editor: %s\n", err)
			os.Exit(1)
		}
	},
}

func buildDayArgs(timeNow time.Time, yesterdayGoals string) DayArgs {
	formattedDay := fmt.Sprintf("%s, %d %s %d\n", timeNow.Weekday(), timeNow.Day(), timeNow.Month().String(), timeNow.Year())
	showTimesheet := timeNow.Weekday() == time.Friday
	showWorkingWednesday := timeNow.Weekday() == time.Wednesday
	showExpenseTodo := isLastWeekdayOfMonth(timeNow)
	return DayArgs{
		Day:                  formattedDay,
		ShowTimesheet:        showTimesheet,
		ShowWorkingWednesday: showWorkingWednesday,
		ShowExpenseTodo:      showExpenseTodo,
		YesterdayGoals:       yesterdayGoals,
	}
}

// dayFilePath computes the path to a day's note file, organized into the
// configured vault's year/quarter subfolder.
func dayFilePath(cfg *config.Config, t time.Time) string {
	quarterFolder := fmt.Sprintf("%d_Q%d", t.Year(), getQuarter(t))
	folderPath := filepath.Join(cfg.VaultPath, cfg.DayPath, quarterFolder)
	return filepath.Join(folderPath, fmt.Sprintf("%d-%d-%d.md", t.Month(), t.Day(), t.Year()))
}

// readYesterdayGoals looks up the previous business day's note and pulls out
// its "What do you want to accomplish today?" list so it can be carried
// forward. Returns "" if that note doesn't exist or has no such section.
func readYesterdayGoals(cfg *config.Config, timeNow time.Time) string {
	prevDay := previousBusinessDay(timeNow)
	filePath := dayFilePath(cfg, prevDay)

	content, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}

	return extractSection(string(content), "## What do you want to accomplish today?")
}

func createDayFile(args DayArgs, timeNow time.Time) (string, error) {
	cfg, err := config.ReadConfig()
	if err != nil {
		return "", err
	}

	filePath := dayFilePath(cfg, timeNow)
	folderPath := filepath.Dir(filePath)

	// Create the folder if it doesn't exist
	if err := os.MkdirAll(folderPath, 0755); err != nil {
		return "", err
	}

	_, err = os.Stat(filePath)
	if err == nil {
		// File exists, don't overwrite
		return filePath, nil
	}

	// I'm expecting a file-does-not-exist error; If its not that kind of error lets raise it up the stack
	if !os.IsNotExist(err) {
		return "", err
	}

	file, err := os.Create(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	newDayT := newDayTemplate()
	err = newDayT.Execute(file, args)
	if err != nil {
		return "", err
	}

	return filePath, nil
}

func getQuarter(date time.Time) int {
	month := date.Month()
	switch {
	case month >= time.January && month <= time.March:
		return 1
	case month >= time.April && month <= time.June:
		return 2
	case month >= time.July && month <= time.September:
		return 3
	case month >= time.October && month <= time.December:
		return 4
	default:
		return 0 // Should never happen
	}
}

// previousBusinessDay walks back one calendar day from t, then continues
// walking back over any Saturday/Sunday so it always lands on a weekday.
func previousBusinessDay(t time.Time) time.Time {
	prev := t.AddDate(0, 0, -1)
	for prev.Weekday() == time.Saturday || prev.Weekday() == time.Sunday {
		prev = prev.AddDate(0, 0, -1)
	}
	return prev
}

// extractSection returns the trimmed block of lines found under the given
// markdown heading (matched exactly, after trimming whitespace), stopping at
// the next "## " heading or end of file. Returns "" if the heading isn't found.
func extractSection(content string, heading string) string {
	lines := strings.Split(content, "\n")

	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return ""
	}

	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			end = i
			break
		}
	}

	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

func isLastWeekdayOfMonth(date time.Time) bool {
	// Get the last day of the month
	// Using the zeroth day trick to get the last day of month
	lastDay := time.Date(date.Year(), date.Month()+1, 0, 0, 0, 0, 0, date.Location())

	// Check if the given date is one of the last weekdays of the month
	for i := 0; i < 7; i++ {
		currentDay := lastDay.AddDate(0, 0, -i)
		// Only consider weekdays (Monday to Friday)
		if currentDay.Weekday() >= time.Monday && currentDay.Weekday() <= time.Friday {
			if currentDay.Weekday() == date.Weekday() &&
				currentDay.Year() == date.Year() &&
				currentDay.Month() == date.Month() &&
				currentDay.Day() == date.Day() {
				return true
			}
		}
	}

	return false
}

func init() {
	rootCmd.AddCommand(dayCmd)
}

func newDayTemplate() *template.Template {
	const newDayTemplate = `# {{.Day}}

## Morning Checklist

- [ ] check email
- [ ] check calendar
- [ ] check Slack
- [ ] check home todo
{{- if .ShowTimesheet }}
- [ ] time sheet
{{-  end }}
{{- if .ShowWorkingWednesday}}
- [ ] Surfing?
- [ ] working Wednesday
- [ ] dusting
- [ ] water plants
{{-  end }}
{{- if .ShowExpenseTodo}}
- [ ] WFH expenses in Concur
{{-  end }}

## Yesterday's goals
{{- if .YesterdayGoals }}

{{.YesterdayGoals}}
{{- end }}

## What do you want to accomplish today?

- [ ]
`

	return template.Must(template.New("newDayTemplate").Parse(newDayTemplate))
}
