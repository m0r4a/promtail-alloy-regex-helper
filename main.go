package main

import (
	"bufio"
	"fmt"
	"io"
	"math/rand"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/chzyer/readline"
)

type Pattern struct {
	Expression string
	Regex      *regexp.Regexp
	Name       string
	Samples    []string
}

type Stats struct {
	TotalLines    int
	MatchedLines  int
	UnmatchedIdxs []int
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: promtail-tester <log-file>")
		fmt.Fprintln(os.Stderr, "example: promtail-tester /var/log/app.log")
		os.Exit(1)
	}

	logFile := os.Args[1]
	lines, err := readLines(logFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: failed to read file: %v\n", err)
		os.Exit(1)
	}

	if len(lines) == 0 {
		fmt.Fprintln(os.Stderr, "error: log file is empty")
		os.Exit(1)
	}

	fmt.Printf("loaded %d lines from %s\n", len(lines), logFile)
	rand.Seed(time.Now().UnixNano())

	rl, err := readline.New("> ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: failed to initialize readline: %v\n", err)
		os.Exit(1)
	}
	defer rl.Close()

	// State
	var patterns []Pattern
	stats := &Stats{TotalLines: len(lines)}
	updateStats(lines, patterns, stats)
	currentLine := getNextUnmatchedLine(stats)
	previousCoverage := 0.0

	// Main loop
	for {
		clearScreen()
		showStats(stats, patterns)

		// Check if we just reached 100% coverage
		currentCoverage := float64(stats.MatchedLines) / float64(stats.TotalLines) * 100
		if currentCoverage == 100.0 && previousCoverage < 100.0 {
			fmt.Println("\n🎉 100% COVERAGE ACHIEVED!")
			fmt.Println("generating final report...")
			time.Sleep(2 * time.Second)
			generateReport(lines, patterns, rl)
			previousCoverage = currentCoverage
		}

		if currentLine >= 0 {
			showLine(lines[currentLine], currentLine+1, len(lines))
		}

		fmt.Println("\ncommands: [pattern] | next | scan | report | delete | clear | help | quit")
		rl.SetPrompt("> ")

		input, err := rl.Readline()
		if err == io.EOF {
			return
		}
		if err != nil {
			continue
		}

		input = strings.TrimSpace(input)

		switch {
		case input == "n" || input == "next":
			currentLine = getNextUnmatchedLine(stats)
			if currentLine < 0 {
				fmt.Println("\ninfo: all lines matched - 100% coverage!")
				time.Sleep(2 * time.Second)
			}

		case input == "s" || input == "scan":
			scanAllLines(lines, patterns)

		case input == "r" || input == "report":
			generateReport(lines, patterns, rl)

		case input == "c" || input == "clear":
			patterns = []Pattern{}
			updateStats(lines, patterns, stats)
			currentLine = getNextUnmatchedLine(stats)
			previousCoverage = 0.0
			fmt.Println("cleared all patterns")
			time.Sleep(1 * time.Second)

		case input == "d" || input == "delete":
			patterns = deletePattern(patterns, rl)
			updateStats(lines, patterns, stats)
			currentLine = getNextUnmatchedLine(stats)
			previousCoverage = float64(stats.MatchedLines) / float64(stats.TotalLines) * 100

		case input == "h" || input == "help":
			showHelp()
			waitForEnter(rl)

		case input == "q" || input == "quit" || input == "exit":
			return

		case input == "":
			continue

		default:
			// Try to add as pattern
			if currentLine < 0 {
				fmt.Println("error: no line to test against - use 'next' first")
				time.Sleep(2 * time.Second)
				continue
			}

			accepted := testAndConfirmPattern(input, lines[currentLine], rl)
			if accepted {
				name := fmt.Sprintf("pattern_%d", len(patterns)+1)
				if addPattern(&patterns, input, name) {
					previousCoverage = float64(stats.MatchedLines) / float64(stats.TotalLines) * 100
					updateStats(lines, patterns, stats)
					collectSamples(lines, &patterns[len(patterns)-1])
					fmt.Printf("added %s\n", name)
					time.Sleep(1 * time.Second)
					currentLine = getNextUnmatchedLine(stats)
				}
			} else {
				fmt.Println("pattern rejected - try again")
				time.Sleep(1 * time.Second)
			}
		}
	}
}

func readLines(filename string) ([]string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

func clearScreen() {
	fmt.Print("\033[H\033[2J")
}

func showStats(stats *Stats, patterns []Pattern) {
	coverage := 0.0
	if stats.TotalLines > 0 {
		coverage = float64(stats.MatchedLines) / float64(stats.TotalLines) * 100
	}

	fmt.Println(strings.Repeat("=", 70))
	fmt.Printf("coverage: %d/%d lines (%.1f%%) | unmatched: %d | patterns: %d\n",
		stats.MatchedLines, stats.TotalLines, coverage, len(stats.UnmatchedIdxs), len(patterns))
	fmt.Println(strings.Repeat("=", 70))

	if len(patterns) > 0 {
		fmt.Println("\nactive patterns:")
		for i, p := range patterns {
			fmt.Printf("  [%d] %s\n", i+1, truncate(p.Expression, 60))
		}
	}
}

func showLine(line string, lineNum, total int) {
	fmt.Println("\n" + strings.Repeat("-", 70))
	fmt.Printf("line %d of %d:\n", lineNum, total)
	fmt.Printf("%s\n", line)
	fmt.Println(strings.Repeat("-", 70))
}

func testAndConfirmPattern(pattern string, line string, rl *readline.Instance) bool {
	re, err := regexp.Compile(pattern)
	if err != nil {
		fmt.Printf("error: invalid regex: %v\n", err)
		time.Sleep(2 * time.Second)
		return false
	}

	if !re.MatchString(line) {
		fmt.Println("\nerror: pattern does not match current line")
		time.Sleep(2 * time.Second)
		return false
	}

	// Show match details
	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("PATTERN MATCH PREVIEW")
	fmt.Println(strings.Repeat("=", 70))

	match := re.FindStringSubmatch(line)
	names := re.SubexpNames()

	hasNamed := false
	captures := make(map[string]string)

	for i, name := range names {
		if i == 0 || name == "" {
			continue
		}
		hasNamed = true
		if i < len(match) {
			captures[name] = match[i]
		}
	}

	if !hasNamed {
		fmt.Println("\nwarning: no named groups found")
		fmt.Println("use (?P<name>...) syntax to capture fields")

		fmt.Println()
		rl.SetPrompt("accept this pattern anyway? (y/n) > ")
		confirm, _ := rl.Readline()
		return strings.TrimSpace(confirm) == "y"
	}

	// Show captured fields with values
	fmt.Println("\ncaptured fields:")
	fmt.Println(strings.Repeat("-", 70))
	fmt.Printf("%-20s | %s\n", "FIELD NAME", "CAPTURED VALUE")
	fmt.Println(strings.Repeat("-", 70))

	for _, name := range names {
		if name == "" {
			continue
		}
		value := captures[name]
		displayValue := truncate(value, 45)
		fmt.Printf("%-20s | %s\n", name, displayValue)
	}
	fmt.Println(strings.Repeat("-", 70))

	// Ask for confirmation
	fmt.Println()
	rl.SetPrompt("accept this pattern? (y/n) > ")
	confirm, _ := rl.Readline()
	return strings.TrimSpace(confirm) == "y"
}

func updateStats(lines []string, patterns []Pattern, stats *Stats) {
	stats.MatchedLines = 0
	stats.UnmatchedIdxs = []int{}

	if len(patterns) == 0 {
		for i := range lines {
			stats.UnmatchedIdxs = append(stats.UnmatchedIdxs, i)
		}
		return
	}

	for i, line := range lines {
		matched := false
		for _, p := range patterns {
			if p.Regex.MatchString(line) {
				matched = true
				break
			}
		}
		if matched {
			stats.MatchedLines++
		} else {
			stats.UnmatchedIdxs = append(stats.UnmatchedIdxs, i)
		}
	}
}

func getNextUnmatchedLine(stats *Stats) int {
	if len(stats.UnmatchedIdxs) == 0 {
		return -1
	}
	idx := rand.Intn(len(stats.UnmatchedIdxs))
	return stats.UnmatchedIdxs[idx]
}

func addPattern(patterns *[]Pattern, expression, name string) bool {
	re, err := regexp.Compile(expression)
	if err != nil {
		return false
	}

	*patterns = append(*patterns, Pattern{
		Expression: expression,
		Regex:      re,
		Name:       name,
		Samples:    []string{},
	})
	return true
}

func collectSamples(lines []string, pattern *Pattern) {
	maxSamples := 3
	pattern.Samples = []string{}

	for _, line := range lines {
		if len(pattern.Samples) >= maxSamples {
			break
		}
		if pattern.Regex.MatchString(line) {
			pattern.Samples = append(pattern.Samples, line)
		}
	}
}

func deletePattern(patterns []Pattern, rl *readline.Instance) []Pattern {
	if len(patterns) == 0 {
		fmt.Println("no patterns to delete")
		time.Sleep(1 * time.Second)
		return patterns
	}

	rl.SetPrompt(fmt.Sprintf("\nenter pattern number to delete (1-%d) > ", len(patterns)))
	input, _ := rl.Readline()
	input = strings.TrimSpace(input)

	var idx int
	if _, err := fmt.Sscanf(input, "%d", &idx); err != nil || idx < 1 || idx > len(patterns) {
		fmt.Println("invalid pattern number")
		time.Sleep(1 * time.Second)
		return patterns
	}

	return append(patterns[:idx-1], patterns[idx:]...)
}

func scanAllLines(lines []string, patterns []Pattern) {
	if len(patterns) == 0 {
		fmt.Println("\nno patterns to scan with")
		time.Sleep(2 * time.Second)
		return
	}

	clearScreen()
	fmt.Println("scanning all lines...")
	fmt.Println(strings.Repeat("=", 70))

	patternMatches := make([]int, len(patterns))
	unmatched := 0

	for _, line := range lines {
		matched := false
		for i, p := range patterns {
			if p.Regex.MatchString(line) {
				patternMatches[i]++
				matched = true
			}
		}
		if !matched {
			unmatched++
		}
	}

	fmt.Println("\nresults:")
	for i, count := range patternMatches {
		pct := float64(count) / float64(len(lines)) * 100
		fmt.Printf("  pattern_%d: %d lines (%.1f%%)\n", i+1, count, pct)
		fmt.Printf("    %s\n", truncate(patterns[i].Expression, 60))
	}

	if unmatched > 0 {
		pct := float64(unmatched) / float64(len(lines)) * 100
		fmt.Printf("\n  unmatched: %d lines (%.1f%%)\n", unmatched, pct)
	} else {
		fmt.Println("\n  all lines matched!")
	}

	fmt.Print("\npress enter to continue...")
	fmt.Scanln()
}

func generateReport(lines []string, patterns []Pattern, rl *readline.Instance) {
	if len(patterns) == 0 {
		fmt.Println("\nerror: no patterns to generate report")
		time.Sleep(2 * time.Second)
		return
	}

	clearScreen()
	fmt.Println(strings.Repeat("=", 70))
	fmt.Println("FINAL REPORT - Promtail/Alloy Configuration")
	fmt.Println(strings.Repeat("=", 70))

	coverage := float64(len(lines)-len(getUnmatchedLines(lines, patterns))) / float64(len(lines)) * 100
	fmt.Printf("\ncoverage: %.1f%%\n", coverage)
	fmt.Printf("total patterns: %d\n", len(patterns))

	// Show pattern details
	for i, p := range patterns {
		fmt.Printf("\n--- Pattern %d ---\n", i+1)
		fmt.Printf("expression: %s\n", p.Expression)

		samples := []string{}
		for _, line := range lines {
			if len(samples) >= 3 {
				break
			}
			if p.Regex.MatchString(line) {
				samples = append(samples, line)
			}
		}

		if len(samples) > 0 {
			fmt.Printf("samples (%d):\n", len(samples))
			for j, sample := range samples {
				fmt.Printf("  %d. %s\n", j+1, truncate(sample, 65))
			}
		}

		if len(samples) > 0 {
			match := p.Regex.FindStringSubmatch(samples[0])
			names := p.Regex.SubexpNames()

			fmt.Println("captured fields:")
			for j, name := range names {
				if j == 0 || name == "" {
					continue
				}
				if j < len(match) {
					fmt.Printf("  - %s\n", name)
				}
			}
		}
	}

	// Generate config
	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("Promtail/Alloy Configuration (copy to your config file):")
	fmt.Println(strings.Repeat("=", 70))
	fmt.Println()

	// Ask for job name
	rl.SetPrompt("enter job name (e.g. 'transfer', 'app'): ")
	jobName, _ := rl.Readline()
	jobName = strings.TrimSpace(jobName)
	if jobName == "" {
		jobName = "your_job"
	}

	// Ask for log path
	rl.SetPrompt("enter log path (e.g. '/var/log/app/*.log'): ")
	logPath, _ := rl.Readline()
	logPath = strings.TrimSpace(logPath)
	if logPath == "" {
		logPath = "/path/to/your/*.log"
	}

	fmt.Println("\nscrape_configs:")
	fmt.Printf("  - job_name: %s_logs\n", jobName)
	fmt.Println("    static_configs:")
	fmt.Println("      - targets:")
	fmt.Println("          - localhost")
	fmt.Println("        labels:")
	fmt.Printf("          job: %s\n", jobName)
	fmt.Printf("          __path__: %s\n", logPath)
	fmt.Println("    pipeline_stages:")

	// Generate stages for each pattern
	for i, p := range patterns {
		// Determine selector based on position
		selector := fmt.Sprintf("{job=\"%s\"}", jobName)
		if i > 0 {
			selector = fmt.Sprintf("{job=\"%s\", parse_state!~\".+\"}", jobName)
		}

		fmt.Printf("      # Pattern %d: %s\n", i+1, p.Name)
		fmt.Println("      - match:")
		fmt.Printf("          selector: \"%s\"\n", selector)
		fmt.Println("          stages:")
		fmt.Println("            - regex:")
		fmt.Printf("                expression: \"%s\"\n", p.Expression)

		// Extract field names and categorize
		names := p.Regex.SubexpNames()
		labelFields := []string{}

		for _, name := range names {
			if name == "" {
				continue
			}
			// Simple heuristic: short fields with common names become labels
			lowerName := strings.ToLower(name)
			isLowCard := !strings.Contains(lowerName, "id") &&
				!strings.Contains(lowerName, "uuid") &&
				!strings.Contains(lowerName, "amount") &&
				!strings.Contains(lowerName, "message") &&
				!strings.Contains(lowerName, "value") &&
				!strings.Contains(lowerName, "field")

			if isLowCard {
				labelFields = append(labelFields, name)
			}
		}

		if len(labelFields) > 0 {
			fmt.Println("            - labels:")
			for _, field := range labelFields {
				fmt.Printf("                %s:\n", field)
			}
		}

		fmt.Println("            - static_labels:")
		fmt.Println("                parse_state: ok")
		if len(patterns) > 1 {
			fmt.Printf("                log_variant: pattern_%d\n", i+1)
		}
	}

	// Fallback for unmatched
	lastSelector := fmt.Sprintf("{job=\"%s\", parse_state!~\".+\"}", jobName)
	fmt.Println("")
	fmt.Println("      # Fallback: logs that didn't match any pattern")
	fmt.Println("      - match:")
	fmt.Printf("          selector: \"%s\"\n", lastSelector)
	fmt.Println("          stages:")
	fmt.Println("            - static_labels:")
	fmt.Println("                parse_state: failed")

	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("Query examples:")
	fmt.Println(strings.Repeat("=", 70))
	fmt.Printf("# Successful parses: {job=\"%s\", parse_state=\"ok\"}\n", jobName)
	fmt.Printf("# Failed parses:     {job=\"%s\", parse_state=\"failed\"}\n", jobName)
	if len(patterns) > 1 {
		fmt.Println("# By variant:        {job=\"" + jobName + "\", log_variant=\"pattern_1\"}")
	}
	fmt.Println("\n# Use parse_state=\"failed\" to detect schema changes in production")

	waitForEnter(rl)
}

func getUnmatchedLines(lines []string, patterns []Pattern) []int {
	var unmatched []int
	for i, line := range lines {
		matched := false
		for _, p := range patterns {
			if p.Regex.MatchString(line) {
				matched = true
				break
			}
		}
		if !matched {
			unmatched = append(unmatched, i)
		}
	}
	return unmatched
}

func showHelp() {
	clearScreen()
	fmt.Println(strings.Repeat("=", 70))
	fmt.Println("Promtail Regex Tester - Help")
	fmt.Println(strings.Repeat("=", 70))
	fmt.Println("\nCommands:")
	fmt.Println("  <regex>     add regex pattern (with confirmation)")
	fmt.Println("  next        show next unmatched line")
	fmt.Println("  scan        scan all lines and show statistics")
	fmt.Println("  report      generate final Promtail configuration")
	fmt.Println("  delete      delete a pattern")
	fmt.Println("  clear       clear all patterns")
	fmt.Println("  help        show this help")
	fmt.Println("  quit        exit program")
	fmt.Println("\nWorkflow:")
	fmt.Println("  1. Program shows an unmatched line")
	fmt.Println("  2. Write regex pattern with named groups: (?P<name>...)")
	fmt.Println("  3. Review captured fields and confirm")
	fmt.Println("  4. If accepted, automatically moves to next unmatched line")
	fmt.Println("  5. Repeat until coverage reaches 100%")
	fmt.Println("  6. Report auto-generates at 100% (or use 'report' anytime)")
	fmt.Println("\nPattern Confirmation:")
	fmt.Println("  - Shows all captured fields with actual values")
	fmt.Println("  - Lets you accept or reject before adding")
	fmt.Println("  - Rejected patterns let you try again immediately")
	fmt.Println("\nGenerated Config Features:")
	fmt.Println("  - Single job with cascading match stages")
	fmt.Println("  - Uses parse_state!~\".+\" for fallthrough logic")
	fmt.Println("  - parse_state=\"ok\" for successfully parsed logs")
	fmt.Println("  - parse_state=\"failed\" for unparsed logs (detect schema changes)")
	fmt.Println("  - Automatic cardinality detection (low-card → labels)")
	fmt.Println("\nRE2 Regex Syntax:")
	fmt.Println("  (?P<n>...)  named capture group")
	fmt.Println("  [^|]*       match until pipe delimiter")
	fmt.Println("  \\d+          one or more digits")
	fmt.Println("  \\w+          one or more word characters")
	fmt.Println("  .*          greedy match any")
	fmt.Println("\nNOT supported in RE2:")
	fmt.Println("  (?=...)     lookahead")
	fmt.Println("  \\1, \\2      backreferences")
}

func waitForEnter(rl *readline.Instance) {
	rl.SetPrompt("\npress enter to continue...")
	rl.Readline()
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
